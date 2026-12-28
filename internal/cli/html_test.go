package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type fakeOpener struct {
	files []string
	err   error
}

func (f *fakeOpener) Open(_ context.Context, file string) error {
	f.files = append(f.files, file)
	return f.err
}

func runPage(t *testing.T, open opener, args ...string) error {
	t.Helper()
	cmd := newHTMLCommand("html", open)
	cmd.SetArgs(append([]string{"--source", "../../testdata/render/html/graph.tvg.json"}, args...))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	return cmd.ExecuteContext(t.Context())
}

func TestHTMLShow(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "a & b")
	var f fakeOpener
	if err := runPage(t, &f, "--outfile", out); err != nil || len(f.files) != 0 {
		t.Errorf("without --show: %v, %q", err, f.files)
	}
	if err := runPage(t, &f, "--outfile", out, "--show"); err != nil || !slices.Equal(f.files, []string{out + ".html"}) {
		t.Errorf("with --show: %v, %q", err, f.files)
	}
	f.err = errors.New("no browser")
	if err := runPage(t, &f, "--outfile", out, "--show"); err == nil || !strings.Contains(err.Error(), "was written, but could not be opened: no browser") {
		t.Error(err)
	}
}

// A page with secrets replaces one that all can read.
func TestHTMLShowSensitiveMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "p.html")
	for _, tt := range []struct {
		flag string
		want os.FileMode
	}{{"--show=false", 0o044}, {"--show-sensitive", 0}} {
		if err := runPage(t, &fakeOpener{}, "--outfile", file, tt.flag); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode() & 0o044; runtime.GOOS != "windows" && got != tt.want {
			t.Errorf("%s: mode %s", tt.flag, info.Mode())
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestOpenCommand(t *testing.T) {
	t.Parallel()
	for system, want := range map[string]string{
		"darwin": "open|/x y", "linux": "xdg-open|/x y", "windows": "rundll32|url.dll,FileProtocolHandler|/x y", "wsl": "wslview|/x y",
	} {
		env := func(string) string { return "" }
		if system == "wsl" {
			system, env = "linux", func(string) string { return "Ubuntu" }
		}
		if got := strings.Join(openCommand(system, env, "/x y"), "|"); got != want {
			t.Errorf("%s: %s", system, got)
		}
	}
}
