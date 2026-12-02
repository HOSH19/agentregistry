package deployment

import (
	"context"
	"fmt"
	"strings"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

// AdapterResolver resolves Deployment runtime adapters for adjacent operations
// such as logs. The Deployment controller is the only built-in lifecycle path
// that may call adapter Apply/Remove.
type AdapterResolver struct {
	adapters map[string]types.DeploymentAdapter
	getter   v1alpha1.GetterFunc
}

// ResolverDependencies bundles the adapter resolver inputs.
type ResolverDependencies struct {
	// Adapters is the runtime -> adapter map. AdapterResolver looks up by
	// Runtime.Spec.Type; unmapped runtimes surface
	// UnsupportedDeploymentRuntimeError.
	Adapters map[string]types.DeploymentAdapter
	// Getter fetches typed Objects by ref. Logs uses it to resolve
	// Deployment.Spec.RuntimeRef.
	Getter v1alpha1.GetterFunc
}

// NewAdapterResolver constructs an adapter resolver from its dependencies.
// Adapters must be non-nil (an empty map is fine for tests that never
// dispatch). Getter may be nil only when callers do not resolve deployments.
func NewAdapterResolver(deps ResolverDependencies) *AdapterResolver {
	if deps.Adapters == nil {
		deps.Adapters = map[string]types.DeploymentAdapter{}
	}
	return &AdapterResolver{
		adapters: deps.Adapters,
		getter:   deps.Getter,
	}
}

// Logs streams logs from the deployed workload. Returns an
// UnsupportedDeploymentRuntimeError if no adapter matches the runtime.
func (r *AdapterResolver) Logs(ctx context.Context, deployment *v1alpha1.Deployment, in types.LogsInput) (<-chan types.LogLine, error) {
	if deployment == nil {
		return nil, fmt.Errorf("%w: deployment is required", pkgdb.ErrInvalidInput)
	}
	runtime, err := r.resolveRuntime(ctx, deployment)
	if err != nil {
		return nil, err
	}
	adapter, err := r.resolveAdapter(runtime.Spec.Type)
	if err != nil {
		return nil, err
	}
	in.Deployment = &types.DeploymentRecord{Deployment: deployment}
	return adapter.Logs(ctx, in)
}

// Chat relays one user message to a deployed Agent and returns its reply.
//
// It rejects, before touching the runtime, deployments that do not target an
// Agent or are not Ready. It returns UnsupportedDeploymentRuntimeError when no
// adapter matches the runtime and UnsupportedDeploymentChatError when the
// adapter does not implement types.DeploymentChatter.
func (r *AdapterResolver) Chat(ctx context.Context, record *types.DeploymentRecord, in types.ChatInput) (*types.ChatResult, error) {
	if record == nil || record.Deployment == nil {
		return nil, fmt.Errorf("%w: deployment is required", pkgdb.ErrInvalidInput)
	}
	if kind := record.Spec.TargetRef.Kind; kind != v1alpha1.KindAgent {
		return nil, fmt.Errorf("%w: only Agent deployments can be chatted with, not %q", pkgdb.ErrInvalidInput, kind)
	}
	if ready := record.Status.GetCondition("Ready"); ready == nil || ready.Status != v1alpha1.ConditionTrue {
		return nil, &DeploymentNotReadyError{Name: record.Metadata.Name}
	}
	runtime, err := r.resolveRuntime(ctx, record.Deployment)
	if err != nil {
		return nil, err
	}
	adapter, err := r.resolveAdapter(runtime.Spec.Type)
	if err != nil {
		return nil, err
	}
	chatter, ok := adapter.(types.DeploymentChatter)
	if !ok {
		return nil, &UnsupportedDeploymentChatError{Type: runtime.Spec.Type}
	}
	in.Deployment = record
	in.Runtime = runtime
	return chatter.Chat(ctx, in)
}

func (r *AdapterResolver) resolveRuntime(ctx context.Context, deployment *v1alpha1.Deployment) (*v1alpha1.Runtime, error) {
	if r == nil || r.getter == nil {
		return nil, fmt.Errorf("%w: deployment adapter resolver getter is nil", pkgdb.ErrInvalidInput)
	}
	ref := deployment.Spec.RuntimeRef
	ref.Namespace = refNamespace(ref.Namespace, deployment.Metadata.NamespaceOrDefault())
	obj, err := r.getter(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("resolve runtimeRef %s/%s: %w", ref.Namespace, ref.Name, err)
	}
	runtime, ok := obj.(*v1alpha1.Runtime)
	if !ok || runtime == nil {
		return nil, fmt.Errorf("runtimeRef %s/%s did not resolve to a Runtime", ref.Namespace, ref.Name)
	}
	return runtime, nil
}

func (r *AdapterResolver) resolveAdapter(runtimeType string) (types.DeploymentAdapter, error) {
	normalized := strings.TrimSpace(runtimeType)
	if normalized == "" {
		return nil, fmt.Errorf("%w: runtime type is empty", pkgdb.ErrInvalidInput)
	}
	if r == nil {
		return nil, &UnsupportedDeploymentRuntimeError{Type: normalized}
	}
	adapter, ok := r.adapters[normalized]
	if !ok || adapter == nil {
		return nil, &UnsupportedDeploymentRuntimeError{Type: normalized}
	}
	return adapter, nil
}

func refNamespace(refNamespace, fallback string) string {
	if refNamespace != "" {
		return refNamespace
	}
	if fallback != "" {
		return fallback
	}
	return v1alpha1.DefaultNamespace
}
