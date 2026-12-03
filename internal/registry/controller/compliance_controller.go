package controller

// This file holds the compliance controller, which evaluates Agents against a
// compliance profile and records the result on their status.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"k8s.io/client-go/util/workqueue"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/v1alpha1store"
)

// agentStatusStore is the subset of *v1alpha1store.Store the compliance
// controller uses. *v1alpha1store.Store satisfies it.
type agentStatusStore interface {
	Get(ctx context.Context, namespace, name, tag string) (*v1alpha1.RawObject, error)
	List(ctx context.Context, opts v1alpha1store.ListOpts) ([]*v1alpha1.RawObject, string, error)
	ApplyPatch(ctx context.Context, namespace, name, tag string, patch v1alpha1store.PatchOpts) error
}

type complianceQueueKey struct {
	Namespace string
	Name      string
	Tag       string
}

// ComplianceController evaluates Agent resources against a compliance profile
// and records the report on status. It does not block writes; the apply and
// deploy gates do that. A spec change wipes status, so the next pass
// re-evaluates and drops attestation approvals until an admin records them
// again.
type ComplianceController struct {
	Store   agentStatusStore
	Profile compliance.Profile
	Wakeups <-chan struct{}

	pool   *pgxpool.Pool
	resync time.Duration

	lifecycleMu sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}

	queueMu sync.Mutex
	queue   workqueue.TypedRateLimitingInterface[complianceQueueKey]
}

// NewComplianceController wires the controller without starting it. A nil pool
// returns a nil controller, matching the other controllers when the database
// is not configured. A missing Agent store or profile is an error.
func NewComplianceController(pool *pgxpool.Pool, stores map[string]*v1alpha1store.Store, profile compliance.Profile) (*ComplianceController, error) {
	if pool == nil {
		return nil, nil
	}
	store := stores[v1alpha1.KindAgent]
	if store == nil {
		return nil, errors.New("compliance controller: Agent store is required")
	}
	if profile.Version == "" {
		return nil, errors.New("compliance controller: profile is required")
	}
	return &ComplianceController{
		Store:   store,
		Profile: profile,
		pool:    pool,
		resync:  defaultControllerResyncInterval,
	}, nil
}

// Start begins the background reconcile loop.
func (c *ComplianceController) Start(ctx context.Context) error {
	if c == nil || c.Store == nil {
		return errors.New("compliance controller: Agent store is required")
	}
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	if c.done != nil {
		return errors.New("compliance controller: already started")
	}
	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.done = make(chan struct{})
	if c.pool != nil {
		c.Wakeups = controlPlaneWakeups(runCtx, c.pool)
	}
	resync := c.resync
	if resync == 0 {
		resync = defaultControllerResyncInterval
	}
	done := c.done
	go func() {
		defer close(done)
		defer cancel()
		if err := c.Run(runCtx, resync); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("compliance controller stopped", "error", err)
		}
	}()
	return nil
}

// Stop waits for the background loop to exit.
func (c *ComplianceController) Stop() {
	if c == nil {
		return
	}
	c.lifecycleMu.Lock()
	cancel := c.cancel
	done := c.done
	c.lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// workQueue returns the controller's rate-limited work queue, creating it on
// first use.
func (c *ComplianceController) workQueue() workqueue.TypedRateLimitingInterface[complianceQueueKey] {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	if c.queue == nil {
		c.queue = workqueue.NewTypedRateLimitingQueueWithConfig(
			workqueue.DefaultTypedControllerRateLimiter[complianceQueueKey](),
			workqueue.TypedRateLimitingQueueConfig[complianceQueueKey]{Name: "compliance-controller"},
		)
	}
	return c.queue
}

// Run drives the controller until ctx is cancelled.
func (c *ComplianceController) Run(ctx context.Context, resync time.Duration) error {
	if c == nil || c.Store == nil {
		return errors.New("compliance controller: Agent store is required")
	}
	queue := c.workQueue()
	defer queue.ShutDown()

	workerErrs := make(chan error, 1)
	go func() { workerErrs <- c.runWorker(ctx) }()
	c.enqueueAllLogged(ctx)

	var ticks <-chan time.Time
	if resync > 0 {
		ticker := time.NewTicker(resync)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-workerErrs:
			return err
		case <-c.Wakeups:
			c.enqueueAllLogged(ctx)
		case <-ticks:
			c.enqueueAllLogged(ctx)
		}
	}
}

// enqueueAllLogged runs enqueueAll and logs a failure instead of returning it,
// since the next wakeup or resync retries.
func (c *ComplianceController) enqueueAllLogged(ctx context.Context) {
	if err := c.enqueueAll(ctx); err != nil {
		logger.Error("compliance controller: enqueue pass failed (will retry on next tick)", "error", err)
	}
}

