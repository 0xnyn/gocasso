//go:build pyoracle

package validate

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// TestLiveMatchesPython runs the reference's rules now, instead of trusting the
// recorded fixture. It needs uv and the checkout in reference/.
func TestLiveMatchesPython(t *testing.T) {
	dir := t.TempDir()
	//nolint:gosec // G204: the only variable argument is the test's own temporary directory
	cmd := exec.CommandContext(t.Context(), filepath.Join(repoRoot, "tools/parity/pyref"), "validator", "-o", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pyref: %v\n%s", err, out)
	}
	checkAll(t, dir)
	if graph.PyRepr(recorded(t, dir)) != graph.PyRepr(recorded(t, repoRoot)) {
		t.Error("the fixture is stale: run tools/parity/pyref validator")
	}
}
