package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
)

func TestDropAnnotations(t *testing.T) {
	t.Parallel()
	ours := string(engine.SignAnnotations([]byte("title: Old\n")))
	const file = "web" + engine.AnnotationsEnding
	tests := map[string]struct {
		files         map[string]string
		graph         bool
		used          string // in the folder
		recorded      bool
		removed, warn bool
	}{
		"nothing there":             {graph: true},
		"ours":                      {files: map[string]string{file: ours}, graph: true, removed: true},
		"ours, on record":           {files: map[string]string{file: "title: Old\n"}, graph: true, recorded: true, removed: true},
		"by hand":                   {files: map[string]string{file: "title: Mine\n"}, graph: true, warn: true},
		"edited":                    {files: map[string]string{file: ours + "flows: {}\n"}, graph: true, warn: true},
		"signature edited":          {files: map[string]string{file: strings.Replace(ours, "sha256: ", "sha256: 0", 1)}, graph: true, warn: true},
		"empty":                     {files: map[string]string{file: ""}, graph: true, warn: true},
		"used":                      {files: map[string]string{file: ours}, graph: true, used: file},
		"another used":              {files: map[string]string{file: ours, "a.yml": ""}, graph: true, used: "a.yml", removed: true},
		"with the graph it is for":  {files: map[string]string{file: ours, "web" + engine.GraphEnding: "{}"}},
		"next to a picture":         {files: map[string]string{file: ours}, removed: true},
		"of a diagram named alike":  {files: map[string]string{"web-2" + engine.AnnotationsEnding: ours}, graph: true},
		"by hand, next to a graph":  {files: map[string]string{file: "x: 1\n", "web" + engine.GraphEnding: "{}"}},
		"by hand, next to pictures": {files: map[string]string{file: "x: 1\n"}, warn: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for f, text := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r := engine.Redrawn{Dir: openRoot(t, dir), Name: "web", Graph: tt.graph, Recorded: func([]byte) bool { return tt.recorded }}
			if tt.used != "" {
				r.Used = filepath.Join(dir, tt.used)
			}
			removed, warning := engine.DropAnnotations(r)
			if removed != tt.removed || (warning != "") != tt.warn {
				t.Errorf("removed %v, warning %q", removed, warning)
			}
			for f, text := range tt.files {
				data, err := os.ReadFile(filepath.Join(dir, f)) //nolint:gosec // a test
				if gone := f == file && tt.removed; gone != os.IsNotExist(err) || !gone && string(data) != text {
					t.Errorf("%s: %q, %v", f, data, err)
				}
			}
		})
	}
}

// Neither a link nor a name leads out of the folder.
func TestDropAnnotationsStaysInTheFolder(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	dir := filepath.Join(parent, "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "web"+engine.AnnotationsEnding)
	if err := os.WriteFile(outside, engine.SignAnnotations([]byte("title: Old\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "web"+engine.AnnotationsEnding)); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"web", "../web"} {
		removed, warning := engine.DropAnnotations(engine.Redrawn{Dir: openRoot(t, dir), Name: name, Graph: true})
		if removed || warning == "" {
			t.Errorf("%s: removed %v, warning %q", name, removed, warning)
		}
	}
	for _, f := range []string{outside, filepath.Join(dir, "web"+engine.AnnotationsEnding)} {
		if _, err := os.Lstat(f); err != nil {
			t.Error(err)
		}
	}
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}
