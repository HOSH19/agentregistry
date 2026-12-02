package imagebuild

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	// dockerBaseURL is a placeholder host: the unix-socket transport ignores it.
	dockerBaseURL = "http://docker"
	// maxErrorBodyBytes bounds how much of a non-200 daemon response is read.
	maxErrorBodyBytes = 64 << 10
)

// emptyRegistryAuth is the base64 of "{}". The daemon requires an
// X-Registry-Auth header on push even for an unauthenticated registry.
var emptyRegistryAuth = base64.StdEncoding.EncodeToString([]byte("{}"))

// dockerBuilder implements Builder against the Docker Engine HTTP API.
type dockerBuilder struct {
	client  *http.Client
	baseURL string
}

var _ Builder = (*dockerBuilder)(nil)

// NewDockerBuilder returns a Builder that talks to the Docker daemon over the
// unix socket at socketPath using plain HTTP (no Docker SDK, no docker CLI).
// Request lifetimes are governed by the context passed to Build, so the client
// has no overall timeout.
func NewDockerBuilder(socketPath string) Builder {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
	}
	return newDockerBuilder(&http.Client{Transport: transport}, dockerBaseURL)
}

func newDockerBuilder(client *http.Client, baseURL string) *dockerBuilder {
	return &dockerBuilder{client: client, baseURL: strings.TrimRight(baseURL, "/")}
}

// Build builds image from contextTar and pushes it. The build uses BuildKit
// (`version=2`); the classic builder is used only if the daemon rejects that
// version as unsupported. Genuine build errors never trigger the fallback.
func (b *dockerBuilder) Build(ctx context.Context, contextTar io.Reader, image string, logw io.Writer, setPhase func(Phase)) error {
	ref, err := ParseImageRef(image)
	if err != nil {
		return err
	}

	// The context may need to be sent twice (BuildKit attempt, then classic).
	body, ok := contextTar.(io.ReadSeeker)
	if !ok {
		data, err := io.ReadAll(contextTar)
		if err != nil {
			return fmt.Errorf("reading build context: %w", err)
		}
		body = bytes.NewReader(data)
	}

	setPhase(PhaseBuilding)
	err = b.build(ctx, body, image, "2", logw)
	var statusErr *daemonStatusError
	if errors.As(err, &statusErr) && statusErr.buildKitUnsupported() {
		fmt.Fprintf(logw, "BuildKit is not available on this daemon (%s); falling back to the classic builder\n", statusErr.msg)
		if _, serr := body.Seek(0, io.SeekStart); serr != nil {
			return fmt.Errorf("rewinding build context: %w", serr)
		}
		err = b.build(ctx, body, image, "1", logw)
	}
	if err != nil {
		return err
	}

	setPhase(PhasePushing)
	fmt.Fprintf(logw, "Pushing %s\n", ref)
	pushReq, err := b.newRequest(ctx, "/images/"+ref.Name+"/push", url.Values{"tag": {ref.Tag}}, nil)
	if err != nil {
		return fmt.Errorf("building request for docker push: %w", err)
	}
	pushReq.Header.Set("X-Registry-Auth", emptyRegistryAuth)
	return b.streamJSON(pushReq, "docker push", logw)
}

