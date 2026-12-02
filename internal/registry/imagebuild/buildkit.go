package imagebuild

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// buildkitTraceID is the message id the daemon uses for BuildKit progress.
const buildkitTraceID = "moby.buildkit.trace"

// BuildKit streams progress as base64 protobuf `controlapi.StatusResponse`
// messages. Only the small subset needed for a readable log is decoded here by
// hand with protowire, which avoids depending on github.com/moby/buildkit.
//
//	StatusResponse { repeated Vertex vertexes = 1; repeated VertexStatus statuses = 2;
//	                 repeated VertexLog logs = 3; repeated VertexWarning warnings = 4; }
//	Vertex         { string digest = 1; repeated string inputs = 2; string name = 3;
//	                 bool cached = 4; Timestamp started = 5; Timestamp completed = 6; string error = 7; }
//	VertexLog      { string vertex = 1; Timestamp timestamp = 2; int64 stream = 3; bytes msg = 4; }
//	VertexWarning  { string vertex = 1; int64 level = 2; bytes short = 3; repeated bytes detail = 4; }
type traceVertex struct {
	Digest    string
	Name      string
	Cached    bool
	Started   time.Time
	Completed time.Time
	Error     string
}

type traceLog struct {
	Vertex string
	Msg    []byte
}

type traceWarning struct {
	Vertex string
	Short  string
}

type traceStatus struct {
	Vertexes []traceVertex
	Logs     []traceLog
	Warnings []traceWarning
}

type pbField struct {
	num    protowire.Number
	isData bool
	data   []byte
	varint uint64
}

// forEachField walks the fields of one protobuf message, skipping wire types
// the subset does not use.
func forEachField(b []byte, fn func(pbField) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		switch typ {
		case protowire.BytesType:
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return protowire.ParseError(n)
			}
			b = b[n:]
			if err := fn(pbField{num: num, isData: true, data: v}); err != nil {
				return err
			}
		case protowire.VarintType:
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return protowire.ParseError(n)
			}
			b = b[n:]
			if err := fn(pbField{num: num, varint: v}); err != nil {
				return err
			}
		default:
			n := protowire.ConsumeFieldValue(num, typ, b)
			if n < 0 {
				return protowire.ParseError(n)
			}
			b = b[n:]
		}
	}
	return nil
}

// decodeStatusResponse decodes the supported subset of a StatusResponse.
func decodeStatusResponse(b []byte) (traceStatus, error) {
	var out traceStatus
	err := forEachField(b, func(f pbField) error {
		if !f.isData {
			return nil
		}
		switch f.num {
		case 1:
			v, err := decodeVertex(f.data)
			if err != nil {
				return fmt.Errorf("vertex: %w", err)
			}
			out.Vertexes = append(out.Vertexes, v)
		case 3:
			l, err := decodeLog(f.data)
			if err != nil {
				return fmt.Errorf("log: %w", err)
			}
			out.Logs = append(out.Logs, l)
		case 4:
			w, err := decodeWarning(f.data)
			if err != nil {
				return fmt.Errorf("warning: %w", err)
			}
			out.Warnings = append(out.Warnings, w)
		}
		return nil
	})
	return out, err
}

func decodeVertex(b []byte) (traceVertex, error) {
	var v traceVertex
	err := forEachField(b, func(f pbField) error {
		switch {
		case f.num == 1 && f.isData:
			v.Digest = string(f.data)
		case f.num == 3 && f.isData:
			v.Name = string(f.data)
		case f.num == 4 && !f.isData:
			v.Cached = f.varint != 0
		case f.num == 5 && f.isData:
			t, err := decodeTimestamp(f.data)
			if err != nil {
				return err
			}
			v.Started = t
		case f.num == 6 && f.isData:
			t, err := decodeTimestamp(f.data)
			if err != nil {
				return err
			}
			v.Completed = t
		case f.num == 7 && f.isData:
			v.Error = string(f.data)
		}
		return nil
	})
	return v, err
}

func decodeLog(b []byte) (traceLog, error) {
	var l traceLog
	err := forEachField(b, func(f pbField) error {
		switch {
		case f.num == 1 && f.isData:
			l.Vertex = string(f.data)
		case f.num == 4 && f.isData:
			l.Msg = append([]byte(nil), f.data...)
		}
		return nil
	})
	return l, err
}

func decodeWarning(b []byte) (traceWarning, error) {
	var w traceWarning
	err := forEachField(b, func(f pbField) error {
		switch {
		case f.num == 1 && f.isData:
			w.Vertex = string(f.data)
		case f.num == 3 && f.isData:
			w.Short = string(f.data)
		}
		return nil
	})
	return w, err
}

