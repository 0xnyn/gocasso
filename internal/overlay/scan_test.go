package overlay_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/overlay"
)

// The test binary plays the scanners: linked under their name, it does what
// GOCASSO_FAKE_SCANNER says.
func TestMain(m *testing.M) {
	if mode := os.Getenv("GOCASSO_FAKE_SCANNER"); mode != "" {
		os.Exit(fakeScanner(mode, os.Args, os.Stdout, os.Stderr)) //nolint:forbidigo // it plays a program here
	}
	m.Run() // the generated main exits with its result
}

func fakeScanner(mode string, args []string, stdout, stderr io.Writer) int {
	switch mode {
	case "hang":
		time.Sleep(time.Minute)
	case "silent":
		fmt.Fprint(stderr, "no such framework")
		return 2
	case "report":
		// Print the arguments and the plan, and fail as Checkov does.
		for _, a := range args[1:] {
			if data, err := os.ReadFile(a); err == nil { //nolint:gosec // written by the test
				info, err := os.Stat(a) //nolint:gosec // as above
				if err != nil {
					return 3
				}
				fmt.Fprintf(stdout, "<%s %s>", info.Mode(), data)
				continue
			}
			fmt.Fprint(stdout, a, " ")
		}
		return 1
	}
	return 0
}

// install puts fake scanners on the PATH, and nothing else.
func install(t *testing.T, mode string, names ...string) {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		to := filepath.Join(dir, name)
		if err := os.Link(self, to); err == nil {
			continue
		}
		data, err := os.ReadFile(self) //nolint:gosec // this program
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o755); err != nil { //nolint:gosec // it is a program
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("GOCASSO_FAKE_SCANNER", mode)
}

func TestScan(t *testing.T) {
	plan := dict(t, `{"resource_changes":[{"address":"a_b.c"}]}`)
	tests := []struct {
		choice    string
		installed []string
		want      string // the start of the output
	}{
		{"auto", []string{"trivy", "checkov"}, "checkov: -f <"},
		{"auto", []string{"trivy"}, "trivy: config --format json --quiet <"},
		{"trivy", []string{"trivy", "checkov"}, "trivy: config"},
		{"checkov", []string{"checkov"}, "checkov: -f <"},
	}
	for _, tt := range tests {
		install(t, "report", tt.installed...)
		name, out, err := overlay.Scan(t.Context(), tt.choice, plan, time.Minute)
		got := name + ": " + string(out)
		if err != nil || !strings.HasPrefix(got, tt.want) || !strings.Contains(got, `{"resource_changes":[{"address":"a_b.c"}]}`) {
			t.Errorf("%s with %v: %s, %v", tt.choice, tt.installed, got, err)
		}
		if runtime.GOOS != "windows" && !strings.Contains(got, "-rw------- ") {
			t.Errorf("others can read the plan: %s", got)
		}
		if name == "checkov" && !strings.HasSuffix(got, "--framework terraform_plan -o json --quiet --compact ") {
			t.Errorf("arguments: %s", got)
		}
	}
	if left, err := filepath.Glob(filepath.Join(os.TempDir(), "gocasso-scan-*")); err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestScanErrors(t *testing.T) {
	plan := dict(t, `{"resource_changes":[]}`)
	scan := func(ctx context.Context, choice string, limit time.Duration) string {
		_, _, err := overlay.Scan(ctx, choice, plan, limit)
		return fmt.Sprint(err)
	}
	install(t, "silent")
	if got := scan(t.Context(), "auto", time.Minute); !strings.Contains(got, "pip install checkov") || !strings.Contains(got, "--findings") {
		t.Error(got)
	}
	if got := scan(t.Context(), "trivy", time.Minute); !strings.Contains(got, "trivy is not installed") {
		t.Error(got)
	}
	if got := scan(t.Context(), "tfsec", time.Minute); !strings.Contains(got, `unknown scanner "tfsec"`) {
		t.Error(got)
	}
	if _, _, err := overlay.Scan(t.Context(), "auto", nil, time.Minute); err == nil || !strings.Contains(err.Error(), "needs a Terraform plan") {
		t.Error(err)
	}
	install(t, "silent", "trivy")
	if got := scan(t.Context(), "auto", time.Minute); !strings.Contains(got, "trivy printed no report: no such framework") {
		t.Error(got)
	}
	install(t, "hang", "checkov")
	start := time.Now()
	if got := scan(t.Context(), "auto", 200*time.Millisecond); !strings.Contains(got, "did not finish within 200ms") {
		t.Error(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, _, err := overlay.Scan(ctx, "auto", plan, time.Minute); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("stopping took %s", took)
	}
}

// A scan that was made on Windows can name files with backslashes, and be read on
// any system.
func TestFilesOfWindows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "net"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "modules", "net", "main.tf"), []byte("\r\nresource \"aws_vpc\" \"v\" {\r\n}\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	find := overlay.SourceLocator(dir)
	for file, want := range map[string]string{
		"modules/net/main.tf": "aws_vpc.v", `modules\net\main.tf`: "aws_vpc.v", `.\modules\net\main.tf`: "aws_vpc.v", `..\modules\net\main.tf`: "",
	} {
		if got, _, _ := find(file, 2); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
