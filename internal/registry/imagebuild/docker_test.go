package imagebuild

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDaemon is a minimal Docker Engine API stand-in that records requests.
type fakeDaemon struct {
	buildResp   string
	buildStatus int
	pushResp    string
	pushStatus  int
	// blockBuild makes /build hang until the request context is cancelled.
	blockBuild bool
	// rejectV2Status, when set, makes /build?version=2 fail with that status and
	// rejectV2Msg before streaming anything.
	rejectV2Status int
	rejectV2Msg    string
	// classicResp is the stream for /build?version=1 (defaults to buildResp).
	classicResp string

	mu               sync.Mutex
	buildBody        []byte
	buildQuery       url.Values
	buildContentType string
	buildVersions    []string
	buildBodies      [][]byte
	pushPath         string
	pushQuery        url.Values
	pushAuth         string
	pushCalls        int
}

func (f *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/build":
		f.buildBody, _ = io.ReadAll(r.Body)
		f.buildQuery = r.URL.Query()
		f.buildContentType = r.Header.Get("Content-Type")
		version := r.URL.Query().Get("version")
		f.buildVersions = append(f.buildVersions, version)
		f.buildBodies = append(f.buildBodies, f.buildBody)
		if version == "2" && f.rejectV2Status != 0 {
			writeDaemonResponse(w, f.rejectV2Status, "{\"message\":\""+f.rejectV2Msg+"\"}")
			return
		}
		if version == "1" && f.classicResp != "" {
			writeDaemonResponse(w, f.buildStatus, f.classicResp)
			return
		}
		if f.blockBuild {
			f.mu.Unlock()
			<-r.Context().Done()
			f.mu.Lock()
			return
		}
		writeDaemonResponse(w, f.buildStatus, f.buildResp)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/push"):
		f.pushCalls++
		f.pushPath = r.URL.Path
		f.pushQuery = r.URL.Query()
		f.pushAuth = r.Header.Get("X-Registry-Auth")
		writeDaemonResponse(w, f.pushStatus, f.pushResp)
	default:
		http.NotFound(w, r)
	}
}

func writeDaemonResponse(w http.ResponseWriter, status int, body string) {
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	io.WriteString(w, body)
}

type phaseRecorder struct{ phases []Phase }

func (p *phaseRecorder) set(ph Phase) { p.phases = append(p.phases, ph) }

const (
	okBuildStream = `{"stream":"Step 1/2 : FROM scratch\n"}
{"stream":" ---\u003e abc123\n"}
{"aux":{"ID":"sha256:abc123"}}
{"stream":"Successfully built abc123\n"}
{"stream":"Successfully tagged localhost:5001/helloagent:latest\n"}
`
	okPushStream = `{"status":"The push refers to repository [localhost:5001/helloagent]"}
{"status":"Preparing","progressDetail":{},"id":"layer1"}
{"status":"Waiting","progressDetail":{},"id":"layer1"}
{"status":"Waiting","progressDetail":{},"id":"layer1"}
{"status":"Pushing","progressDetail":{"current":10,"total":100},"progress":"[=>   ] 10B/100B","id":"layer1"}
{"status":"Pushed","progressDetail":{},"id":"layer1"}
{"status":"latest: digest: sha256:deadbeef size: 527"}
{"progressDetail":{},"aux":{"Tag":"latest","Digest":"sha256:deadbeef","Size":527}}
`
)

func newTestBuilder(t *testing.T, d *fakeDaemon) *dockerBuilder {
	t.Helper()
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	return newDockerBuilder(srv.Client(), srv.URL)
}

