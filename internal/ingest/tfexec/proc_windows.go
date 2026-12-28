//go:build windows

package tfexec

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// isolate ends the program and everything it started on cancellation, by way of
// taskkill. There is no grace period. It compiles, but was never run.
func isolate(cmd *exec.Cmd, grace time.Duration) (finish func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error {
		//nolint:gosec // the arguments are ours
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = grace
	return func() {}
}

// linksForbidden recognises ERROR_PRIVILEGE_NOT_HELD.
func linksForbidden(err error) bool { return errors.Is(err, syscall.Errno(1314)) }

// lockFile opens a file so that nobody else can. Windows closes it when the
// process ends. It compiles, but was never run.
func lockFile(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	const sharingViolation = syscall.Errno(32)
	if errors.Is(err, sharingViolation) {
		return nil, ErrBusy
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}
