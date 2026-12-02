package imagebuild_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agentregistry-dev/agentregistry/internal/registry/api/handlers/v0/imagebuild"
	ib "github.com/agentregistry-dev/agentregistry/internal/registry/imagebuild"
)

const (
	maxContext = 1024 // bytes; small so oversize cases stay cheap
	goodImage  = "localhost:5001/helloagent:latest"
)

// fakeBuilder records invocations and optionally blocks until released.
type fakeBuilder struct {
	calls   atomic.Int32
	release chan struct{} // nil = finish immediately
	started chan struct{}
	err     error
}

func (f *fakeBuilder) Build(ctx context.Context, tarData io.Reader, image string, logw io.Writer, setPhase func(ib.Phase)) error {
	f.calls.Add(1)
	if f.started != nil {
		select {
		case <-f.started:
		default:
			close(f.started)
		}
	}
	setPhase(ib.PhaseBuilding)
	fmt.Fprintf(logw, "building %s\n", image)
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.err != nil {
		return f.err
	}
	setPhase(ib.PhasePushing)
	fmt.Fprintf(logw, "pushed %s\n", image)
	return nil
}

func problemDetail(t *testing.T, body string) string {
	t.Helper()
	var p struct {
		Detail string `json:"detail"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &p), body)
	return p.Detail
}

func allowAll(context.Context) bool { return true }
func denyAll(context.Context) bool  { return false }

func newAPI(t *testing.T, cfg imagebuild.Config) humatest.TestAPI {
	t.Helper()
	cfg.BasePrefix = "/v0"
	_, api := humatest.New(t)
	imagebuild.Register(api, cfg)
	return api
}

func enabledCfg(builder ib.Builder) imagebuild.Config {
	return imagebuild.Config{
		Enabled:         true,
		Service:         ib.NewManager(builder, ib.Options{MaxContextBytes: maxContext, Timeout: time.Minute}),
		IsAdmin:         allowAll,
		MaxContextBytes: maxContext,
	}
}

func buildTar(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	return buf.Bytes()
}

func goodTar(t *testing.T) []byte {
	return buildTar(t, map[string]string{"Dockerfile": "FROM scratch\n"})
}

func postBuild(api humatest.TestAPI, query string, body []byte) *httptest.ResponseRecorder {
	return api.Post("/v0/image-builds"+query, "Content-Type: application/x-tar", bytes.NewReader(body))
}

func TestConfig_ReportsEnabled(t *testing.T) {
	tests := []struct {
		name string
		cfg  imagebuild.Config
		want bool
	}{
		{"enabled", enabledCfg(&fakeBuilder{}), true},
		{"disabled", imagebuild.Config{Enabled: false, Service: ib.NewManager(&fakeBuilder{}, ib.Options{MaxContextBytes: 1})}, false},
		{"enabled without service", imagebuild.Config{Enabled: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := newAPI(t, tt.cfg).Get("/v0/image-builds/config")
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			assert.JSONEq(t, fmt.Sprintf(`{"enabled":%v}`, tt.want), resp.Body.String())
		})
	}
}

func TestConfig_AvailableToNonAdmins(t *testing.T) {
	cfg := enabledCfg(&fakeBuilder{})
	cfg.IsAdmin = denyAll
	resp := newAPI(t, cfg).Get("/v0/image-builds/config")
	require.Equal(t, http.StatusOK, resp.Code)
	assert.JSONEq(t, `{"enabled":true}`, resp.Body.String())
}

func TestDisabled_Returns501(t *testing.T) {
	fb := &fakeBuilder{}
	cfg := enabledCfg(fb)
	cfg.Enabled = false
	api := newAPI(t, cfg)

	resp := postBuild(api, "?image="+goodImage, goodTar(t))
	require.Equal(t, http.StatusNotImplemented, resp.Code, resp.Body.String())

	resp = api.Get("/v0/image-builds/anything")
	require.Equal(t, http.StatusNotImplemented, resp.Code, resp.Body.String())
	assert.Zero(t, fb.calls.Load())
}

func TestNonAdmin_Returns403(t *testing.T) {
	for name, isAdmin := range map[string]func(context.Context) bool{"denied": denyAll, "nil gate fails closed": nil} {
		t.Run(name, func(t *testing.T) {
			fb := &fakeBuilder{}
			cfg := enabledCfg(fb)
			cfg.IsAdmin = isAdmin
			api := newAPI(t, cfg)

			resp := postBuild(api, "?image="+goodImage, goodTar(t))
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())

			resp = api.Get("/v0/image-builds/anything")
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
			assert.Zero(t, fb.calls.Load())
		})
	}
}

func TestStart_BadInput(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		body       []byte
		wantStatus int
		wantDetail string
	}{
		{"missing image", "", goodTar(t), http.StatusBadRequest, "image reference is required"},
		{"invalid image", "?image=bad%20image%3Brm", goodTar(t), http.StatusBadRequest, "image"},
		{"digest image", "?image=localhost:5001/a@sha256:" + strings.Repeat("a", 64), goodTar(t), http.StatusBadRequest, "image"},
		{"no Dockerfile", "?image=" + goodImage, buildTar(t, map[string]string{"main.py": "x"}), http.StatusBadRequest, "Dockerfile"},
		{"unsafe path", "?image=" + goodImage, buildTar(t, map[string]string{"Dockerfile": "x", "../evil": "y"}), http.StatusBadRequest, "escapes"},
		{"not a tar", "?image=" + goodImage, []byte(strings.Repeat("this is not a tar archive ", 50)), http.StatusBadRequest, "tar"},
		{"empty body", "?image=" + goodImage, nil, http.StatusBadRequest, "body is required"},
		{"content over cap", "?image=" + goodImage, buildTar(t, map[string]string{"Dockerfile": strings.Repeat("a", maxContext+1)}), http.StatusRequestEntityTooLarge, "too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fb := &fakeBuilder{}
			resp := postBuild(newAPI(t, enabledCfg(fb)), tt.query, tt.body)
			require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
			assert.Contains(t, problemDetail(t, resp.Body.String()), tt.wantDetail)
			assert.Zero(t, fb.calls.Load(), "the builder must not run for rejected input")
		})
	}
}

func TestStart_OversizeBodyReturns413(t *testing.T) {
	fb := &fakeBuilder{}
	api := newAPI(t, enabledCfg(fb))
	// The request body limit is the context cap plus tar-overhead slack.
	body := bytes.Repeat([]byte{0}, maxContext+(8<<20)+1)

	resp := postBuild(api, "?image="+goodImage, body)
	require.Equal(t, http.StatusRequestEntityTooLarge, resp.Code, resp.Body.String())
	assert.Zero(t, fb.calls.Load())
}

func TestStart_ConcurrentBuildReturns409(t *testing.T) {
	fb := &fakeBuilder{release: make(chan struct{}), started: make(chan struct{})}
	api := newAPI(t, enabledCfg(fb))

	resp := postBuild(api, "?image="+goodImage, goodTar(t))
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	<-fb.started

	resp = postBuild(api, "?image=localhost:5001/other:latest", goodTar(t))
	require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
	assert.Contains(t, problemDetail(t, resp.Body.String()), "already in progress")

	close(fb.release)
}

func TestGet_UnknownIDReturns404(t *testing.T) {
	resp := newAPI(t, enabledCfg(&fakeBuilder{})).Get("/v0/image-builds/does-not-exist")
	require.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
}

func TestGet_RejectsNegativeSince(t *testing.T) {
	resp := newAPI(t, enabledCfg(&fakeBuilder{})).Get("/v0/image-builds/x?since=-1")
	require.GreaterOrEqual(t, resp.Code, 400, resp.Body.String())
	require.Less(t, resp.Code, 500, resp.Body.String())
}

type statusBody struct {
	ID         string `json:"id"`
	Image      string `json:"image"`
	Status     string `json:"status"`
	Phase      string `json:"phase"`
	Log        string `json:"log"`
	NextOffset int64  `json:"nextOffset"`
	Error      string `json:"error"`
}

func pollUntilDone(t *testing.T, api humatest.TestAPI, id string) (statusBody, string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp := api.Get("/v0/image-builds/" + id)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var body statusBody
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		if body.Status != "running" {
			return body, resp.Body.String()
		}
		require.True(t, time.Now().Before(deadline), "build did not finish")
		time.Sleep(5 * time.Millisecond)
	}
}

func TestHappyPath_AcceptedThenSucceeded(t *testing.T) {
	fb := &fakeBuilder{}
	api := newAPI(t, enabledCfg(fb))

	resp := postBuild(api, "?image="+goodImage, goodTar(t))
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	var started struct {
		ID     string `json:"id"`
		Image  string `json:"image"`
		Status string `json:"status"`
		Phase  string `json:"phase"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &started))
	assert.NotEmpty(t, started.ID)
	assert.Equal(t, goodImage, started.Image)
	assert.Equal(t, "running", started.Status)
	assert.Equal(t, "building", started.Phase)

	done, raw := pollUntilDone(t, api, started.ID)
	assert.Equal(t, started.ID, done.ID)
	assert.Equal(t, goodImage, done.Image)
	assert.Equal(t, "succeeded", done.Status)
	assert.Equal(t, "done", done.Phase)
	assert.Equal(t, "building "+goodImage+"\npushed "+goodImage+"\n", done.Log)
	assert.Equal(t, int64(len(done.Log)), done.NextOffset)
	assert.NotContains(t, raw, `"error"`, "error must be omitted when empty")

	// Incremental read from the returned offset yields nothing new.
	resp = api.Get(fmt.Sprintf("/v0/image-builds/%s?since=%d", started.ID, done.NextOffset))
	require.Equal(t, http.StatusOK, resp.Code)
	var tail statusBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &tail))
	assert.Empty(t, tail.Log)
	assert.Equal(t, done.NextOffset, tail.NextOffset)

	// And a partial offset returns only the remainder.
	resp = api.Get(fmt.Sprintf("/v0/image-builds/%s?since=%d", started.ID, len("building ")))
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &tail))
	assert.True(t, strings.HasPrefix(tail.Log, goodImage+"\n"), tail.Log)
	assert.Equal(t, int32(1), fb.calls.Load())
}

func TestHappyPath_FailureReportsError(t *testing.T) {
	fb := &fakeBuilder{err: fmt.Errorf("docker build failed: boom")}
	api := newAPI(t, enabledCfg(fb))

	resp := postBuild(api, "?image="+goodImage, goodTar(t))
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	var started statusBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &started))

	done, _ := pollUntilDone(t, api, started.ID)
	assert.Equal(t, "failed", done.Status)
	assert.Equal(t, "building", done.Phase)
	assert.Equal(t, "docker build failed: boom", done.Error)
}
