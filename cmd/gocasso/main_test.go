//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test start this program as gocasso.
func TestMain(m *testing.M) {
	if os.Getenv("GOCASSO_TEST_MAIN") != "" {
		main()
	}
	os.Exit(m.Run())
}

// slowEngine is a terraform whose plan does not end by itself, ignores an
// interrupt, and has a child, as a provider is one.
const slowEngine = `#!/bin/sh
case "$1" in
-version) echo "Terraform v1.17.3" ;;
plan)
  trap '' INT
  sh -c 'echo $$ >"$PIDS/provider"; exec sleep 60' &
  echo $$ >"$PIDS/engine"
  wait ;;
esac
`

// TestInterrupt stops a run in the middle of a plan: the exit code says so, and
// neither the engine nor its child nor a temporary file is left.
func TestInterrupt(t *testing.T) {
	t.Parallel()
	for name, sig := range map[string]syscall.Signal{"ctrl-c": syscall.SIGINT, "terminate": syscall.SIGTERM, "hang up": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for _, folder := range []string{"bin", "code", "tmp", "pids", "home"} {
				if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			const code = "resource \"aws_sqs_queue\" \"q\" {}\n"
			write(t, filepath.Join(dir, "code", "main.tf"), code, 0o600)
			write(t, filepath.Join(dir, "bin", "terraform"), slowEngine, 0o700)

			cmd := exec.Command(os.Args[0], "draw", "--source", filepath.Join(dir, "code")) //nolint:gosec // this test
			cmd.Dir = filepath.Join(dir, "home")
			cmd.Env = []string{
				"GOCASSO_TEST_MAIN=1", "PIDS=" + filepath.Join(dir, "pids"), "TMPDIR=" + filepath.Join(dir, "tmp"),
				"HOME=" + filepath.Join(dir, "home"), "PATH=" + filepath.Join(dir, "bin") + ":/usr/bin:/bin",
			}
			var stderr strings.Builder
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			pids := []int{pid(t, filepath.Join(dir, "pids", "engine")), pid(t, filepath.Join(dir, "pids", "provider"))}
			start := time.Now()
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			if got := cmd.ProcessState.ExitCode(); got != 130 || !strings.HasSuffix(stderr.String(), "\nInterrupted.\n") {
				t.Errorf("exit code %d, stderr:\n%s", got, &stderr)
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("took %v", took)
			}
			for _, p := range pids {
				if !gone(p) {
					t.Errorf("process %d still runs", p)
				}
			}
			// Not the folder "go-graphviz", which that library makes when it is loaded.
			if left, err := filepath.Glob(filepath.Join(dir, "tmp", "gocasso-*")); err != nil || len(left) > 0 {
				t.Errorf("left in the temporary folder: %v %v", left, err)
			}
			files, err := os.ReadDir(filepath.Join(dir, "code"))
			if err != nil || len(files) != 1 {
				t.Errorf("the folder with the code has %v %v", files, err)
			}
			if data, err := os.ReadFile(filepath.Join(dir, "code", "main.tf")); err != nil || string(data) != code { //nolint:gosec // written above
				t.Errorf("the code is %q %v", data, err)
			}
		})
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// pid waits for a process to write its number.
func pid(t *testing.T, file string) int {
	t.Helper()
	for range 600 {
		data, err := os.ReadFile(file) //nolint:gosec // written by the script above
		if n, bad := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && bad == nil {
			return n
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %s", file)
	return 0
}

// gone waits a little for a process to end. An orphan is reaped by the system, but
// in a container perhaps by nobody: then ps shows it as Z.
func gone(p int) bool {
	for range 40 {
		if syscall.Kill(p, 0) != nil {
			return true
		}
		if state, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(p)).Output(); err == nil && strings.HasPrefix(strings.TrimSpace(string(state)), "Z") { //nolint:gosec // our child
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}