// runWorker processes queued agents until the queue shuts down or ctx is
// cancelled.
func (c *ComplianceController) runWorker(ctx context.Context) error {
	queue := c.workQueue()
	for {
		key, shutdown := queue.Get()
		if shutdown {
			return nil
		}
		c.processQueueItem(ctx, queue, key)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// processQueueItem reconciles one key, re-queuing it with rate limiting on
// error and forgetting it on success.
func (c *ComplianceController) processQueueItem(ctx context.Context, queue workqueue.TypedRateLimitingInterface[complianceQueueKey], key complianceQueueKey) {
	defer queue.Done(key)
	outcome, message, err := c.reconcileKey(ctx, key)
	if err != nil {
		logger.Error("compliance reconcile failed", "namespace", key.Namespace, "name", key.Name, "tag", key.Tag, "error", err)
		queue.AddRateLimited(key)
		return
	}
	queue.Forget(key)
	if outcome != "" {
		logger.Debug("agent compliance reconciled", "namespace", key.Namespace, "name", key.Name, "tag", key.Tag, "outcome", outcome, "message", message)
	}
}

// enqueueAll pages through every Agent and queues those not yet reconciled for
// the current profile and generation.
func (c *ComplianceController) enqueueAll(ctx context.Context) error {
	queue := c.workQueue()
	opts := v1alpha1store.ListOpts{Limit: defaultControllerListPageSize}
	for {
		rows, cursor, err := c.Store.List(ctx, opts)
		if err != nil {
			return fmt.Errorf("compliance controller: list agents: %w", err)
		}
		for _, raw := range rows {
			agent, err := v1alpha1.EnvelopeFromRaw(func() *v1alpha1.Agent { return &v1alpha1.Agent{} }, raw, v1alpha1.KindAgent)
			if err != nil {
				logger.Error("compliance controller: skipping undecodable agent row", "error", err)
				continue
			}
			if c.reconciled(agent) {
				continue
			}
			queue.Add(complianceQueueKey{
				Namespace: agent.Metadata.NamespaceOrDefault(),
				Name:      agent.Metadata.Name,
				Tag:       agent.Metadata.Tag,
			})
		}
		if cursor == "" {
			return nil
		}
		opts.Cursor = cursor
	}
}

// reconciled reports whether this profile has already been recorded for the
// agent's current generation. A profile version change re-queues the agent
// even when the spec has not changed.
func (c *ComplianceController) reconciled(agent *v1alpha1.Agent) bool {
	if agent.Metadata.Generation == 0 || agent.Status.ObservedGeneration < agent.Metadata.Generation {
		return false
	}
	if agent.Status.Compliance == nil || agent.Status.Compliance.Profile != c.Profile.Version {
		return false
	}
	return true
}

// reconcileKey evaluates one agent and records the report on its status. It
// returns a short outcome and message for logging, and skips agents that are
// already up to date.
func (c *ComplianceController) reconcileKey(ctx context.Context, key complianceQueueKey) (string, string, error) {
	if key.Tag == "" {
		return "", "", fmt.Errorf("compliance controller: empty tag for %s/%s", key.Namespace, key.Name)
	}
	raw, err := c.Store.Get(ctx, key.Namespace, key.Name, key.Tag)
	if errors.Is(err, pkgdb.ErrNotFound) {
		return "missing", "agent row no longer exists", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("compliance controller: load %s/%s:%s: %w", key.Namespace, key.Name, key.Tag, err)
	}
	agent, err := v1alpha1.EnvelopeFromRaw(func() *v1alpha1.Agent { return &v1alpha1.Agent{} }, raw, v1alpha1.KindAgent)
	if err != nil {
		return "", "", fmt.Errorf("compliance controller: decode %s/%s:%s: %w", key.Namespace, key.Name, key.Tag, err)
	}
	if c.reconciled(agent) {
		return "skipped", "up to date", nil
	}
	report := compliance.Evaluate(c.Profile, compliance.Input{Agent: agent})
	if err := c.patchStatus(ctx, key.Namespace, key.Name, key.Tag, agent.Metadata.Generation, func(st *v1alpha1.AgentStatus) {
		compliance.Record(st, report)
	}); err != nil {
		return "", "", err
	}
	if report.Passed() {
		return "compliant", "", nil
	}
	return "noncompliant", compliance.Summary(report.Blocking("")), nil
}

// patchStatus applies mutate to the agent's current stored status, so
// concurrent status writers are preserved, and raises observedGeneration to
// bumpGen when it is behind.
func (c *ComplianceController) patchStatus(ctx context.Context, ns, name, tag string, bumpGen int64, mutate func(*v1alpha1.AgentStatus)) error {
	return c.Store.ApplyPatch(ctx, ns, name, tag, v1alpha1store.PatchOpts{
		Status: func(current json.RawMessage) (json.RawMessage, error) {
			tmp := &v1alpha1.Agent{}
			if err := tmp.UnmarshalStatus(current); err != nil {
				return nil, err
			}
			mutate(&tmp.Status)
			if bumpGen > 0 && tmp.Status.ObservedGeneration < bumpGen {
				tmp.Status.ObservedGeneration = bumpGen
			}
			return tmp.MarshalStatus()
		},
	})
}
