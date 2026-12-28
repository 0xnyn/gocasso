//go:build unix

package tfexec

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// isolate puts the program into a process group of its own. On cancellation the
// program is interrupted, so that it can stop its providers itself, and after
// the grace period the whole group is killed. The function it returns ends what
// is left then; call it when the program has ended.
func isolate(cmd *exec.Cmd, grace time.Duration) (finish func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cancelled := false
	killGroup := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var timer *time.Timer
	cmd.Cancel = func() error {
		cancelled = true
		timer = time.AfterFunc(grace, killGroup)
		return cmd.Process.Signal(syscall.SIGINT)
	}
	// Stop waiting for output that an orphan keeps open.
	cmd.WaitDelay = grace + time.Second
	return func() {
		if cancelled && cmd.Process != nil {
			timer.Stop()
			killGroup()
		}
	}
}

// linksForbidden is about Windows alone.
func linksForbidden(error) bool { return false }

// lockFile takes an exclusive lock on a file, made if needed, without waiting.
// The system drops it when the process ends, however it ends.
func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // a path of ours
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return f, nil
}
