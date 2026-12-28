package pipeline_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

func cases(t *testing.T) map[string]*paritytest.Case {
	t.Helper()
	all, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*paritytest.Case{}
	for _, c := range all {
		byName[c.Name] = c
	}
	return byName
}

// skipPending skips a case whose provider has no handlers yet. That is not a
// pass, and shows as a skip.
func skipPending(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, enrich.ErrNotImplemented) {
		t.Skip("PENDING, not a pass: ", err)
	}
}

// variant is a line of testdata/variants.jsonl.gz: what the reference makes of a
// changed golden input. tools/fixtures/pipeline/record.py describes it.
type variant struct {
	dump      *graph.Dict
	digests   []graph.Value // after each step; None where it varies
	final     string        // "" if the reference fails
	errorText string
	varies    bool
}

// GOCASSO_VARIANTS names another file to use.
func TestVariants(t *testing.T) {
	t.Parallel()
	name := "testdata/variants.jsonl.gz"
	if other := os.Getenv("GOCASSO_VARIANTS"); other != "" {
		name = other
	}
	file, err := os.Open(name) //nolint:gosec // G304: chosen by whoever runs the test
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	golden := cases(t)
	sensitive := map[string]bool{}
	lines := bufio.NewScanner(unpacked)
	lines.Buffer(nil, 1<<26)
	n := 0
	for ; lines.Scan(); n++ {
		v, err := graph.DecodeJSON(lines.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		line := v.(*graph.Dict)
		caseName, _ := line.GetStr("case")
		kind, _ := line.GetStr("kind")
		if kind != "annotated" && line.Has("final") {
			sensitive[caseName] = true
		}
		t.Run(fmt.Sprintf("%s/%s/%s", kind, caseName, graph.PyStr(line.Get("seed"))), func(t *testing.T) {
			t.Parallel()
			checkVariant(t, newVariant(t, golden[caseName], line))
		})
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 300 {
		t.Errorf("only %d variants", n)
	}
	// The cases whose graph depends on the order of the input's nodes, in the
	// reference and so here (project/parity.md says on what). In all others
	// no shuffle changes the export.
	if got := slices.Sorted(maps.Keys(sensitive)); name == "testdata/variants.jsonl.gz" && !slices.Equal(got, []string{
		"aws/nested-modules", "aws/secretsmanager-rds", "aws/wordpress", "gcp/gcp-three-tier-webapp", "gcp/gcp-us8-vpc",
	}) {
		t.Errorf("order-sensitive cases: %v", got)
	}
}

func newVariant(t *testing.T, c *paritytest.Case, line *graph.Dict) variant {
	t.Helper()
	dump, err := c.Dump()
	if err != nil {
		t.Fatal(err)
	}
	change(dump, line.GetDict("change"))
	final, err := c.File("oracle-final.json")
	if err != nil {
		t.Fatal(err)
	}
	v := variant{dump: dump, digests: line.GetList("digests").Items, final: string(final)}
	if other, ok := line.GetStr("final"); ok {
		v.final = other
	}
	v.errorText, _ = line.GetStr("error")
	v.varies = line.Has("varies")
	return v
}

// change is apply in record.py.
func change(dump, change *graph.Dict) {
	index := func(v graph.Value) int { return int(v.(graph.Int)) }
	reorder := func(key string, order *graph.List) {
		old, reordered := dump.GetDict(key), &graph.Dict{}
		keys := old.Keys()
		for _, i := range order.Items {
			reordered.Set(keys[index(i)], old.Get(keys[index(i)]))
		}
		dump.Set(key, reordered)
	}
	if order := change.GetList("graph"); order != nil {
		nodes := graph.NewList()
		old := dump.GetDict("original_graphdict")
		keys := old.Keys()
		for _, item := range order.Items {
			node, links := item.(*graph.List).Items[0], item.(*graph.List).Items[1]
			nodes.Append(node)
			before, after := old.GetList(keys[index(node)]), graph.NewList()
			for _, i := range links.(*graph.List).Items {
				after.Append(before.Items[index(i)])
			}
			old.Set(keys[index(node)], after)
		}
		reorder("original_graphdict", nodes)
	}
	if order := change.GetList("meta"); order != nil {
		reorder("original_metadata", order)
		before, after := dump.GetList("node_list"), graph.NewList()
		for _, i := range change.GetList("nodes").Items {
			after.Append(before.Items[index(i)])
		}
		dump.Set("node_list", after)
	}
	if a := change.GetDict("annotations"); a != nil {
		dump.Set("annotations", a)
	}
}

func checkVariant(t *testing.T, v variant) {
	t.Helper()
	st, err := paritytest.Load(v.dump)
	if err != nil {
		t.Fatal(err)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	compare := func(at int, name string) {
		if want := v.digests[at]; want != nil && graph.Str(digest(st)) != want {
			t.Fatalf("another state after step %02d %s", at, name)
		}
	}
	compare(0, "loaded")
	for _, s := range pipeline.Steps() {
		err := s.Apply(t.Context(), st, env)
		skipPending(t, err)
		if err != nil {
			if v.errorText == "" || s.Number != len(v.digests) {
				t.Fatalf("got error %v, want %q after %d steps", err, v.errorText, len(v.digests)-1)
			}
			return
		}
		if s.Number >= len(v.digests) {
			t.Fatalf("no error in step %02d %s, want %q", s.Number, s.Name, v.errorText)
		}
		compare(s.Number, s.Name)
	}
	pipeline.Finish(st)
	if got := string(pipeline.Export(st)); !v.varies && got != v.final {
		t.Error("another export")
	}
}

// digest is that of record.py: everything but the keys no step reads or writes,
// links sorted.
func digest(st *enrich.State) string {
	all, d := st.Dict(), &graph.Dict{}
	for key, v := range all.All() {
		switch key {
		case "plandata", "tfgraph", "tf_resources_created":
		case "graphdict", "original_graphdict", "original_graphdict_with_relations":
			sorted := &graph.Dict{}
			for node, links := range v.(*graph.Dict).All() {
				var names []string
				for _, link := range links.(*graph.List).Items {
					names = append(names, string(link.(graph.Str)))
				}
				slices.Sort(names)
				sorted.Set(node, graph.NewStrList(names...))
			}
			d.Set(key, sorted)
		default:
			d.Set(key, v)
		}
	}
	sum := sha256.Sum256(graph.EncodeJSON(d, graph.JSONFormat{Compact: true, SortKeys: true, Unicode: true}))
	return hex.EncodeToString(sum[:])[:16]
}

func export(ctx context.Context, c *paritytest.Case) ([]byte, error) {
	st, err := c.Input(false)
	if err != nil {
		return nil, err
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		return nil, err
	}
	if err := pipeline.Run(ctx, st, env); err != nil {
		return nil, err
	}
	return pipeline.Export(st), nil
}

// The same input gives the same bytes: twenty times, the last ten on one
// processor. Go starts iterating a map at a random place, so a result that
// depends on one does not survive this. Not parallel: GOMAXPROCS is global. With
// -short there are only four runs.
func TestDeterminism(t *testing.T) {
	runs := 20
	if testing.Short() {
		runs = 4
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(0))
	for name, c := range cases(t) {
		t.Run(name, func(t *testing.T) {
			var first []byte
			for i := range runs {
				runtime.GOMAXPROCS([]int{runtime.NumCPU(), 1}[i*2/runs])
				got, err := export(t.Context(), c)
				skipPending(t, err)
				if err != nil {
					t.Fatal(err)
				}
				if first == nil {
					first = got
				}
				if !bytes.Equal(got, first) {
					t.Fatalf("run %d differs from the first", i+1)
				}
			}
		})
	}
}

// The names and modules are those that the reference's source lists.
func TestStepsAreTheReferences(t *testing.T) {
	t.Parallel()
	steps := pipeline.Steps()
	if len(steps) != paritytest.LastStep {
		t.Fatalf("%d steps", len(steps))
	}
	source, err := os.ReadFile("testdata/steps.txt") // tools/oracle/oracle steps
	if err != nil {
		t.Fatal(err)
	}
	var list strings.Builder
	for _, s := range steps {
		fmt.Fprintf(&list, "%02d %s.%s\n", s.Number, s.Module, s.Name)
		if s.Run == nil {
			t.Errorf("%s has no function", s.Name)
		}
	}
	if list.String() != string(source) {
		t.Errorf("got\n%swant\n%s", list.String(), source)
	}
}

func TestHandlersAreComplete(t *testing.T) {
	t.Parallel()
	if err := pipeline.Handlers().Validate("aws", "azure", "gcp"); err != nil {
		t.Error(err)
	}
}

func TestRunNamesTheFailingStep(t *testing.T) {
	t.Parallel()
	st, err := cases(t)["aws/bastion"].Input(false)
	if err != nil {
		t.Fatal(err)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	env.Options.MaxNodes = 5
	if err := pipeline.Run(t.Context(), st, env); err == nil || !strings.Contains(err.Error(), "step 12 create_multiple_resources") {
		t.Errorf("error = %v", err)
	}
}

// Whatever the state holds, Run returns an error rather than panic.
func TestRunNeverPanics(t *testing.T) {
	t.Parallel()
	p, err := enrich.NewEnv(&enrich.State{ProviderDetection: detected("aws")})
	if err != nil {
		t.Fatal(err)
	}
	var crash *enrich.PanicError
	// Windows delivers a nil dereference on the stack of the goroutine, and Go's
	// runtime gives up if that is still small: "exception dispatched below
	// goroutine stack bottom". No recover can help then.
	if runtime.GOOS != "windows" {
		if err := pipeline.Run(t.Context(), nil, p); !errors.As(err, &crash) {
			t.Errorf("without a state: %v, want a PanicError", err)
		}
	}
	for name, c := range cases(t) {
		for _, bad := range []graph.Value{nil, graph.Str("x"), graph.Bool(true), graph.NewList(graph.NewList())} {
			dump, err := c.Dump()
			if err != nil {
				t.Fatal(err)
			}
			// A replay takes the plan's attributes; every third entry is broken.
			meta := dump.GetDict("original_metadata")
			for i, node := range meta.Keys() {
				if i%3 == 0 {
					meta.Set(node, bad)
				}
			}
			st, err := paritytest.Load(dump)
			if err != nil {
				t.Fatal(err)
			}
			env, err := paritytest.RecordedEnv(st)
			if err != nil {
				t.Fatal(err)
			}
			corrected, correctedEnv := st.Clone(), env
			all := enrich.DefaultCorrections()
			for _, c := range enrich.AllCorrections() {
				all = all.With(c.ID)
			}
			correctedEnv.Options.Corrections = all
			if err := pipeline.Run(t.Context(), st, env); errors.As(err, &crash) {
				t.Errorf("%s with %s: %v\n%s", name, graph.PyRepr(bad), err, crash.Stack)
			}
			if err := pipeline.Run(t.Context(), corrected, correctedEnv); errors.As(err, &crash) {
				t.Errorf("corrected: %s with %s: %v\n%s", name, graph.PyRepr(bad), err, crash.Stack)
			}
		}
	}
}

func detected(provider string) *graph.Dict {
	d := &graph.Dict{}
	d.Set("primary_provider", graph.Str(provider))
	return d
}