func TestDockerBuilder_Success(t *testing.T) {
	d := &fakeDaemon{buildResp: okBuildStream, pushResp: okPushStream}
	b := newTestBuilder(t, d)
	tarBytes := makeTar(t, tarEntry{name: "Dockerfile", body: "FROM scratch\n"})

	var logw bytes.Buffer
	var ph phaseRecorder
	err := b.Build(context.Background(), bytes.NewReader(tarBytes), "localhost:5001/helloagent:latest", &logw, ph.set)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if got := d.buildQuery; got.Get("t") != "localhost:5001/helloagent:latest" || got.Get("rm") != "1" || got.Get("forcerm") != "1" {
		t.Errorf("build query = %v, want t=<image> rm=1 forcerm=1", got)
	}
	if len(d.buildVersions) != 1 || d.buildVersions[0] != "2" {
		t.Errorf("build versions = %v, want [2] (BuildKit)", d.buildVersions)
	}
	if d.buildContentType != "application/x-tar" {
		t.Errorf("build Content-Type = %q, want application/x-tar", d.buildContentType)
	}
	if !bytes.Equal(d.buildBody, tarBytes) {
		t.Error("build body does not match the uploaded tar")
	}
	if d.pushPath != "/images/localhost:5001/helloagent/push" {
		t.Errorf("push path = %q", d.pushPath)
	}
	if d.pushQuery.Get("tag") != "latest" {
		t.Errorf("push tag = %q, want latest", d.pushQuery.Get("tag"))
	}
	decoded, err := base64.StdEncoding.DecodeString(d.pushAuth)
	if err != nil || string(decoded) != "{}" {
		t.Errorf("X-Registry-Auth = %q (decoded %q, err %v), want base64 of {}", d.pushAuth, decoded, err)
	}
	if len(ph.phases) != 2 || ph.phases[0] != PhaseBuilding || ph.phases[1] != PhasePushing {
		t.Errorf("phases = %v, want [building pushing]", ph.phases)
	}

	log := logw.String()
	for _, want := range []string{"Step 1/2 : FROM scratch", "Successfully built abc123", "Pushing localhost:5001/helloagent:latest", "layer1: Preparing", "layer1: Pushed", "digest: sha256:deadbeef"} {
		if !strings.Contains(log, want) {
			t.Errorf("log missing %q:\n%s", want, log)
		}
	}
	if n := strings.Count(log, "layer1: Waiting"); n != 1 {
		t.Errorf("repeated identical status lines should be collapsed, got %d:\n%s", n, log)
	}
	if strings.Contains(log, "10B/100B") {
		t.Errorf("in-flight progress should not be logged:\n%s", log)
	}
}

func TestDockerBuilder_DefaultTagAndNestedRepo(t *testing.T) {
	d := &fakeDaemon{buildResp: okBuildStream, pushResp: okPushStream}
	b := newTestBuilder(t, d)
	err := b.Build(context.Background(), bytes.NewReader(nil), "ghcr.io/acme/agent", io.Discard, func(Phase) {})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if d.pushPath != "/images/ghcr.io/acme/agent/push" || d.pushQuery.Get("tag") != "latest" {
		t.Errorf("push = %q tag=%q, want /images/ghcr.io/acme/agent/push tag=latest", d.pushPath, d.pushQuery.Get("tag"))
	}
}

