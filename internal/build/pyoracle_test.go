//go:build pyoracle

package build_test

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
)

// reference runs a command of tools/fixtures/ingest/reference.py.
func reference(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("../../tools/fixtures/run", append([]string{"ingest/reference.py"}, args...)...) //nolint:gosec // a test
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reference: %v\n%s", err, out)
	}
}

func readLines(t *testing.T, path string) map[string]*graph.Dict {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]*graph.Dict{}
	s := bufio.NewScanner(f)
	s.Buffer(nil, 64<<20)
	for s.Scan() {
		v, err := graph.DecodeJSON(s.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		d := v.(*graph.Dict)
		name, _ := d.GetStr("name")
		out[name] = d
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGoldenAgainstPython runs the reference's tf_makegraph on every golden case
// and compares all keys, "hidden" and the snapshots included.
func TestGoldenAgainstPython(t *testing.T) {
	out := filepath.Join(t.TempDir(), "base.jsonl")
	reference(t, "base", out, "--golden")
	want := readLines(t, out)
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	same := 0
	for _, c := range cases {
		st, err := build.New(build.Input{Plan: decode(t, c, "plan.json"), Graph: decode(t, c, "tfgraph.json")})
		if err == nil {
			err = build.MakeGraph(st)
		}
		if err != nil {
			t.Fatal(err)
		}
		got := base(st)
		got["original_graphdict"], got["original_metadata"] = st.OriginalGraph.ToValue(), st.OriginalMeta
		equal := want[c.Name] != nil
		for key, v := range got {
			if text(v) != text(want[c.Name].Get(key)) {
				t.Errorf("%s: %s differs: %s", c.Name, key, firstDifference(v, want[c.Name].Get(key)))
				equal = false
			}
		}
		if equal {
			same++
		}
	}
	t.Logf("identical to tf_makegraph of the reference in every key: %d of %d", same, len(cases))
}
