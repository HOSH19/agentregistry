package imagebuild

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func pbBytes(num protowire.Number, v []byte) []byte {
	b := protowire.AppendTag(nil, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}

func pbString(num protowire.Number, s string) []byte { return pbBytes(num, []byte(s)) }

func pbVarint(num protowire.Number, v uint64) []byte {
	b := protowire.AppendTag(nil, num, protowire.VarintType)
	return protowire.AppendVarint(b, v)
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func pbTimestamp(num protowire.Number, t time.Time) []byte {
	return pbBytes(num, cat(pbVarint(1, uint64(t.Unix())), pbVarint(2, uint64(t.Nanosecond()))))
}

type testVertex struct {
	digest, name, errText string
	inputs                []string
	cached                bool
	started, completed    time.Time
}

func pbVertex(v testVertex) []byte {
	parts := [][]byte{pbString(1, v.digest)}
	for _, in := range v.inputs {
		parts = append(parts, pbString(2, in))
	}
	if v.name != "" {
		parts = append(parts, pbString(3, v.name))
	}
	if v.cached {
		parts = append(parts, pbVarint(4, 1))
	}
	if !v.started.IsZero() {
		parts = append(parts, pbTimestamp(5, v.started))
	}
	if !v.completed.IsZero() {
		parts = append(parts, pbTimestamp(6, v.completed))
	}
	if v.errText != "" {
		parts = append(parts, pbString(7, v.errText))
	}
	return cat(parts...)
}

func pbLog(digest, msg string) []byte {
	return cat(pbString(1, digest), pbTimestamp(2, time.Unix(1_700_000_000, 0)), pbVarint(3, 1), pbString(4, msg))
}

func pbWarning(digest, short string) []byte {
	return cat(pbString(1, digest), pbVarint(2, 1), pbString(3, short), pbString(4, "detail"))
}

// statusResponse builds a StatusResponse. Unsupported fields (statuses) are
// included to prove they are skipped.
func statusResponse(vertexes []testVertex, logs [][2]string, warnings [][2]string) []byte {
	var parts [][]byte
	for _, v := range vertexes {
		parts = append(parts, pbBytes(1, pbVertex(v)))
	}
	parts = append(parts, pbBytes(2, cat(pbString(1, "id"), pbString(2, "sha256:x"), pbVarint(5, 10))))
	for _, l := range logs {
		parts = append(parts, pbBytes(3, pbLog(l[0], l[1])))
	}
	for _, w := range warnings {
		parts = append(parts, pbBytes(4, pbWarning(w[0], w[1])))
	}
	return cat(parts...)
}

// traceMessage wraps a StatusResponse as the JSON line the daemon streams.
func traceMessage(t testing.TB, sr []byte) string {
	t.Helper()
	line, err := json.Marshal(map[string]string{"id": buildkitTraceID, "aux": base64.StdEncoding.EncodeToString(sr)})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

func TestDecodeStatusResponse(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 500_000_000).UTC()
	t1 := t0.Add(1500 * time.Millisecond)

	tests := []struct {
		name    string
		input   []byte
		check   func(t *testing.T, st traceStatus)
		wantErr bool
	}{
		{
			name:  "empty message",
			input: nil,
			check: func(t *testing.T, st traceStatus) {
				if len(st.Vertexes)+len(st.Logs)+len(st.Warnings) != 0 {
					t.Fatalf("expected empty, got %+v", st)
				}
			},
		},
		{
			name: "vertex with all fields",
			input: statusResponse([]testVertex{{
				digest: "sha256:aaa", name: "[2/3] COPY a b", inputs: []string{"sha256:prev"},
				cached: true, started: t0, completed: t1, errText: "boom",
			}}, nil, nil),
			check: func(t *testing.T, st traceStatus) {
				if len(st.Vertexes) != 1 {
					t.Fatalf("vertexes = %+v", st.Vertexes)
				}
				v := st.Vertexes[0]
				if v.Digest != "sha256:aaa" || v.Name != "[2/3] COPY a b" || !v.Cached || v.Error != "boom" {
					t.Errorf("vertex = %+v", v)
				}
				if !v.Started.Equal(t0) || !v.Completed.Equal(t1) {
					t.Errorf("times = %v / %v, want %v / %v", v.Started, v.Completed, t0, t1)
				}
			},
		},
		{
			name:  "vertex without timestamps",
			input: statusResponse([]testVertex{{digest: "sha256:bbb", name: "n"}}, nil, nil),
			check: func(t *testing.T, st traceStatus) {
				v := st.Vertexes[0]
				if !v.Started.IsZero() || !v.Completed.IsZero() || v.Cached || v.Error != "" {
					t.Errorf("vertex = %+v", v)
				}
			},
		},
		{
			name:  "logs",
			input: statusResponse(nil, [][2]string{{"sha256:aaa", "hello\n"}, {"sha256:bbb", "world"}}, nil),
			check: func(t *testing.T, st traceStatus) {
				if len(st.Logs) != 2 || st.Logs[0].Vertex != "sha256:aaa" || string(st.Logs[0].Msg) != "hello\n" || string(st.Logs[1].Msg) != "world" {
					t.Errorf("logs = %+v", st.Logs)
				}
			},
		},
		{
			name:  "warnings",
			input: statusResponse(nil, nil, [][2]string{{"sha256:aaa", "FromAsCasing"}}),
			check: func(t *testing.T, st traceStatus) {
				if len(st.Warnings) != 1 || st.Warnings[0].Short != "FromAsCasing" || st.Warnings[0].Vertex != "sha256:aaa" {
					t.Errorf("warnings = %+v", st.Warnings)
				}
			},
		},
		{
			name:  "unknown top-level fields are skipped",
			input: cat(pbVarint(9, 7), pbString(10, "x"), protowire.AppendTag(nil, 11, protowire.Fixed32Type), protowire.AppendFixed32(nil, 1), pbBytes(1, pbVertex(testVertex{digest: "d", name: "n"}))),
			check: func(t *testing.T, st traceStatus) {
				if len(st.Vertexes) != 1 || st.Vertexes[0].Name != "n" {
					t.Errorf("vertexes = %+v", st.Vertexes)
				}
			},
		},
		{name: "truncated length", input: []byte{0x0a, 0x10, 0x01}, wantErr: true},
		{name: "garbage tag", input: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, wantErr: true},
		{name: "corrupt nested vertex", input: pbBytes(1, []byte{0x1a, 0x7f, 'x'}), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, err := decodeStatusResponse(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("decodeStatusResponse() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil {
				tt.check(t, st)
			}
		})
	}
}

func TestBuildkitRenderer(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	render := func(msgs ...[]byte) string {
		var out bytes.Buffer
		r := newBuildkitRenderer(&out)
		for _, m := range msgs {
			r.RenderAux(base64.StdEncoding.EncodeToString(m))
		}
		r.Flush()
		return out.String()
	}

	t.Run("vertex lifecycle is printed once", func(t *testing.T) {
		start := testVertex{digest: "d1", name: "[internal] load build definition from Dockerfile", started: t0}
		done := start
		done.completed = t0.Add(300 * time.Millisecond)
		got := render(
			statusResponse([]testVertex{start}, nil, nil),
			statusResponse([]testVertex{start}, nil, nil), // repeated update
			statusResponse([]testVertex{done}, nil, nil),
			statusResponse([]testVertex{done}, nil, nil),
		)
		want := "#1 [internal] load build definition from Dockerfile\n#1 DONE 0.3s\n"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("cached vertex", func(t *testing.T) {
		v := testVertex{digest: "d1", name: "[stage 3/9] COPY pyproject.toml /app/", cached: true, started: t0, completed: t0}
		got := render(statusResponse([]testVertex{v}, nil, nil), statusResponse([]testVertex{v}, nil, nil))
		if want := "#1 [stage 3/9] COPY pyproject.toml /app/\n#1 CACHED\n"; got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("logs are line buffered and \\r splits lines", func(t *testing.T) {
		v := testVertex{digest: "d1", name: "RUN uv pip install", started: t0}
		got := render(
			statusResponse([]testVertex{v}, [][2]string{{"d1", "Resolved 3 pack"}}, nil),
			statusResponse(nil, [][2]string{{"d1", "ages\nInstalled 3\rprogress 50%\r\n\n"}}, nil),
			statusResponse(nil, [][2]string{{"d1", "trailing without newline"}}, nil),
		)
		want := "#1 RUN uv pip install\n#1 Resolved 3 packages\n#1 Installed 3\n#1 progress 50%\n#1 trailing without newline\n"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("numbering follows first appearance and logs may precede vertex info", func(t *testing.T) {
		got := render(
			statusResponse([]testVertex{{digest: "a", name: "first", started: t0}, {digest: "b", name: "second", started: t0}}, nil, nil),
			statusResponse(nil, [][2]string{{"b", "out-b\n"}, {"a", "out-a\n"}}, nil),
		)
		want := "#1 first\n#2 second\n#2 out-b\n#1 out-a\n"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("vertex error printed once with pending output first", func(t *testing.T) {
		v := testVertex{digest: "d1", name: "RUN false", started: t0}
		failed := v
		failed.completed = t0.Add(time.Second)
		failed.errText = `process "/bin/sh -c false" did not complete successfully: exit code: 1`
		got := render(
			statusResponse([]testVertex{v}, [][2]string{{"d1", "partial"}}, nil),
			statusResponse([]testVertex{failed}, nil, nil),
			statusResponse([]testVertex{failed}, nil, nil),
		)
		want := "#1 RUN false\n#1 partial\n#1 ERROR: " + failed.errText + "\n"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("warnings", func(t *testing.T) {
		got := render(statusResponse([]testVertex{{digest: "d1", name: "FROM x", started: t0}}, nil, [][2]string{{"d1", "FromAsCasing: 'as' and 'FROM' keywords' casing do not match"}}))
		if !strings.Contains(got, "#1 WARN: FromAsCasing") {
			t.Fatalf("got:\n%s", got)
		}
	})

	t.Run("undecodable payload is noted once and does not panic", func(t *testing.T) {
		var out bytes.Buffer
		r := newBuildkitRenderer(&out)
		r.RenderAux("!!!not base64!!!")
		r.RenderAux(base64.StdEncoding.EncodeToString([]byte{0x0a, 0x10, 0x01}))
		if n := strings.Count(out.String(), "unreadable BuildKit progress"); n != 1 {
			t.Fatalf("expected one note, got %d:\n%s", n, out.String())
		}
	})
}