func TestDockerBuilder_Failures(t *testing.T) {
	tests := []struct {
		name       string
		daemon     *fakeDaemon
		wantErr    string
		wantLog    string
		wantPhases []Phase
		wantPushes int
	}{
		{
			name: "build error message",
			daemon: &fakeDaemon{
				buildResp: `{"stream":"Step 1/2 : RUN false\n"}` + "\n" +
					`{"errorDetail":{"code":1,"message":"The command '/bin/sh -c false' returned a non-zero code: 1"},"error":"The command '/bin/sh -c false' returned a non-zero code: 1"}` + "\n",
			},
			wantErr:    "returned a non-zero code: 1",
			wantLog:    "ERROR: The command",
			wantPhases: []Phase{PhaseBuilding},
		},
		{
			name: "build error without detail",
			daemon: &fakeDaemon{
				buildResp: `{"error":"plain error"}` + "\n",
			},
			wantErr:    "plain error",
			wantPhases: []Phase{PhaseBuilding},
		},
		{
			name: "push error message",
			daemon: &fakeDaemon{
				buildResp: okBuildStream,
				pushResp:  `{"status":"The push refers to repository [localhost:5001/helloagent]"}` + "\n" + `{"errorDetail":{"message":"denied: requested access to the resource is denied"},"error":"denied: requested access to the resource is denied"}` + "\n",
			},
			wantErr:    "denied: requested access",
			wantLog:    "ERROR: denied",
			wantPhases: []Phase{PhaseBuilding, PhasePushing},
			wantPushes: 1,
		},
		{
			name: "daemon rejects build with HTTP error",
			daemon: &fakeDaemon{
				buildStatus: http.StatusInternalServerError,
				buildResp:   `{"message":"daemon exploded"}`,
			},
			wantErr:    "daemon exploded",
			wantPhases: []Phase{PhaseBuilding},
		},
		{
			name: "daemon rejects push with HTTP error",
			daemon: &fakeDaemon{
				buildResp:  okBuildStream,
				pushStatus: http.StatusNotFound,
				pushResp:   `{"message":"No such image: localhost:5001/helloagent:latest"}`,
			},
			wantErr:    "No such image",
			wantPhases: []Phase{PhaseBuilding, PhasePushing},
			wantPushes: 1,
		},
		{
			name: "malformed build stream",
			daemon: &fakeDaemon{
				buildResp: `{"stream": "ok"}` + "\n" + `{not json`,
			},
			wantErr:    "reading docker response",
			wantPhases: []Phase{PhaseBuilding},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBuilder(t, tt.daemon)
			var logw bytes.Buffer
			var ph phaseRecorder
			err := b.Build(context.Background(), bytes.NewReader(nil), "localhost:5001/helloagent:latest", &logw, ph.set)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Build() error = %v, want containing %q", err, tt.wantErr)
			}
			if tt.wantLog != "" && !strings.Contains(logw.String(), tt.wantLog) {
				t.Errorf("log missing %q:\n%s", tt.wantLog, logw.String())
			}
			if len(ph.phases) != len(tt.wantPhases) {
				t.Fatalf("phases = %v, want %v", ph.phases, tt.wantPhases)
			}
			for i, p := range tt.wantPhases {
				if ph.phases[i] != p {
					t.Fatalf("phases = %v, want %v", ph.phases, tt.wantPhases)
				}
			}
			if tt.daemon.pushCalls != tt.wantPushes {
				t.Errorf("push calls = %d, want %d", tt.daemon.pushCalls, tt.wantPushes)
			}
		})
	}
}

func TestDockerBuilder_InvalidImage(t *testing.T) {
	d := &fakeDaemon{}
	b := newTestBuilder(t, d)
	err := b.Build(context.Background(), bytes.NewReader(nil), "bad image;rm", io.Discard, func(Phase) { t.Error("phase must not change") })
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
	if d.buildQuery != nil {
		t.Error("the daemon must not be contacted for an invalid image")
	}
}

func TestDockerBuilder_HonoursContextTimeout(t *testing.T) {
	d := &fakeDaemon{blockBuild: true}
	b := newTestBuilder(t, d)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := b.Build(ctx, bytes.NewReader(nil), "localhost:5001/helloagent:latest", io.Discard, func(Phase) {})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Build() error = %v, want context deadline exceeded", err)
	}
}

func TestDockerBuilder_OverUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are exercised on Linux/macOS")
	}
	d := &fakeDaemon{buildResp: okBuildStream, pushResp: okPushStream}
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := httptest.NewUnstartedServer(d)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	var ph phaseRecorder
	var logw bytes.Buffer
	if err := NewDockerBuilder(sock).Build(context.Background(), bytes.NewReader([]byte("tar")), "localhost:5001/helloagent:latest", &logw, ph.set); err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if string(d.buildBody) != "tar" || d.pushAuth == "" {
		t.Errorf("unexpected daemon state: body=%q auth=%q", d.buildBody, d.pushAuth)
	}
	if !strings.Contains(logw.String(), "Successfully built abc123") {
		t.Errorf("log = %q", logw.String())
	}
}

