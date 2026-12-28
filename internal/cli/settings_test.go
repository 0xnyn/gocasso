package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// A diagram that somebody else made does not lead to files elsewhere.
func TestFindRememberedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	beside := filepath.Join(dir, "docs", "notes.yml")
	if err := os.MkdirAll(filepath.Dir(beside), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{beside, filepath.Join(dir, "secret.yml")} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u := updateFlags{update: filepath.Join(dir, "docs", "a.drawio")}
	for name, want := range map[string]string{
		"settings_test.go": "settings_test.go", "notes.yml": beside,
		"missing.yml": "", "testdata": "", "../secret.yml": "", ".../notes.yml": "", filepath.Join(dir, "secret.yml"): "", "": "",
	} {
		if got, ok := u.find(name); got != want || ok != (want != "") {
			t.Errorf("find(%q) = %q, %v, want %q", name, got, ok, want)
		}
	}
}
