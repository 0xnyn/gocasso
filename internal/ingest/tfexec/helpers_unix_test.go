//go:build unix

package tfexec

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// alive reports whether a process still runs after a moment. One that has ended
// keeps its number until its parent asks for the result, and in a container the
// first process, which inherits orphans, may never do that: ps shows it as Z.
func alive(t *testing.T, pid string) bool {
	t.Helper()
	n, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if syscall.Kill(n, 0) != nil {
			return false
		}
		if state, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output(); err == nil && strings.HasPrefix(strings.TrimSpace(string(state)), "Z") { //nolint:gosec // our child
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}
