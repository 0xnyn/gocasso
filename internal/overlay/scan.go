package overlay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Scanners are the programs that [Scan] can run, in order of preference.
// Checkov comes first because it names each resource by its full address.
func Scanners() []string { return []string{"checkov", "trivy"} }

// ScanTimeout is the usual time limit for [Scan].
const ScanTimeout = 10 * time.Minute

// Scan runs a security scanner, if it is installed, on a plan, and returns its
// name and its output for [ReadFindings]. The choice is one of [Scanners], or
// "auto" for the first that is on the PATH. The plan is written to a folder
// that only this user can read, and removed afterwards.
func Scan(ctx context.Context, choice string, plan *graph.Dict, timeout time.Duration) (scanner string, output []byte, err error) {
	if plan.Len() == 0 {
		return "", nil, errors.New("a security scan needs a Terraform plan, which a graph file does not have")
	}
	scanner, program, err := findScanner(choice)
	if err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp("", "gocasso-scan-") // mode 0700
	if err != nil {
		return "", nil, fmt.Errorf("security scan: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	file := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(file, graph.EncodeJSON(plan, graph.JSONFormat{Compact: true}), 0o600); err != nil {
		return "", nil, fmt.Errorf("security scan: %w", err)
	}
	args := []string{"-f", file, "--framework", "terraform_plan", "-o", "json", "--quiet", "--compact"}
	if scanner == "trivy" {
		args = []string{"config", "--format", "json", "--quiet", file}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // one of two fixed names, found on the PATH; no shell
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", nil, fmt.Errorf("%s did not finish within %s", scanner, timeout)
	case ctx.Err() != nil:
		return "", nil, ctx.Err()
	case err != nil && !errors.As(err, &exit):
		return "", nil, fmt.Errorf("run %s: %w", scanner, err)
	case len(bytes.TrimSpace(stdout.Bytes())) == 0:
		// Checkov ends with 1 if a check fails, which is what it was run for;
		// only a missing report is a failure.
		return "", nil, fmt.Errorf("%s printed no report: %s", scanner, tail(stderr.String(), 500))
	}
	return scanner, stdout.Bytes(), nil
}

// CheckScanner returns an error for a choice that [Scan] does not know.
func CheckScanner(choice string) error {
	if choice == "auto" || slices.Contains(Scanners(), choice) {
		return nil
	}
	return fmt.Errorf("unknown scanner %q; there are auto, %s", choice, strings.Join(Scanners(), ", "))
}

func findScanner(choice string) (name, path string, err error) {
	if err := CheckScanner(choice); err != nil {
		return "", "", err
	}
	wanted := []string{choice}
	if choice == "auto" {
		wanted = Scanners()
	}
	for _, name := range wanted {
		if path, err := exec.LookPath(name); err == nil {
			return name, path, nil
		}
	}
	if choice == "auto" {
		return "", "", errors.New("no security scanner is installed: install Checkov (pip install checkov) or Trivy (https://trivy.dev), or pass a SARIF file with --findings")
	}
	return "", "", fmt.Errorf("%s is not installed, or not on the PATH", choice)
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "..." + strings.ToValidUTF8(s[len(s)-n:], "")
	}
	return s
}
