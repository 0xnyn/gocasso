//go:build pyoracle

package pyhcl2

import (
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestLive compares with a python-hcl2 that runs now, on texts nobody has seen
// before. GOCASSO_HCL_RECORDED names a larger corpus that was recorded in
// advance to compare with instead; see project/internals/source.md.
func TestLive(t *testing.T) {
	file := os.Getenv("GOCASSO_HCL_RECORDED")
	if file == "" {
		file = filepath.Join(t.TempDir(), "live.jsonl.gz")
		//nolint:gosec // G204: the arguments are the test's own
		cmd := exec.CommandContext(t.Context(), "../../../../tools/fixtures/run",
			"source/corpus.py", "live", file, time.Now().Format("150405"), "3000")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("corpus.py: %v\n%s", err, out)
		}
		t.Logf("%s", out)
	}
	f, err := os.Open(filepath.Clean(file)) //nolint:gosec // G703: whoever runs the test chooses
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	compare(t, z)
}
