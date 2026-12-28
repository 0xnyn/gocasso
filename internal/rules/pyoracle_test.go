//go:build pyoracle

package rules_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestReferenceDumpIsCurrent dumps the reference checkout again and compares
// the result with the committed files. It needs uv and
// reference/terravision-0.60; see tools/oracle/README.md. Run
//
//	go test -tags pyoracle -run Current ./internal/rules/
func TestReferenceDumpIsCurrent(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	//nolint:gosec // G204: the only variable argument is the test's own temporary directory
	cmd := exec.CommandContext(t.Context(), "uv", "run", "--quiet", "--frozen",
		"--project", "tools/oracle", "--extra", "ref-060",
		"python", "tools/oracle/dumpconfig.py", "--out", out)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"UV_PROJECT_ENVIRONMENT="+filepath.Join(root, ".tools", "oracle-060"),
		"PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	for _, name := range []string{"aws.json", "azure.json", "gcp.json", "common.json", "manifest.json"} {
		got, err := fs.ReadFile(os.DirFS(out), name)
		if err != nil {
			t.Fatal(err)
		}
		reportDifference(t, name, got, read(t, name))
	}
}
