package imagebuild

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBuilder is a controllable Builder.
type fakeBuilder struct {
	// gate, when set, blocks Build until it is closed.
	gate chan struct{}
	// started is closed when Build is entered (if non-nil).
	started chan struct{}
	err     error
	logText string
	phases  []Phase
	panicV  any

	mu       sync.Mutex
	gotImage string
	gotTar   []byte
}

func (f *fakeBuilder) Build(ctx context.Context, contextTar io.Reader, image string, logw io.Writer, setPhase func(Phase)) error {
	f.mu.Lock()
	f.gotImage = image
	f.gotTar, _ = io.ReadAll(contextTar)
	f.mu.Unlock()
	if f.started != nil {
		select {
		case <-f.started:
		default:
			close(f.started)
		}
	}
	if f.panicV != nil {
		panic(f.panicV)
	}
	for _, p := range f.phases {
		setPhase(p)
	}
	io.WriteString(logw, f.logText)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.err
}

func validTar(t testing.TB) io.Reader {
	t.Helper()
	return bytes.NewReader(makeTar(t, tarEntry{name: "Dockerfile", body: "FROM scratch\n"}))
}

func newTestManager(b Builder) *Manager {
	return NewManager(b, Options{MaxContextBytes: 1 << 20, Timeout: time.Minute})
}

func waitForStatus(t *testing.T, m *Manager, id string, want Status) Snapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap, err := m.Get(id, 0)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		if snap.Status == want {
			return snap
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s status = %s, want %s", id, snap.Status, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestManager_Success(t *testing.T) {
	fb := &fakeBuilder{logText: "Step 1\nPushed\n", phases: []Phase{PhaseBuilding, PhasePushing}}
	m := newTestManager(fb)

	job, err := m.Start(context.Background(), "localhost:5001/helloagent:latest", validTar(t))
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if job.ID == "" || job.Status != StatusRunning || job.Phase != PhaseBuilding || job.Image != "localhost:5001/helloagent:latest" {
		t.Fatalf("Start() job = %+v", job)
	}

	snap := waitForStatus(t, m, job.ID, StatusSucceeded)
	if snap.Phase != PhaseDone {
		t.Errorf("phase = %s, want done", snap.Phase)
	}
	if snap.Log != "Step 1\nPushed\n" || snap.NextOffset != int64(len(snap.Log)) {
		t.Errorf("log = %q next = %d", snap.Log, snap.NextOffset)
	}
	if snap.Error != "" {
		t.Errorf("error = %q, want empty", snap.Error)
	}

	fb.mu.Lock()
	defer fb.mu.Unlock()
	if fb.gotImage != "localhost:5001/helloagent:latest" {
		t.Errorf("builder image = %q", fb.gotImage)
	}
	if got := readTar(t, fb.gotTar); got["Dockerfile"] != "FROM scratch\n" {
		t.Errorf("builder received tar entries %v", sortedKeys(got))
	}
}

func TestManager_Failure(t *testing.T) {
	fb := &fakeBuilder{err: errors.New("docker build failed: boom"), logText: "ERROR: boom\n", phases: []Phase{PhaseBuilding}}
	m := newTestManager(fb)

	job, err := m.Start(context.Background(), "helloagent", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	snap := waitForStatus(t, m, job.ID, StatusFailed)
	if snap.Error != "docker build failed: boom" {
		t.Errorf("error = %q", snap.Error)
	}
	if snap.Phase != PhaseBuilding {
		t.Errorf("phase = %s, want building (the phase that failed)", snap.Phase)
	}
	if snap.Log != "ERROR: boom\n" {
		t.Errorf("log = %q", snap.Log)
	}
}

func TestManager_FailureReleasesGuard(t *testing.T) {
	m := newTestManager(&fakeBuilder{err: errors.New("nope")})
	first, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, m, first.ID, StatusFailed)
	if _, err := m.Start(context.Background(), "b", validTar(t)); err != nil {
		t.Fatalf("second Start() after failure error = %v", err)
	}
}

