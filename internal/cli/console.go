package cli

import (
	"fmt"
	"io"
	"strings"
	"sync"
)

// console writes messages for people, to stderr. A message that cannot be
// written is no reason to stop, so errors are dropped.
type console struct {
	mu        sync.Mutex
	w         io.Writer
	showDebug bool
}

func (c *console) line(prefix, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _ = fmt.Fprintf(c.w, "%s%s\n", prefix, strings.TrimRight(message, "\n"))
}

// say tells what happens.
func (c *console) say(message string) { c.line("", message) }

// progress tells what the engine does. Details, such as each file that is read,
// are indented; only --debug shows them, and warnings.
func (c *console) progress(message string) {
	detail := strings.HasPrefix(message, "  ")
	if text, ok := strings.CutPrefix(strings.TrimSpace(message), "WARNING: "); ok {
		c.warn(text)
	} else if !detail || c.showDebug {
		c.say(message)
	}
}

// warn tells what may be wrong with the result.
func (c *console) warn(message string) { c.line("Warning: ", message) }

// note tells what is good to know about the result.
func (c *console) note(message string) { c.line("Note: ", message) }

// debugf tells what only --debug shows.
func (c *console) debugf(format string, args ...any) {
	if c.showDebug {
		c.line("Debug: ", fmt.Sprintf(format, args...))
	}
}

// Write passes on the output of other programs as it is.
func (c *console) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.w.Write(p)
}