// build runs one POST /build with the given builder version ("2" = BuildKit).
func (b *dockerBuilder) build(ctx context.Context, contextTar io.Reader, image, version string, logw io.Writer) error {
	query := url.Values{"t": {image}, "rm": {"1"}, "forcerm": {"1"}, "version": {version}}
	req, err := b.newRequest(ctx, "/build", query, contextTar)
	if err != nil {
		return fmt.Errorf("building request for docker build: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-tar")
	return b.streamJSON(req, "docker build", logw)
}

// daemonStatusError is a non-200 response from the daemon.
type daemonStatusError struct {
	op     string
	status int
	msg    string
}

func (e *daemonStatusError) Error() string {
	return fmt.Sprintf("%s: docker daemon returned %d %s: %s", e.op, e.status, http.StatusText(e.status), e.msg)
}

// buildKitUnsupported reports whether the daemon refused the request because
// the BuildKit builder version is not supported (as opposed to a build error).
func (e *daemonStatusError) buildKitUnsupported() bool {
	switch e.status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusNotImplemented:
	default:
		return false
	}
	m := strings.ToLower(e.msg)
	return strings.Contains(m, "buildkit") || strings.Contains(m, "builder version") ||
		strings.Contains(m, "unsupported") || strings.Contains(m, "not supported") || strings.Contains(m, "invalid version")
}
func (b *dockerBuilder) newRequest(ctx context.Context, path string, query url.Values, body io.Reader) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+path+"?"+query.Encode(), body)
}

// jsonMessage is one element of the daemon's streamed progress response.
type jsonMessage struct {
	Stream      string `json:"stream"`
	Status      string `json:"status"`
	ID          string `json:"id"`
	Progress    string `json:"progress"`
	Error       string          `json:"error"`
	Aux         json.RawMessage `json:"aux"`
	ErrorDetail *struct {
		Message string `json:"message"`
	} `json:"errorDetail"`
}

// streamJSON sends req and relays the streamed JSON messages to logw as text.
// An "error" message (or a non-200 status) is returned as an error.
func (b *dockerBuilder) streamJSON(req *http.Request, op string, logw io.Writer) error {
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: contacting docker daemon: %w", op, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return &daemonStatusError{op: op, status: resp.StatusCode, msg: readDaemonError(resp.Body)}
	}

	dec := json.NewDecoder(resp.Body)
	var lastStatus string
	trace := newBuildkitRenderer(logw)
	defer trace.Flush()
	for {
		var msg jsonMessage
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if ctxErr := req.Context().Err(); ctxErr != nil {
				return fmt.Errorf("%s: %w", op, ctxErr)
			}
			return fmt.Errorf("%s: reading docker response: %w", op, err)
		}
		if msg.ID == buildkitTraceID {
			var aux string
			if json.Unmarshal(msg.Aux, &aux) == nil {
				trace.RenderAux(aux)
			}
			continue
		}
		if text := msg.errorText(); text != "" {
			trace.Flush() // buffered output belongs before the error line
			fmt.Fprintf(logw, "ERROR: %s\n", text)
			return fmt.Errorf("%s failed: %s", op, text)
		}
		if line := msg.statusLine(); line != "" {
			// The daemon repeats identical statuses (e.g. one "Waiting" per
			// layer update); keep the log readable.
			if line == lastStatus {
				continue
			}
			lastStatus = line
		}
		writeMessage(logw, msg)
	}
}

// statusLine is the rendered text of a status (non-stream, non-progress)
// message, or "" if the message is something else.
func (m jsonMessage) statusLine() string {
	if m.Stream != "" || m.Status == "" || m.Progress != "" {
		return ""
	}
	if m.ID != "" {
		return m.ID + ": " + m.Status
	}
	return m.Status
}

func (m jsonMessage) errorText() string {
	if m.ErrorDetail != nil && m.ErrorDetail.Message != "" {
		return m.ErrorDetail.Message
	}
	return m.Error
}

// writeMessage renders a message as log text. In-flight progress updates are
// skipped (they are redrawn many times per layer and are noise in a log).
func writeMessage(w io.Writer, m jsonMessage) {
	if m.Stream != "" {
		io.WriteString(w, m.Stream)
		return
	}
	if line := m.statusLine(); line != "" {
		io.WriteString(w, line+"\n")
	}
}

// readDaemonError extracts {"message": "..."} from an error body, falling back
// to the raw text.
func readDaemonError(r io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes))
	var body struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &body) == nil && body.Message != "" {
		return body.Message
	}
	return strings.TrimSpace(string(raw))
}
