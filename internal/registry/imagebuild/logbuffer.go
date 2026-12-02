package imagebuild

import (
	"sync"
	"unicode/utf8"
)

// maxLogBytes caps the retained build log of a single job.
const maxLogBytes = 1 << 20

const logTruncatedNote = "\n[log truncated]\n"

// logBuffer is an append-only, size-capped, concurrency-safe log. Writers
// never fail: once the cap is reached further output is dropped and a single
// truncation note is appended.
type logBuffer struct {
	mu        sync.Mutex
	buf       []byte
	truncated bool
}

// Write appends p, truncating at the cap. It always reports len(p) written so
// a full buffer never aborts the build.
func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.truncated {
		return len(p), nil
	}
	room := maxLogBytes - len(l.buf)
	if len(p) <= room {
		l.buf = append(l.buf, p...)
		return len(p), nil
	}
	cut := room
	// Avoid ending the retained text in the middle of a UTF-8 sequence.
	for cut > 0 && !utf8.RuneStart(p[cut]) {
		cut--
	}
	l.buf = append(l.buf, p[:cut]...)
	l.buf = append(l.buf, logTruncatedNote...)
	l.truncated = true
	return len(p), nil
}

// ReadFrom returns the log from byte offset and the offset to use next. An
// offset past the end yields an empty string. While a job is still running
// (complete == false) a trailing partial UTF-8 sequence is held back until its
// remaining bytes arrive.
func (l *logBuffer) ReadFrom(offset int64, complete bool) (string, int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	size := int64(len(l.buf))
	if offset < 0 {
		offset = 0
	}
	if offset >= size {
		return "", size
	}
	chunk := l.buf[offset:]
	if !complete {
		chunk = chunk[:len(chunk)-incompleteRuneTail(chunk)]
	}
	return string(chunk), offset + int64(len(chunk))
}

// incompleteRuneTail returns how many trailing bytes of b form the start of a
// not-yet-complete multi-byte rune.
func incompleteRuneTail(b []byte) int {
	for i := 1; i <= utf8.UTFMax-1 && i <= len(b); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return i
			}
			return 0
		}
	}
	return 0
}