func TestManager_PanicBecomesFailure(t *testing.T) {
	m := newTestManager(&fakeBuilder{panicV: "kaboom"})
	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	snap := waitForStatus(t, m, job.ID, StatusFailed)
	if !strings.Contains(snap.Error, "kaboom") {
		t.Errorf("error = %q, want it to mention the panic", snap.Error)
	}
	if _, err := m.Start(context.Background(), "b", validTar(t)); err != nil {
		t.Fatalf("guard not released after panic: %v", err)
	}
}

func TestManager_ConcurrentBuildRejected(t *testing.T) {
	fb := &fakeBuilder{gate: make(chan struct{}), started: make(chan struct{})}
	m := newTestManager(fb)

	first, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	<-fb.started

	if _, err := m.Start(context.Background(), "b", validTar(t)); !errors.Is(err, ErrBuildInProgress) {
		t.Fatalf("second Start() error = %v, want ErrBuildInProgress", err)
	}

	close(fb.gate)
	waitForStatus(t, m, first.ID, StatusSucceeded)
	if _, err := m.Start(context.Background(), "c", validTar(t)); err != nil {
		t.Fatalf("Start() after completion error = %v", err)
	}
}

func TestManager_StartDetachedFromRequestContext(t *testing.T) {
	fb := &fakeBuilder{gate: make(chan struct{}), started: make(chan struct{})}
	m := newTestManager(fb)
	reqCtx, cancel := context.WithCancel(context.Background())

	job, err := m.Start(reqCtx, "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	<-fb.started
	cancel() // the HTTP request is over

	time.Sleep(20 * time.Millisecond)
	if snap, _ := m.Get(job.ID, 0); snap.Status != StatusRunning {
		t.Fatalf("status = %s after request cancel, want still running", snap.Status)
	}
	close(fb.gate)
	waitForStatus(t, m, job.ID, StatusSucceeded)
}

func TestManager_TimeoutFailsJob(t *testing.T) {
	fb := &fakeBuilder{gate: make(chan struct{})} // never released
	m := NewManager(fb, Options{MaxContextBytes: 1 << 20, Timeout: 50 * time.Millisecond})

	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	snap := waitForStatus(t, m, job.ID, StatusFailed)
	if !strings.Contains(snap.Error, "deadline exceeded") {
		t.Errorf("error = %q, want deadline exceeded", snap.Error)
	}
}

func TestManager_StartValidatesInputSynchronously(t *testing.T) {
	tests := []struct {
		name    string
		image   string
		tar     io.Reader
		wantErr error
	}{
		{"bad image", "bad image", validTar(t), ErrInvalidInput},
		{"empty image", "", validTar(t), ErrInvalidInput},
		{"no Dockerfile", "a", bytes.NewReader(makeTar(t, tarEntry{name: "x", body: "y"})), ErrInvalidInput},
		{"traversal", "a", bytes.NewReader(makeTar(t, tarEntry{name: "../x", body: "y"}, tarEntry{name: "Dockerfile", body: "z"})), ErrInvalidInput},
		{"too large", "a", bytes.NewReader(makeTar(t, tarEntry{name: "Dockerfile", body: strings.Repeat("a", 2<<20)})), ErrContextTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fb := &fakeBuilder{}
			m := newTestManager(fb)
			if _, err := m.Start(context.Background(), tt.image, tt.tar); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Start() error = %v, want %v", err, tt.wantErr)
			}
			fb.mu.Lock()
			defer fb.mu.Unlock()
			if fb.gotImage != "" {
				t.Error("builder must not run for invalid input")
			}
		})
	}
}

func TestManager_GetUnknownJob(t *testing.T) {
	m := newTestManager(&fakeBuilder{})
	if _, err := m.Get("nope", 0); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("Get() error = %v, want ErrJobNotFound", err)
	}
}

