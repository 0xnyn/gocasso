//go:build e2e && unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

// These tests run the real program with real engines, which find no credentials
// and reach no cloud; see package tfexectest.

// setup is a copy of a folder with code, and how to run gocasso on it.
type setup struct {
	t              *testing.T
	code, out, tmp string
	env            []string
}

func newSetup(t *testing.T, code string) *setup {
	t.Helper()
	root := tfexectest.Root(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &setup{t: t, code: filepath.Join(dir, "code"), out: filepath.Join(dir, "out")}
	if err := os.CopyFS(s.code, os.DirFS(filepath.Join(root, code))); err != nil {
		t.Fatal(err)
	}
	// Providers make sockets there, whose paths may have only 104 characters.
	if s.tmp, err = os.MkdirTemp("/tmp", "e2e-"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(s.tmp) })
	if err := os.Mkdir(s.out, 0o700); err != nil {
		t.Fatal(err)
	}
	var path []string
	for _, engine := range []string{"terraform", "tofu"} {
		path = append(path, filepath.Dir(tfexectest.Engine(t, engine).Path))
	}
	terragrunt, _, _ := strings.Cut(strings.TrimPrefix(tfexectest.Terragrunt(t), "PATH="), ":")
	s.env = tfexectest.Env(t, "PATH="+strings.Join(append(path, terragrunt, "/usr/bin", "/bin"), ":"), "TMPDIR="+s.tmp, "GOCASSO_TEST_MAIN=1")
	return s
}

func (s *setup) command(args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	cmd := exec.Command(os.Args[0], args...) //nolint:gosec // a test
	cmd.Dir, cmd.Env = s.out, s.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	return cmd, &stdout, &stderr
}

func (s *setup) shot() string {
	s.t.Helper()
	shot, err := snapshot.Of(s.code)
	if err != nil {
		s.t.Fatal(err)
	}
	return shot
}

// TestRealEngines plans code for AWS without credentials. The graph is that of
// the reference for the same code.
func TestRealEngines(t *testing.T) {
	s := newSetup(t, "reference/terravision-0.60/tests/fixtures/aws_terraform/waf_alb")
	before := s.shot()
	want, err := os.ReadFile("testdata/waf_alb.tvg.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []string{"terraform", "tofu"} {
		cmd, stdout, stderr := s.command("graph", "--source", s.code, "--engine", engine, "--mockcreds", "--compat", "terravision")
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s: %v\n%s", engine, err, stderr)
		}
		if stdout.String() != string(want) {
			t.Errorf("%s: another graph:\n%s", engine, stdout)
		}
	}
	if s.shot() != before {
		t.Error("the source changed")
	}
}

func TestRealTerragrunt(t *testing.T) {
	s := newSetup(t, "reference/terravision-0.60/tests/fixtures/terragrunt-single")
	before := s.shot()
	cmd, stdout, stderr := s.command("graph", "--source", s.code, "--mockcreds")
	if err := cmd.Run(); err != nil || !strings.Contains(stdout.String(), `"aws_s3_bucket.example": []`) {
		t.Errorf("%v\n%s%s", err, stdout, stderr)
	}
	if s.shot() != before {
		t.Error("the source changed")
	}
}

// slowSource keeps a provider busy, which has a child.
const slowSource = `
data "external" "slow" {
  program = ["sh", "-c", "sleep 40; echo '{}'"]
}
`

// TestInterruptRealEngine stops a plan while a provider works.
func TestInterruptRealEngine(t *testing.T) {
	s := newSetup(t, "testdata/terraform/backend")
	if err := os.WriteFile(filepath.Join(s.code, "slow.tf"), []byte(slowSource), 0o600); err != nil {
		t.Fatal(err)
	}
	before := s.shot()
	cmd, stdout, stderr := s.command("graph", "--source", s.code)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	running := func(pattern string) bool {
		return exec.Command("pgrep", "-f", pattern).Run() == nil //nolint:gosec // a test
	}
	for i := 0; !running("sleep 40; echo"); i++ {
		if i > 600 {
			_ = cmd.Process.Kill()
			t.Fatalf("the provider did not start:\n%s", stderr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || stdout.Len() > 0 {
		t.Errorf("exit code %d, stdout %q, stderr:\n%s", code, stdout, stderr)
	}
	t.Logf("stopped in %v", time.Since(start))
	time.Sleep(300 * time.Millisecond) // orphans are reaped by the system
	for _, pattern := range []string{"sleep 40; echo", "terraform-provider-external", s.tmp} {
		if running(pattern) {
			t.Errorf("%s still runs", pattern)
		}
	}
	if left, err := filepath.Glob(filepath.Join(s.tmp, "gocasso-*")); err != nil || len(left) > 0 {
		t.Errorf("left behind: %v %v", left, err)
	}
	if s.shot() != before {
		t.Error("the source changed")
	}
}