// decodeTimestamp decodes google.protobuf.Timestamp. A present-but-empty
// message yields the Unix epoch, which still counts as "set" for callers that
// test with IsZero (the epoch is not the zero time.Time).
func decodeTimestamp(b []byte) (time.Time, error) {
	var sec, nsec int64
	err := forEachField(b, func(f pbField) error {
		if f.isData {
			return nil
		}
		switch f.num {
		case 1:
			sec = int64(f.varint)
		case 2:
			nsec = int64(int32(f.varint))
		}
		return nil
	})
	return time.Unix(sec, nsec).UTC(), err
}

// buildkitRenderer turns decoded BuildKit status into plain-progress style log
// text ("#5 [3/9] COPY ...", "#5 CACHED", "#5 <output>", "#5 ERROR: ..."),
// printing each vertex transition once.
type buildkitRenderer struct {
	w        io.Writer
	vertices map[string]*vertexState
	order    []*vertexState
	next     int
	badTrace bool
}

type vertexState struct {
	num       int
	name      string
	named     bool
	started   bool
	completed bool
	cached    bool
	errored   bool
	pending   []byte // partial log line
}

func newBuildkitRenderer(w io.Writer) *buildkitRenderer {
	return &buildkitRenderer{w: w, vertices: make(map[string]*vertexState)}
}

func (r *buildkitRenderer) vertex(digest string) *vertexState {
	v, ok := r.vertices[digest]
	if !ok {
		r.next++
		v = &vertexState{num: r.next}
		r.vertices[digest] = v
		r.order = append(r.order, v)
	}
	return v
}

// RenderAux handles the aux payload of a "moby.buildkit.trace" message: a JSON
// string holding base64 protobuf. Undecodable payloads are noted once and
// otherwise ignored; progress rendering must never fail a build.
func (r *buildkitRenderer) RenderAux(auxJSONString string) {
	raw, err := base64.StdEncoding.DecodeString(auxJSONString)
	if err == nil {
		var st traceStatus
		if st, err = decodeStatusResponse(raw); err == nil {
			r.render(st)
			return
		}
	}
	if !r.badTrace {
		r.badTrace = true
		fmt.Fprintf(r.w, "(unreadable BuildKit progress message: %v)\n", err)
	}
}

func (r *buildkitRenderer) render(st traceStatus) {
	for _, tv := range st.Vertexes {
		v := r.vertex(tv.Digest)
		if tv.Name != "" {
			v.name = tv.Name
		}
		if !v.named && v.name != "" {
			v.named = true
			fmt.Fprintf(r.w, "#%d %s\n", v.num, v.name)
		}
		if tv.Cached && !v.cached {
			v.cached = true
			fmt.Fprintf(r.w, "#%d CACHED\n", v.num)
		}
		if !tv.Started.IsZero() {
			v.started = true
		}
		if tv.Error != "" && !v.errored {
			v.errored = true
			r.flushVertex(v)
			fmt.Fprintf(r.w, "#%d ERROR: %s\n", v.num, tv.Error)
		}
		if !tv.Completed.IsZero() && !v.completed {
			v.completed = true
			r.flushVertex(v)
			switch {
			case tv.Error != "" || tv.Cached:
			case !tv.Started.IsZero():
				fmt.Fprintf(r.w, "#%d DONE %.1fs\n", v.num, tv.Completed.Sub(tv.Started).Seconds())
			default:
				fmt.Fprintf(r.w, "#%d DONE\n", v.num)
			}
		}
	}
	for _, l := range st.Logs {
		r.writeLog(r.vertex(l.Vertex), l.Msg)
	}
	for _, w := range st.Warnings {
		v := r.vertex(w.Vertex)
		fmt.Fprintf(r.w, "#%d WARN: %s\n", v.num, w.Short)
	}
}

// writeLog emits complete lines of a vertex's output, buffering a trailing
// partial line until more arrives. Both \n and \r end a line so progress bars
// redrawn with \r do not build one enormous line.
func (r *buildkitRenderer) writeLog(v *vertexState, msg []byte) {
	buf := append(v.pending, msg...)
	for {
		i := bytes.IndexAny(buf, "\r\n")
		if i < 0 {
			break
		}
		if line := strings.TrimSpace(string(buf[:i])); line != "" {
			fmt.Fprintf(r.w, "#%d %s\n", v.num, line)
		}
		buf = buf[i+1:]
	}
	v.pending = append([]byte(nil), buf...)
}

func (r *buildkitRenderer) flushVertex(v *vertexState) {
	if line := strings.TrimSpace(string(v.pending)); line != "" {
		fmt.Fprintf(r.w, "#%d %s\n", v.num, line)
	}
	v.pending = nil
}

// Flush writes any buffered partial lines; call when the stream ends.
func (r *buildkitRenderer) Flush() {
	for _, v := range r.order {
		r.flushVertex(v)
	}
}
