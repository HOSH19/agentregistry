package imagebuild

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultJobTTL is how long a finished job stays queryable.
	DefaultJobTTL = time.Hour
	// maxErrorChars bounds the error text kept on a job.
	maxErrorChars = 4096
)

// Options configures a Manager.
type Options struct {
	// MaxContextBytes caps the total file content of an uploaded context.
	MaxContextBytes int64
	// Timeout bounds one build+push. Zero means no timeout.
	Timeout time.Duration
	// JobTTL is how long finished jobs are retained; defaults to DefaultJobTTL.
	JobTTL time.Duration
	// Now overrides the clock (tests).
	Now func() time.Time
}

// Job identifies a started build.
type Job struct {
	ID     string
	Image  string
	Status Status
	Phase  Phase
}

// Snapshot is a point-in-time view of a job plus a slice of its log.
type Snapshot struct {
	Job
	// Log is the build output from the requested offset.
	Log string
	// NextOffset is the offset to request next.
	NextOffset int64
	// Error is set when Status is StatusFailed.
	Error string
}

type job struct {
	id       string
	image    string
	status   Status
	phase    Phase
	err      string
	log      *logBuffer
	finished time.Time
}

// Manager runs at most one build at a time and tracks jobs in memory. Finished
// jobs are dropped lazily once they are older than the TTL.
type Manager struct {
	builder Builder
	opts    Options

	mu      sync.Mutex
	jobs    map[string]*job
	running bool
}

// NewManager returns a Manager that executes builds with builder.
func NewManager(builder Builder, opts Options) *Manager {
	if opts.JobTTL <= 0 {
		opts.JobTTL = DefaultJobTTL
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Manager{builder: builder, opts: opts, jobs: make(map[string]*job)}
}

// Start validates the image reference and build context synchronously, then
// runs the build in the background. It returns ErrInvalidInput-wrapped errors
// for bad input, ErrContextTooLarge for oversize contexts and
// ErrBuildInProgress if another build is running.
//
// The build is detached from ctx's cancellation so it outlives the HTTP request
// that started it; it is bounded by Options.Timeout instead.
func (m *Manager) Start(ctx context.Context, image string, contextTar io.Reader) (Job, error) {
	ref, err := ParseImageRef(image)
	if err != nil {
		return Job{}, err
	}
	cleanTar, err := SanitizeContext(contextTar, m.opts.MaxContextBytes)
	if err != nil {
		return Job{}, err
	}
	id, err := newJobID()
	if err != nil {
		return Job{}, fmt.Errorf("generating build id: %w", err)
	}

	m.mu.Lock()
	m.expireLocked()
	if m.running {
		m.mu.Unlock()
		return Job{}, ErrBuildInProgress
	}
	j := &job{id: id, image: image, status: StatusRunning, phase: PhaseBuilding, log: &logBuffer{}}
	m.jobs[id] = j
	m.running = true
	m.mu.Unlock()

	logger.Info("image build started", "id", id, "image", ref.String(), "context_bytes", len(cleanTar))
	go m.run(context.WithoutCancel(ctx), j, cleanTar)
	return Job{ID: id, Image: image, Status: StatusRunning, Phase: PhaseBuilding}, nil
}

func (m *Manager) run(ctx context.Context, j *job, contextTar []byte) {
	if m.opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.opts.Timeout)
		defer cancel()
	}

	err := m.safeBuild(ctx, j, contextTar)

	m.mu.Lock()
	defer m.mu.Unlock()
	j.finished = m.opts.Now()
	if err != nil {
		j.status = StatusFailed
		j.err = truncateError(err.Error())
		logger.Warn("image build failed", "id", j.id, "image", j.image, "error", err)
	} else {
		j.status = StatusSucceeded
		j.phase = PhaseDone
		logger.Info("image build succeeded", "id", j.id, "image", j.image)
	}
	m.running = false
}

// safeBuild invokes the builder, converting a panic into an error so the
// single-build guard is always released.
func (m *Manager) safeBuild(ctx context.Context, j *job, contextTar []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("image build panicked: %v", r)
		}
	}()
	setPhase := func(p Phase) {
		m.mu.Lock()
		j.phase = p
		m.mu.Unlock()
	}
	return m.builder.Build(ctx, bytes.NewReader(contextTar), j.image, j.log, setPhase)
}

// Get returns the job's state and its log from byte offset since.
func (m *Manager) Get(id string, since int64) (Snapshot, error) {
	m.mu.Lock()
	m.expireLocked()
	j, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return Snapshot{}, ErrJobNotFound
	}
	snap := Snapshot{
		Job:   Job{ID: j.id, Image: j.image, Status: j.status, Phase: j.phase},
		Error: j.err,
	}
	m.mu.Unlock()

	// Read the log after the status so a job observed as finished returns its
	// complete output: the builder has stopped writing by the time status flips.
	snap.Log, snap.NextOffset = j.log.ReadFrom(since, snap.Status != StatusRunning)
	return snap, nil
}

// expireLocked drops finished jobs older than the TTL. Callers hold m.mu.
func (m *Manager) expireLocked() {
	now := m.opts.Now()
	for id, j := range m.jobs {
		if j.status != StatusRunning && now.Sub(j.finished) > m.opts.JobTTL {
			delete(m.jobs, id)
		}
	}
}

func newJobID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func truncateError(s string) string {
	if len(s) <= maxErrorChars {
		return s
	}
	return strings.ToValidUTF8(s[:maxErrorChars], "") + "…"
}
