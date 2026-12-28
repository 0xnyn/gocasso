package pipeline_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The reference's helpers on names each have their own idea of what separates
// (KW-112, KW-175, KW-176): a dot, a bracket or a "~" in a for_each key can end
// a name early. By default none of that shows: with other keys a golden case
// gives the same diagram, with those keys in it.
func TestKeysDoNotMatter(t *testing.T) {
	t.Parallel()
	golden := cases(t)
	for name, keys := range map[string][]string{
		"aws/module-count-in-foreach": {"alpha", "beta", "gamma"},
		"aws/nested-modules":          {"data-1", "data-2", "pub-1", "pub-2", "pvt-1", "pvt-2", "vpce-1", "vpce-2", "ec2messages", "ssmmessages"},
		"aws/agentcore":               {"euw1-az1", "euw1-az2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data, err := golden[name].File("input.tfdata.json")
			if err != nil {
				t.Fatal(err)
			}
			arrows := func(text string) []string {
				v, err := graph.DecodeDump([]byte(text))
				if err != nil {
					t.Fatal(err)
				}
				st, err := paritytest.Load(v.(*graph.Dict))
				if err != nil {
					t.Fatal(err)
				}
				r, err := paritytest.RunCorrected(t.Context(), st, enrich.DefaultCorrections())
				if err != nil {
					t.Fatal(err)
				}
				var lines []string
				for node, links := range r.State.Graph.All() {
					lines = append(lines, node)
					for _, to := range links.All() {
						lines = append(lines, node+" -> "+to)
					}
				}
				slices.Sort(lines)
				return lines
			}
			plain := arrows(string(data))
			for _, odd := range []string{".x", "~9", "[0]", " y", "module.a", "aws_subnet.q", "%"} {
				rename := func(s string) string {
					for _, k := range keys {
						if name != "aws/agentcore" { // whose keys are the names of zones too
							s = strings.ReplaceAll(s, k, k+odd)
							continue
						}
						for _, form := range []string{`[\"%\"]`, `["%"]`, `"index": "%"`} {
							s = strings.ReplaceAll(s, strings.Replace(form, "%", k, 1), strings.Replace(form, "%", k+odd, 1))
						}
					}
					return s
				}
				want := make([]string, len(plain))
				for i, line := range plain {
					want[i] = rename(line)
				}
				slices.Sort(want)
				if slices.Equal(want, plain) {
					t.Fatalf("%q: no key was changed", odd)
				}
				got := arrows(rename(string(data)))
				for _, line := range want {
					if !slices.Contains(got, line) {
						t.Errorf("%q: missing: %s", odd, line)
					}
				}
				for _, line := range got {
					if !slices.Contains(want, line) {
						t.Errorf("%q: too much: %s", odd, line)
					}
				}
			}
		})
	}
}
