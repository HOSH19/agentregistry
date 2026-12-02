package imagebuild

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type tarEntry struct {
	name     string
	body     string
	typeflag byte // 0 means regular file
	link     string
	mode     int64
}

// makeTar builds a tar from entries without applying any of the sanitizer's rules.
func makeTar(t testing.TB, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		flag := e.typeflag
		if flag == 0 {
			flag = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{Name: e.name, Typeflag: flag, Mode: mode, Linkname: e.link}
		if flag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", e.name, err)
		}
		if flag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatalf("Write(%q): %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// readTar returns name -> content for every entry of a tar.
func readTar(t testing.TB, data []byte) map[string]string {
	t.Helper()
	got := map[string]string{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatalf("reading sanitized tar: %v", err)
		}
		body, _ := io.ReadAll(tr)
		got[hdr.Name] = string(body)
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestSanitizeContext(t *testing.T) {
	const dockerfile = "FROM scratch\n"
	tests := []struct {
		name      string
		entries   []tarEntry
		maxBytes  int64
		wantErr   error // matched with errors.Is; nil means success
		wantFiles []string
	}{
		{
			name:      "valid tar",
			entries:   []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "src/", typeflag: tar.TypeDir, mode: 0o755}, {name: "src/main.py", body: "print(1)"}},
			maxBytes:  1 << 20,
			wantFiles: []string{"Dockerfile", "src/", "src/main.py"},
		},
		{
			name:      "dot-slash prefix is normalized",
			entries:   []tarEntry{{name: "./", typeflag: tar.TypeDir}, {name: "./Dockerfile", body: dockerfile}},
			maxBytes:  1 << 20,
			wantFiles: []string{"Dockerfile"},
		},
		{
			name:     "missing Dockerfile",
			entries:  []tarEntry{{name: "main.py", body: "x"}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "Dockerfile only in subdirectory",
			entries:  []tarEntry{{name: "app/Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "Dockerfile with wrong case",
			entries:  []tarEntry{{name: "dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "dotdot segment",
			entries:  []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "a/../../etc/passwd", body: "x"}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "leading dotdot",
			entries:  []tarEntry{{name: "../evil", body: "x"}, {name: "Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "backslash dotdot",
			entries:  []tarEntry{{name: `..\evil`, body: "x"}, {name: "Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "dotdot inside excluded dir is still rejected",
			entries:  []tarEntry{{name: "node_modules/../../x", body: "x"}, {name: "Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "absolute path",
			entries:  []tarEntry{{name: "/etc/passwd", body: "x"}, {name: "Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "drive letter path",
			entries:  []tarEntry{{name: "C:/Windows/x", body: "x"}, {name: "Dockerfile", body: dockerfile}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "symlink",
			entries:  []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "link", typeflag: tar.TypeSymlink, link: "/etc/passwd"}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "hardlink",
			entries:  []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "link", typeflag: tar.TypeLink, link: "Dockerfile"}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name:     "char device",
			entries:  []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "dev", typeflag: tar.TypeChar}},
			maxBytes: 1 << 20,
			wantErr:  ErrInvalidInput,
		},
		{
			name: "excluded names are dropped",
			entries: []tarEntry{
				{name: "Dockerfile", body: dockerfile},
				{name: "app.py", body: "ok"},
				{name: ".env", body: "SECRET=1"},
				{name: ".env.local", body: "SECRET=2"},
				{name: "sub/.env", body: "SECRET=3"},
				{name: ".git/", typeflag: tar.TypeDir},
				{name: ".git/config", body: "x"},
				{name: "node_modules/", typeflag: tar.TypeDir},
				{name: "node_modules/pkg/index.js", body: "x"},
				{name: "pkg/node_modules/x.js", body: "x"},
				{name: "__pycache__/a.pyc", body: "x"},
				{name: ".venv/bin/python", body: "x"},
				{name: "venv/bin/python", body: "x"},
				{name: ".DS_Store", body: "x"},
				{name: "sub/.DS_Store", body: "x"},
				{name: ".environment", body: "kept: not .env or .env.*"},
				{name: "linked/node_modules", typeflag: tar.TypeSymlink, link: "/etc"},
			},
			maxBytes:  1 << 20,
			wantFiles: []string{".environment", "Dockerfile", "app.py"},
		},
		{
			name:     "oversize content",
			entries:  []tarEntry{{name: "Dockerfile", body: dockerfile}, {name: "big.bin", body: strings.Repeat("a", 2048)}},
			maxBytes: 1024,
			wantErr:  ErrContextTooLarge,
		},
		{
			name:      "exactly at the size cap",
			entries:   []tarEntry{{name: "Dockerfile", body: strings.Repeat("a", 1024)}},
			maxBytes:  1024,
			wantFiles: []string{"Dockerfile"},
		},
		{
			name:     "too many entries",
			entries:  manyEntries(MaxContextEntries + 1),
			maxBytes: 1 << 30,
			wantErr:  ErrInvalidInput,
		},
		{
			name:      "entry count at the limit",
			entries:   manyEntries(MaxContextEntries),
			maxBytes:  1 << 30,
			wantFiles: nil, // checked by count below
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := SanitizeContext(bytes.NewReader(makeTar(t, tt.entries...)), tt.maxBytes)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("SanitizeContext() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("SanitizeContext() unexpected error: %v", err)
			}
			got := readTar(t, out)
			if tt.wantFiles == nil {
				if len(got) != MaxContextEntries {
					t.Fatalf("got %d entries, want %d", len(got), MaxContextEntries)
				}
				return
			}
			want := append([]string(nil), tt.wantFiles...)
			sort.Strings(want)
			if gotNames := sortedKeys(got); strings.Join(gotNames, ",") != strings.Join(want, ",") {
				t.Fatalf("entries = %v, want %v", gotNames, want)
			}
		})
	}
}

// manyEntries returns n small files, the first being the Dockerfile.
func manyEntries(n int) []tarEntry {
	entries := make([]tarEntry, 0, n)
	entries = append(entries, tarEntry{name: "Dockerfile", body: "FROM scratch\n"})
	for i := 1; i < n; i++ {
		entries = append(entries, tarEntry{name: "f/" + "x" + strconv.Itoa(i)})
	}
	return entries
}

func TestSanitizeContext_PreservesContentAndNormalizesMetadata(t *testing.T) {
	src := makeTar(t,
		tarEntry{name: "Dockerfile", body: "FROM scratch\n"},
		tarEntry{name: "run.sh", body: "#!/bin/sh\n", mode: 0o4755},
	)
	out, err := SanitizeContext(bytes.NewReader(src), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(out))
	modes := map[string]int64{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Uid != 0 || hdr.Gid != 0 {
			t.Errorf("%s: owner %d:%d, want 0:0", hdr.Name, hdr.Uid, hdr.Gid)
		}
		modes[hdr.Name] = hdr.Mode
	}
	if modes["run.sh"] != 0o755 {
		t.Errorf("run.sh mode = %o, want 755 (setuid bit stripped)", modes["run.sh"])
	}
	if got := readTar(t, out)["Dockerfile"]; got != "FROM scratch\n" {
		t.Errorf("Dockerfile content = %q", got)
	}
}

func TestSanitizeContext_RejectsMalformedAndOversizeStreams(t *testing.T) {
	t.Run("not a tar", func(t *testing.T) {
		_, err := SanitizeContext(strings.NewReader(strings.Repeat("not a tar archive ", 100)), 1<<20)
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error = %v, want ErrInvalidInput", err)
		}
	})
	t.Run("truncated tar", func(t *testing.T) {
		src := makeTar(t, tarEntry{name: "Dockerfile", body: strings.Repeat("a", 4096)})
		_, err := SanitizeContext(bytes.NewReader(src[:700]), 1<<20)
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error = %v, want ErrInvalidInput", err)
		}
	})
	t.Run("excluded payload cannot exhaust the read budget unnoticed", func(t *testing.T) {
		// A huge file under node_modules is skipped, not stored, but must still
		// be bounded by the read budget.
		src := makeTar(t,
			tarEntry{name: "Dockerfile", body: "FROM scratch\n"},
			tarEntry{name: "node_modules/big", body: strings.Repeat("a", 10<<20)},
		)
		_, err := SanitizeContext(bytes.NewReader(src), 1024)
		if !errors.Is(err, ErrContextTooLarge) {
			t.Fatalf("error = %v, want ErrContextTooLarge", err)
		}
	})
	t.Run("non-positive max", func(t *testing.T) {
		if _, err := SanitizeContext(bytes.NewReader(nil), 0); err == nil {
			t.Fatal("expected error")
		}
	})
}