func TestDockerBuilder_UnreachableSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are exercised on Linux/macOS")
	}
	b := NewDockerBuilder(filepath.Join(t.TempDir(), "missing.sock"))
	err := b.Build(context.Background(), bytes.NewReader(nil), "localhost:5001/helloagent", io.Discard, func(Phase) {})
	if err == nil || !strings.Contains(err.Error(), "contacting docker daemon") {
		t.Fatalf("Build() error = %v, want a docker daemon connection error", err)
	}
}

// buildkitStream is a realistic BuildKit response: trace messages followed by
// the final image-id aux message.
func buildkitStream(t testing.TB) string {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	load := testVertex{digest: "d1", name: "[internal] load build definition from Dockerfile", started: t0}
	loadDone := load
	loadDone.completed = t0.Add(100 * time.Millisecond)
	copyV := testVertex{digest: "d2", name: "[2/3] COPY pyproject.toml /app/", cached: true, started: t0, completed: t0}
	run := testVertex{digest: "d3", name: "[3/3] RUN uv pip install", started: t0}
	runDone := run
	runDone.completed = t0.Add(2 * time.Second)
	return traceMessage(t, statusResponse([]testVertex{load}, nil, nil)) +
		traceMessage(t, statusResponse([]testVertex{loadDone, copyV, run}, nil, nil)) +
		traceMessage(t, statusResponse(nil, [][2]string{{"d3", "Installed 3 packages\n"}}, nil)) +
		traceMessage(t, statusResponse([]testVertex{runDone}, nil, nil)) +
		`{"aux":{"ID":"sha256:abc123"}}` + "\n" +
		`{"stream":"Successfully tagged localhost:5001/helloagent:latest\n"}` + "\n"
}

func TestDockerBuilder_BuildKitTrace(t *testing.T) {
	d := &fakeDaemon{buildResp: buildkitStream(t), pushResp: okPushStream}
	b := newTestBuilder(t, d)

	var logw bytes.Buffer
	var ph phaseRecorder
	if err := b.Build(context.Background(), bytes.NewReader([]byte("tar")), "localhost:5001/helloagent:latest", &logw, ph.set); err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(d.buildVersions) != 1 || d.buildVersions[0] != "2" {
		t.Fatalf("build versions = %v, want [2]", d.buildVersions)
	}
	if d.pushCalls != 1 || len(ph.phases) != 2 || ph.phases[1] != PhasePushing {
		t.Errorf("push calls = %d phases = %v", d.pushCalls, ph.phases)
	}
	log := logw.String()
	for _, want := range []string{
		"#1 [internal] load build definition from Dockerfile\n#1 DONE 0.1s\n",
		"#2 [2/3] COPY pyproject.toml /app/\n#2 CACHED\n",
		"#3 [3/3] RUN uv pip install\n#3 Installed 3 packages\n#3 DONE 2.0s\n",
		"Successfully tagged localhost:5001/helloagent:latest",
		"Pushing localhost:5001/helloagent:latest",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log missing %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "sha256:abc123") || strings.Contains(log, "moby.buildkit") {
		t.Errorf("raw aux payloads must not leak into the log:\n%s", log)
	}
}

