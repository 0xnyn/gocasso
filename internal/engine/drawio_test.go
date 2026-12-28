package engine_test

import (
	"path/filepath"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
)

// A diagram is shared, so the path of a file outside the folder is not in it.
func TestRecordedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, want := range map[string]string{
		"":                                    "",
		"notes.yml":                           "notes.yml",
		"./docs/../a/notes.yml":               "a/notes.yml",
		filepath.Join(dir, "a", "b.yml"):      "a/b.yml",
		"../notes.yml":                        ".../notes.yml",
		filepath.Join(filepath.Dir(dir), "x"): ".../x",
	} {
		if got := engine.RecordedFile(name, dir); got != want {
			t.Errorf("RecordedFile(%q) = %q, want %q", name, got, want)
		}
	}
}

// A source is the same wherever it is and however it is written.
func TestSourceID(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "infra")
	want := engine.SourceID(".", dir)
	for _, source := range []string{"./", dir, "../infra", "../other/../infra/"} {
		if got := engine.SourceID(source, dir); got != want {
			t.Errorf("%s: %s, want %s", source, got, want)
		}
	}
	if engine.SourceID("infra", filepath.Dir(dir)) != want {
		t.Error("another working directory gives another source")
	}
	if engine.SourceID("../network", dir) == want {
		t.Error("two folders are one source")
	}
	const repo = "github.com/org/repo//infra?ref=v1"
	if a, b := engine.SourceID("https://user:token@"+repo, dir), engine.SourceID("https://"+repo, dir); a != b || a == want {
		t.Errorf("URLs: %s, %s", a, b)
	}
}
