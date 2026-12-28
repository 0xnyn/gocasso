package units

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMeasure counts how many inputs can be traced in our fixture, and in the
// folders of GOCASSO_TERRAGRUNT_REPOS, a list like PATH.
func TestMeasure(t *testing.T) {
	const own = "../../../../testdata/stack/terragrunt/live"
	for _, dir := range append([]string{own}, filepath.SplitList(os.Getenv("GOCASSO_TERRAGRUNT_REPOS"))...) {
		found, err := Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		dependencies, unknown, bad := 0, 0, 0
		for _, u := range found {
			if u.Err != nil {
				bad++
				t.Logf("  %v", u.Err)
				continue
			}
			for _, d := range u.Config.Dependencies {
				dependencies++
				if d.Dir == "" {
					unknown++
				}
			}
			for _, in := range u.Config.Inputs() {
				if len(in.Fed.Open)+len(in.Fed.Unnamed) > 0 {
					t.Logf("  %s: %s: %v %v", filepath.Base(u.Dir), in.Name, in.Fed.Unnamed, in.Fed.Open)
				}
			}
		}
		m := Measure(found)
		t.Logf("%s: %d units (%d unreadable), %d dependencies (%d with an unknown path), %+v", filepath.Base(dir), len(found), bad, dependencies, unknown, m)
		if dir == own && (m.Partial+m.Open > 0 || m.Traced < 10 || bad+unknown > 0) {
			t.Error("the fixture can be traced as a whole")
		}
	}
}