func TestDockerBuilder_BuildKitErrorTrace(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	run := testVertex{digest: "d3", name: "[3/3] RUN false", started: t0}
	failed := run
	failed.completed = t0.Add(time.Second)
	failed.errText = `process "/bin/sh -c false" did not complete successfully: exit code: 1`
	stream := traceMessage(t, statusResponse([]testVertex{run}, [][2]string{{"d3", "something went wrong\n"}}, nil)) +
		traceMessage(t, statusResponse([]testVertex{failed}, nil, nil)) +
		`{"errorDetail":{"message":"` + strings.ReplaceAll(failed.errText, `"`, `\"`) + `"},"error":"` + strings.ReplaceAll(failed.errText, `"`, `\"`) + `"}` + "\n"
	d := &fakeDaemon{buildResp: stream}
	b := newTestBuilder(t, d)

	var logw bytes.Buffer
	var ph phaseRecorder
	err := b.Build(context.Background(), bytes.NewReader(nil), "localhost:5001/helloagent:latest", &logw, ph.set)
	if err == nil || !strings.Contains(err.Error(), "did not complete successfully: exit code: 1") {
		t.Fatalf("Build() error = %v", err)
	}
	log := logw.String()
	for _, want := range []string{"#1 [3/3] RUN false", "#1 something went wrong", "#1 ERROR: process", "ERROR: process"} {
		if !strings.Contains(log, want) {
			t.Errorf("log missing %q:\n%s", want, log)
		}
	}
	if len(d.buildVersions) != 1 {
		t.Errorf("a real build error must not trigger the classic fallback; versions = %v", d.buildVersions)
	}
	if d.pushCalls != 0 || len(ph.phases) != 1 {
		t.Errorf("push calls = %d phases = %v, want no push", d.pushCalls, ph.phases)
	}
}

func TestDockerBuilder_ClassicFallbackOnlyWhenBuildKitUnsupported(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		msg          string
		wantFallback bool
	}{
		{"buildkit unsupported on platform", http.StatusBadRequest, "BuildKit is only supported on linux", true},
		{"unsupported builder version", http.StatusBadRequest, "invalid builder version 2", true},
		{"not implemented", http.StatusNotImplemented, "buildkit not supported", true},
		{"unrelated bad request", http.StatusBadRequest, "invalid parameter: t", false},
		{"server error mentioning buildkit", http.StatusInternalServerError, "buildkit exploded", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &fakeDaemon{rejectV2Status: tt.status, rejectV2Msg: tt.msg, classicResp: okBuildStream, pushResp: okPushStream}
			b := newTestBuilder(t, d)
			var logw bytes.Buffer
			err := b.Build(context.Background(), bytes.NewReader([]byte("the-tar")), "localhost:5001/helloagent:latest", &logw, func(Phase) {})

			if !tt.wantFallback {
				if err == nil || !strings.Contains(err.Error(), tt.msg) {
					t.Fatalf("Build() error = %v, want failure containing %q", err, tt.msg)
				}
				if len(d.buildVersions) != 1 || d.pushCalls != 0 {
					t.Fatalf("versions = %v pushes = %d, want a single BuildKit attempt", d.buildVersions, d.pushCalls)
				}
				return
			}
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			if len(d.buildVersions) != 2 || d.buildVersions[0] != "2" || d.buildVersions[1] != "1" {
				t.Fatalf("versions = %v, want [2 1]", d.buildVersions)
			}
			if string(d.buildBodies[0]) != "the-tar" || string(d.buildBodies[1]) != "the-tar" {
				t.Errorf("the context must be re-sent in full on fallback: %q", d.buildBodies)
			}
			if !strings.Contains(logw.String(), "falling back to the classic builder") || !strings.Contains(logw.String(), "Successfully built abc123") {
				t.Errorf("log:\n%s", logw.String())
			}
			if d.pushCalls != 1 {
				t.Errorf("push calls = %d, want 1", d.pushCalls)
			}
		})
	}
}

func TestDockerBuilder_FallbackWorksForNonSeekableContext(t *testing.T) {
	d := &fakeDaemon{rejectV2Status: http.StatusBadRequest, rejectV2Msg: "buildkit unsupported", classicResp: okBuildStream, pushResp: okPushStream}
	b := newTestBuilder(t, d)
	// io.MultiReader is not an io.Seeker.
	err := b.Build(context.Background(), io.MultiReader(strings.NewReader("abc")), "localhost:5001/helloagent:latest", io.Discard, func(Phase) {})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if string(d.buildBodies[0]) != "abc" || string(d.buildBodies[1]) != "abc" {
		t.Errorf("bodies = %q", d.buildBodies)
	}
}