func TestManager_LogOffsets(t *testing.T) {
	fb := &fakeBuilder{gate: make(chan struct{}), started: make(chan struct{}), logText: "line1\nline2\n"}
	m := newTestManager(fb)
	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	<-fb.started
	waitForLog(t, m, job.ID, 12)

	snap, _ := m.Get(job.ID, 0)
	if snap.Log != "line1\nline2\n" || snap.NextOffset != 12 {
		t.Fatalf("first read = %q next %d", snap.Log, snap.NextOffset)
	}
	snap, _ = m.Get(job.ID, 6)
	if snap.Log != "line2\n" || snap.NextOffset != 12 {
		t.Fatalf("read from 6 = %q next %d", snap.Log, snap.NextOffset)
	}
	snap, _ = m.Get(job.ID, 12)
	if snap.Log != "" || snap.NextOffset != 12 {
		t.Fatalf("read at end = %q next %d", snap.Log, snap.NextOffset)
	}
	snap, _ = m.Get(job.ID, 9999)
	if snap.Log != "" || snap.NextOffset != 12 {
		t.Fatalf("read past end = %q next %d, want empty and clamped offset", snap.Log, snap.NextOffset)
	}
	snap, _ = m.Get(job.ID, -5)
	if snap.Log != "line1\nline2\n" {
		t.Fatalf("negative offset read = %q", snap.Log)
	}
	close(fb.gate)
	waitForStatus(t, m, job.ID, StatusSucceeded)
}

func waitForLog(t *testing.T, m *Manager, id string, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if snap, _ := m.Get(id, 0); snap.NextOffset >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for log output")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestManager_LogTruncation(t *testing.T) {
	big := strings.Repeat("x", maxLogBytes+100)
	m := newTestManager(&fakeBuilder{logText: big})
	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	snap := waitForStatus(t, m, job.ID, StatusSucceeded)
	if want := maxLogBytes + len(logTruncatedNote); len(snap.Log) != want {
		t.Fatalf("log length = %d, want %d", len(snap.Log), want)
	}
	if !strings.HasSuffix(snap.Log, logTruncatedNote) {
		t.Error("log should end with the truncation note")
	}
}

func TestManager_JobsExpire(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_700_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

	m := NewManager(&fakeBuilder{}, Options{MaxContextBytes: 1 << 20, Now: clock})
	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, m, job.ID, StatusSucceeded)

	advance(59 * time.Minute)
	if _, err := m.Get(job.ID, 0); err != nil {
		t.Fatalf("job should still exist after 59m: %v", err)
	}
	advance(2 * time.Minute)
	if _, err := m.Get(job.ID, 0); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("Get() after expiry error = %v, want ErrJobNotFound", err)
	}
}

func TestManager_RunningJobsDoNotExpire(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_700_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }

	fb := &fakeBuilder{gate: make(chan struct{}), started: make(chan struct{})}
	m := NewManager(fb, Options{MaxContextBytes: 1 << 20, Now: clock})
	job, err := m.Start(context.Background(), "a", validTar(t))
	if err != nil {
		t.Fatal(err)
	}
	<-fb.started
	mu.Lock()
	now = now.Add(3 * time.Hour)
	mu.Unlock()
	if _, err := m.Get(job.ID, 0); err != nil {
		t.Fatalf("a running job must not expire: %v", err)
	}
	close(fb.gate)
	waitForStatus(t, m, job.ID, StatusSucceeded)
}

func TestLogBuffer_HoldsBackPartialRune(t *testing.T) {
	var l logBuffer
	euro := []byte("€") // 3 bytes
	l.Write(append([]byte("ab"), euro[:2]...))

	got, next := l.ReadFrom(0, false)
	if got != "ab" || next != 2 {
		t.Fatalf("running read = %q next %d, want \"ab\" next 2", got, next)
	}
	l.Write(euro[2:])
	got, next = l.ReadFrom(next, false)
	if got != "€" || next != 5 {
		t.Fatalf("completed rune read = %q next %d", got, next)
	}
}
