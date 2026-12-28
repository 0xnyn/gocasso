//go:build pyoracle

package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestLive compares with the reference as it runs now, on its own test projects.
//
// For real modules, which take the reference minutes, record first and compare
// afterwards; see project/internals/source.md. GOCASSO_TF_RECORDED is the file then,
// and GOCASSO_TF_STORE the folder it was recorded with.
func TestLive(t *testing.T) {
	const root = "../../../../"
	store, file := os.Getenv("GOCASSO_TF_STORE"), os.Getenv("GOCASSO_TF_RECORDED")
	if file == "" {
		store, file = "", filepath.Join(t.TempDir(), "live.jsonl.gz")
		//nolint:gosec // G204: the arguments are the test's own
		cmd := exec.CommandContext(t.Context(), root+"tools/fixtures/run", "source/projects.py", "live", file, "",
			"reference/terravision-0.60/tests/fixtures", "testdata/hcl/configs")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("projects.py: %v\n%s", err, out)
		}
	}
	module, _ := recorded(t)
	projects, failed, files := 0, 0, 0
	eachProject(t, file, func(p project) {
		projects++
		t.Run(p.Name, func(t *testing.T) {
			r := read(t, p, store, module)
			if r.Result != nil {
				files += len(r.Files)
			}
			check(t, p, r)
		})
		if p.Error != "" {
			failed++
			t.Logf("the reference fails: %s: %s", p.Name, p.Error)
		}
	})
	t.Logf("%d folders, %d files with those of modules; the reference fails on %d", projects, files, failed)
}
