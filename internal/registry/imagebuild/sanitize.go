package imagebuild

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// MaxContextEntries caps the number of tar entries accepted in a build context.
	MaxContextEntries = 5000
	// dockerfileName is the file that must exist at the top level of the context.
	dockerfileName = "Dockerfile"
	// readOverheadBytes allows for tar headers and padding on top of the payload
	// budget when bounding how much of the source stream is consumed.
	readOverheadBytes = 4 << 20
)

// excludedNames are dropped (silently) wherever they appear in a path: secrets,
// VCS metadata and dependency/cache directories that must not reach an image.
var excludedNames = map[string]struct{}{
	".env":         {},
	".git":         {},
	"node_modules": {},
	"__pycache__":  {},
	".venv":        {},
	"venv":         {},
	".DS_Store":    {},
}

func isExcludedSegment(seg string) bool {
	if _, ok := excludedNames[seg]; ok {
		return true
	}
	return strings.HasPrefix(seg, ".env.")
}

// SanitizeContext streams a tar from src and rewrites it into a clean tar that
// is safe to hand to the Docker daemon. It:
//   - rejects absolute paths, ".." segments, symlinks, hardlinks and devices;
//   - silently drops excluded names (see excludedNames) at any depth;
//   - enforces maxBytes of total file content and MaxContextEntries entries;
//   - requires a top-level regular file named exactly "Dockerfile".
//
// Ownership is reset to root and modes are limited to permission bits. Errors
// caused by the input wrap ErrInvalidInput; oversize input yields
// ErrContextTooLarge.
func SanitizeContext(src io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("sanitizing build context: max size must be positive")
	}
	lr := &budgetReader{r: src, remaining: maxBytes + MaxContextEntries*1024 + readOverheadBytes}
	tr := tar.NewReader(lr)

	var out bytes.Buffer
	tw := tar.NewWriter(&out)
	var (
		entries, total int64
		hasDockerfile  bool
	)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if lr.exceeded {
				return nil, ErrContextTooLarge
			}
			if errors.Is(err, tar.ErrInsecurePath) {
				return nil, fmt.Errorf("%w: unsafe path in tar", ErrInvalidInput)
			}
			return nil, fmt.Errorf("%w: reading tar: %v", ErrInvalidInput, err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		entries++
		if entries > MaxContextEntries {
			return nil, fmt.Errorf("%w: build context has more than %d entries", ErrInvalidInput, MaxContextEntries)
		}

		segs, err := cleanSegments(hdr.Name)
		if err != nil {
			return nil, err
		}
		if len(segs) == 0 || anyExcluded(segs) {
			continue
		}
		name := strings.Join(segs, "/")

		isDir := false
		switch hdr.Typeflag {
		case tar.TypeReg:
		case tar.TypeDir:
			isDir = true
		default:
			return nil, fmt.Errorf("%w: %q is not a regular file or directory (links and devices are not allowed)", ErrInvalidInput, hdr.Name)
		}

		if hdr.Size < 0 {
			return nil, fmt.Errorf("%w: negative size for %q", ErrInvalidInput, hdr.Name)
		}
		total += hdr.Size
		if total > maxBytes {
			return nil, ErrContextTooLarge
		}

		clean := &tar.Header{
			Typeflag: hdr.Typeflag,
			Name:     name,
			Mode:     hdr.Mode & 0o777,
			ModTime:  hdr.ModTime,
		}
		if isDir {
			clean.Name += "/"
			if clean.Mode == 0 {
				clean.Mode = 0o755
			}
		} else {
			clean.Size = hdr.Size
			if clean.Mode == 0 {
				clean.Mode = 0o644
			}
			if name == dockerfileName {
				hasDockerfile = true
			}
		}
		if err := tw.WriteHeader(clean); err != nil {
			return nil, fmt.Errorf("writing sanitized tar header for %q: %w", name, err)
		}
		if isDir {
			continue
		}
		if _, err := io.Copy(tw, tr); err != nil {
			if lr.exceeded {
				return nil, ErrContextTooLarge
			}
			return nil, fmt.Errorf("%w: reading %q: %v", ErrInvalidInput, hdr.Name, err)
		}
	}

	if !hasDockerfile {
		return nil, fmt.Errorf("%w: build context must contain a top-level file named %q", ErrInvalidInput, dockerfileName)
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("finalizing sanitized tar: %w", err)
	}
	return out.Bytes(), nil
}

// cleanSegments normalizes a tar entry name into path segments, dropping empty
// and "." segments. Absolute paths, drive-letter paths, NULs and ".." segments
// are rejected. Backslashes are treated as separators so "..\x" cannot slip by.
func cleanSegments(name string) ([]string, error) {
	if strings.ContainsRune(name, 0) {
		return nil, fmt.Errorf("%w: invalid path %q", ErrInvalidInput, name)
	}
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || (len(name) >= 2 && name[1] == ':') {
		return nil, fmt.Errorf("%w: absolute path %q is not allowed", ErrInvalidInput, name)
	}
	var segs []string
	for _, s := range strings.Split(name, "/") {
		switch s {
		case "", ".":
		case "..":
			return nil, fmt.Errorf("%w: path %q escapes the build context", ErrInvalidInput, name)
		default:
			segs = append(segs, s)
		}
	}
	return segs, nil
}

func anyExcluded(segs []string) bool {
	for _, s := range segs {
		if isExcludedSegment(s) {
			return true
		}
	}
	return false
}

// budgetReader bounds how much of the source is consumed so skipped entries
// cannot make us read an unbounded stream.
type budgetReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

func (b *budgetReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		// Only an overrun if more data exists.
		var one [1]byte
		if n, _ := b.r.Read(one[:]); n > 0 {
			b.exceeded = true
			return 0, ErrContextTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}
