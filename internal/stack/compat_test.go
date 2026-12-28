//go:build e2e && unix

package stack_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
	"github.com/0xnyn/gocasso/internal/stack"
)

// TestAgainstGuessing compares the exact links between units with those that the
// reference guesses (KW-74), which package terragrunt still makes for
// compatibility. Both are written "what depends -> what it depends on".
func TestAgainstGuessing(t *testing.T) {
	root := tfexectest.Root(t)
	reference := filepath.Join(root, "reference", "terravision-0.60", "tests", "fixtures", "terragrunt-multi")
	if _, err := os.Stat(reference); err != nil {
		t.Skip("the reference is not here")
	}
	own := t.TempDir()
	if err := os.CopyFS(own, os.DirFS(filepath.Join(root, "testdata", "stack", "terragrunt"))); err != nil {
		t.Fatal(err)
	}
	// The reference stops at a unit that fails.
	if err := os.RemoveAll(filepath.Join(own, "live", "nomocks")); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ name, dir, engine string }{
		{"terragrunt-multi", reference, "terraform"}, {"our fixture", filepath.Join(own, "live"), "tofu"},
	} {
		before, err := snapshot.Of(x.dir)
		if err != nil {
			t.Fatal(err)
		}
		guessed, exact := guess(t, x.dir, x.engine), map[string]bool{}
		o := tfexectest.Options(t, x.engine, x.dir, tfexectest.Terragrunt(t))
		s, err := stack.PlanTerragrunt(limited(t), x.dir, stack.PlanOptions{Engine: o})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range s.Resolve().Connections {
			if c.Precision == stack.ResourceToResource {
				exact[fmt.Sprintf("%s: %s -> %s: %s", c.From.Unit, c.From.Resource, c.To.Unit, c.To.Resource)] = true
			}
		}
		if x.name == "terragrunt-multi" {
			// All the way to the finished graph: the instance of one unit is in the
			// subnet of the other. Its security group has no members, and enrichment
			// does not draw it.
			r, err := stack.Compile(t.Context(), s, stack.CompileOptions{Steps: profiles()["default"]})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("finished:\n  %s", strings.Join(edges(r.State.Graph), "\n  "))
			if !r.State.Graph.Get("aws_subnet.public").Contains("aws_instance.web") {
				t.Error("the instance is not in its subnet")
			}
			if len(r.Placeholders)+len(r.Scopes) > 0 {
				t.Error(r.Placeholders, r.Scopes)
			}
		}
		if err := s.Close(); err != nil {
			t.Error(err)
		}
		if after, err := snapshot.Of(x.dir); err != nil || after != before {
			t.Errorf("the source changed (%v)", err)
		}
		both, wrong, missing := compare(guessed, exact)
		t.Logf("%s: guessed %d, exact %d, right %d\nright:\n  %s\nguessed and wrong:\n  %s\nmissing upstream:\n  %s", x.name, len(guessed), len(exact),
			len(both), strings.Join(both, "\n  "), strings.Join(wrong, "\n  "), strings.Join(missing, "\n  "))
	}
}

func compare(guessed, exact map[string]bool) (both, wrong, missing []string) {
	for e := range guessed {
		if exact[e] {
			both = append(both, e)
		} else {
			wrong = append(wrong, e)
		}
	}
	for e := range exact {
		if !guessed[e] {
			missing = append(missing, e)
		}
	}
	slices.Sort(both)
	slices.Sort(wrong)
	slices.Sort(missing)
	return both, wrong, missing
}

// guess returns the links that the compatible flow adds between units, without
// indexes.
func guess(t *testing.T, dir, engine string) map[string]bool {
	t.Helper()
	found, err := terragrunt.Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := terragrunt.Run(limited(t), found, tfexectest.Options(t, engine, dir, tfexectest.Terragrunt(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	st, err := build.New(build.Input{Plan: r.Plan, Graph: r.Graph, CodePath: r.CodePath, Terragrunt: true})
	if err == nil {
		err = build.MakeGraph(st)
	}
	if err != nil {
		t.Fatal(err)
	}
	before := st.Graph.Clone()
	r.InjectDependencies(st.Graph)
	out := map[string]bool{}
	split := func(node string) string {
		unit, rest, _ := strings.Cut(strings.TrimPrefix(graph.InstanceBase(node), "module."), ".")
		return unit + ": " + rest
	}
	for node, links := range st.Graph.All() {
		for _, l := range links.All() {
			if !before.Get(node).Contains(l) {
				out[split(node)+" -> "+split(l)] = true
			}
		}
	}
	return out
}
