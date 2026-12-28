package tfexec

import (
	"io"
	"sync"
)

// lockedWriter lets the two output streams of a process share a writer.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A writer that fails must not stop the engine.
	_, _ = l.w.Write(p)
	return len(p), nil
}
