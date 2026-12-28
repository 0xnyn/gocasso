package pipeline_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
)

const repository = "../../../../"

// correctionCase is testdata/corrections/<id>/case.json. Its facts are written
// by hand: what the graph has to say, whatever the files say.
type correctionCase struct {
	Title string `json:"title"`
	// Links and Nodes are in the corrected graph, NoLinks and NoNodes are not.
	Links   [][2]string `json:"links"`
	NoLinks [][2]string `json:"no_links"`
	Nodes   []string    `json:"nodes"`
	NoNodes []string    `json:"no_nodes"`
	// UpstreamLinks are in the reference's graph.
	UpstreamLinks [][2]string `json:"upstream_links"`
	// NoAttributes are attributes, by node, that the reference sets and the
	// corrected state does not have. The graph is then the same.
	NoAttributes map[string]string `json:"no_attributes"`
	// Without are corrections of this case's result by another way, which would
	// hide what this one does.
	Without []string `json:"without"`
	// Simplified is set for a correction of the simplified view: all graphs are
	// those of --simplified.
	Simplified bool `json:"simplified"`
}

func (c correctionCase) check(t *testing.T, g *graph.Graph) {
	t.Helper()
	for _, l := range c.Links {
		if !g.Get(l[0]).Contains(l[1]) {
			t.Errorf("corrected: no link %s -> %s", l[0], l[1])
		}
	}
	for _, l := range c.NoLinks {
		if g.Get(l[0]).Contains(l[1]) {
			t.Errorf("corrected: has the link %s -> %s", l[0], l[1])
		}
	}
	for _, n := range c.Nodes {
		if !g.Has(n) {
			t.Errorf("corrected: no node %s", n)
		}
	}
	for _, n := range c.NoNodes {
		if g.Has(n) {
			t.Errorf("corrected: has the node %s", n)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file of testdata
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Each correction has a small input that shows the mistake. Without corrections
// we make the reference's graph of it, byte for byte; by default the corrected
// one; and by default without this correction another one, so that it is this
// correction that does it.
//
// upstream.json is written by testdata/corrections/record.py, corrected.json
// with GOCASSO_WRITE_CORRECTED=1, to be read before it is kept.
func TestCorrections(t *testing.T) {
	t.Parallel()
	for _, c := range enrich.AllCorrections() {
		// Those of files in the source: see TestAnnotationFilesOfTheSource in
		// internal/engine; and those that change no graph of Terraform code: see
		// TestCorrectionsOfFiles there.
		// KW-75 is decided before the steps: see TestProviderOfThePlan in package enrich.
		// Those of KW-69 and KW-185 to KW-191 are about reading files and modules:
		// see exact_test.go in internal/ingest/source and its getter.
		if slices.Contains([]enrich.Correction{
			enrich.KW37, enrich.KW39, enrich.KW41, enrich.KW153, enrich.KW42, enrich.KW48, enrich.KW69, enrich.KW73, enrich.KW75, enrich.KW206, // TestServicesHaveExportedNames in internal/engine
			enrich.KW123, enrich.KW139, enrich.KW148, enrich.KW152, enrich.KW154, enrich.KW155, // labels and AgentCore files: see corrected_test.go in steps/annot, and internal_test.go in handlers/aws
			enrich.KW09, enrich.KW102, enrich.KW103, enrich.KW213, // the simplified view: see corrected_test.go in steps/shaping
			enrich.KW178, enrich.KW184, // before there is a graph: see corrected_test.go in internal/build
			enrich.KW185, enrich.KW186, enrich.KW188, enrich.KW189, enrich.KW190, enrich.KW191,
			enrich.KW211, // see classify_test.go in the getter
		}, c.ID) {
			continue
		}
		// <id>, and <id>.<something> for more places of one mistake.
		dirs, err := filepath.Glob(filepath.Join(repository, "testdata/corrections", c.ID.String()+".*"))
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range append(dirs, filepath.Join(repository, "testdata/corrections", c.ID.String())) {
			t.Run(filepath.Base(dir), func(t *testing.T) {
				t.Parallel()
				if _, err := os.Stat(filepath.Join(dir, "plan.json")); err == nil {
					t.Skip("of the base graph: see TestCorrections in internal/build")
				}
				checkCorrection(t, c.ID, dir)
			})
		}
	}
}

func checkCorrection(t *testing.T, id enrich.Correction, dir string) {
	t.Helper()
	var facts correctionCase
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "case.json"))), &facts); err != nil {
		t.Fatal(err)
	}
	run := func(set enrich.Corrections) (paritytest.CorrectedRun, error) {
		v, err := graph.DecodeJSON([]byte(readFile(t, filepath.Join(dir, "input.json"))))
		if err != nil {
			t.Fatal(err)
		}
		st, err := paritytest.Load(v.(*graph.Dict))
		if err != nil {
			t.Fatal(err)
		}
		r, err := paritytest.RunCorrected(t.Context(), st, set)
		if err != nil || !facts.Simplified {
			return r, err
		}
		env, err := paritytest.RecordedEnv(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := shaping.Simplify(st, env); err != nil {
			return r, err
		}
		r.Export, r.Report = pipeline.Export(st), st.CorrectionReport()
		if v, err = graph.DecodeJSON(r.Export); err != nil {
			t.Fatal(err)
		}
		r.Graph, err = graph.FromValue(v)
		return r, err
	}

	upstream := readFile(t, filepath.Join(dir, "upstream.json"))
	compat, err := run(enrich.CompatCorrections())
	var failure struct {
		Error string `json:"error"`
	}
	switch _ = json.Unmarshal([]byte(upstream), &failure); { // a graph has no such key
	case failure.Error != "":
		if err == nil {
			t.Errorf("compat: no error, the reference stops with %s", failure.Error)
		}
	case err != nil:
		t.Fatalf("compat: %v", err)
	case string(compat.Export)+"\n" != upstream:
		t.Errorf("compat: not the reference's graph:\n%s", compat.Export)
	}
	if r := compat.Report; len(r.Active)+len(r.Changed) > 0 {
		t.Errorf("compat reports corrections: %+v", r)
	}
	for _, l := range facts.UpstreamLinks {
		if !compat.Graph.Get(l[0]).Contains(l[1]) {
			t.Errorf("the reference has no link %s -> %s", l[0], l[1])
		}
	}

	set := enrich.DefaultCorrections()
	for _, name := range facts.Without {
		other, err := enrich.ParseCorrection(name)
		if err != nil {
			t.Fatal(err)
		}
		set = set.Without(other)
	}
	corrected, err := run(set)
	if err != nil {
		t.Fatalf("corrected: %v", err)
	}
	facts.check(t, corrected.Graph)
	if !slices.Equal(corrected.Report.Active, set.IDs()) || !slices.Contains(corrected.Report.Changed, id) {
		t.Errorf("the report does not name it: %+v", corrected.Report)
	}
	want := filepath.Join(dir, "corrected.json")
	if os.Getenv("GOCASSO_WRITE_CORRECTED") != "" {
		if err := os.WriteFile(want, append(slices.Clone(corrected.Export), '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if string(corrected.Export)+"\n" != readFile(t, want) {
		t.Errorf("not the corrected graph:\n%s", corrected.Export)
	}
	for node, key := range facts.NoAttributes {
		if !compat.State.NodeMeta(node).Has(key) || corrected.State.NodeMeta(node).Has(key) {
			t.Errorf("%s of %s: compat has it %t, corrected %t", key, node, compat.State.NodeMeta(node).Has(key), corrected.State.NodeMeta(node).Has(key))
		}
	}
	if without, err := run(set.Without(id)); err == nil && len(facts.NoAttributes) == 0 && string(without.Export) == string(corrected.Export) {
		t.Error("the graph is the same without this correction")
	}
}

var (
	quirk     = regexp.MustCompile(`(^|[^"])Upstream quirks?(?:$|[^"\w])`)
	quirkWith = regexp.MustCompile(`Upstream quirks? \((KW-\d+(?:, KW-\d+)*)\)`)
	entryRow  = regexp.MustCompile(`(?m)^\| (KW-\d+) \|`)
	applied   = regexp.MustCompile(`enrich\.KW(\d+)\b|\bCorrects\(KW(\d+)\)|choose\(KW(\d+),`)
)

// Every mistake marked in the code has an entry in the register, every
// correction has one too, and is used in the code.
func TestCorrectionsAreRegistered(t *testing.T) {
	t.Parallel()
	entries := map[string]bool{}
	for _, m := range entryRow.FindAllStringSubmatch(readFile(t, repository+"DEVIATIONS.md"), -1) {
		entries[m[1]] = true
	}
	used := map[string]bool{}
	for _, root := range []string{"internal/enrich", "internal/graph", "internal/build", "internal/ingest", "internal/engine"} {
		err := filepath.WalkDir(repository+root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "corrections_test.go") {
				return err
			}
			for i, line := range strings.Split(readFile(t, path), "\n") {
				if !strings.HasSuffix(path, "_test.go") {
					for _, m := range applied.FindAllStringSubmatch(line, -1) {
						used[m[1]+m[2]+m[3]] = true
					}
				}
				if root == "internal/engine" || !quirk.MatchString(line) { // those there have no entry
					continue
				}
				m := quirkWith.FindStringSubmatch(line)
				if m == nil {
					t.Errorf("%s:%d: a quirk without its entry in DEVIATIONS.md", path, i+1)
					continue
				}
				for _, id := range strings.Split(m[1], ", ") {
					if !entries[id] {
						t.Errorf("%s:%d: there is no entry %s", path, i+1, id)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range enrich.AllCorrections() {
		if !entries[c.ID.String()] {
			t.Errorf("%s has no entry", c.ID)
		}
		if number := strings.TrimPrefix(c.ID.String(), "KW-"); !used[number] {
			t.Errorf("%s is not used in the code", c.ID)
		}
	}
}
