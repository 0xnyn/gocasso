package expand

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// TestDifferential replays calls of the reference's functions that were
// recorded on random graphs, made to be full of the names that trip them:
// common prefixes, modules, keys, copies with gaps, missing metadata. Results
// have to agree in content, order and, where Python raises, in the exception.
func TestDifferential(t *testing.T) {
	files, err := filepath.Glob("testdata/*.jsonl.gz")
	if err != nil || len(files) == 0 {
		t.Fatal("no recorded calls", err)
	}
	for _, file := range files {
		ran := map[string]int{}
		for _, line := range readLines(t, file) {
			v, err := graph.DecodeJSON(line)
			if err != nil {
				t.Fatal(err)
			}
			c := v.(*graph.Dict)
			op, _ := c.GetStr("op")
			ran[op]++
			if diff := replay(t, c, op); diff != "" {
				id, _ := c.GetStr("id")
				t.Errorf("%s %s %s: %s", file, id, op, diff)
			}
		}
		t.Log(file, ran)
	}
}

func readLines(t *testing.T, file string) [][]byte {
	t.Helper()
	f, err := os.Open(file) //nolint:gosec // G304: a fixture
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var lines [][]byte
	s := bufio.NewScanner(z)
	s.Buffer(nil, 64<<20)
	for s.Scan() {
		lines = append(lines, append([]byte(nil), s.Bytes()...))
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

func replay(t *testing.T, c *graph.Dict, op string) string {
	t.Helper()
	in := c.GetDict("in")
	before := in.DeepCopy()
	st, err := enrich.FromDict(in)
	if err != nil {
		t.Fatal(err)
	}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	if limit, ok := c.Get("max_nodes").(graph.Int); ok {
		env.Options.MaxNodes = int(limit)
	}
	got, err := call(t.Context(), op, c.GetList("args").Items, st, env)

	if exception, ok := c.GetStr("error"); ok {
		detail, _ := c.GetStr("detail")
		return compareError(err, exception, detail)
	}
	if err != nil {
		return "error: " + err.Error()
	}
	if a, b := text(got), text(c.Get("result")); a != b {
		return "\n got " + a + "\nwant " + b
	}
	wantGraph, wantMeta := before.Get("graphdict"), before.Get("meta_data")
	if graph.Truthy(c.Get("changed")) {
		wantGraph, wantMeta = c.Get("graphdict"), c.Get("meta_data")
	}
	if a, b := text(st.Graph.ToValue()), text(wantGraph); a != b {
		return "graph\n got " + a + "\nwant " + b
	}
	// Step 9 adds metadata in the order of a Python set.
	f := graph.JSONFormat{SortKeys: op == "detect" || op == "pipeline"}
	if a, b := string(graph.EncodeJSON(st.Meta, f)), string(graph.EncodeJSON(wantMeta, f)); a != b {
		return "metadata\n got " + a + "\nwant " + b
	}
	return ""
}

func compareError(err error, exception, detail string) string {
	var limit *NodeLimitError
	var crash *CrashError
	switch {
	case errors.As(err, &limit):
		// The texts differ, the numbers and the list may not.
		_, list, _ := strings.Cut(limit.Error(), "counts:")
		total := "would make the diagram " + limit.Total.String() + " nodes"
		if exception == "TerravisionError" && strings.Contains(detail, total) &&
			strings.Contains(detail, "counts:"+list+"\n") {
			return ""
		}
	case errors.As(err, &crash):
		if crash.Exception == exception && crash.Detail == detail {
			return ""
		}
	}
	return fmt.Sprintf("error is %v\nwant %s: %s", err, exception, detail)
}

func text(v graph.Value) string { return string(graph.EncodeJSON(v, graph.JSONFormat{})) }

func bigValue(n *big.Int) graph.Value {
	if n == nil {
		return nil
	}
	if n.IsInt64() {
		return graph.Int(n.Int64())
	}
	b := &graph.BigInt{}
	b.Set(n)
	return b
}

func call(ctx context.Context, op string, args []graph.Value, st *enrich.State, env enrich.Env) (graph.Value, error) {
	x := &expander{st: st, env: env}
	str := func(i int) string { return string(args[i].(graph.Str)) }
	number := func(i int) int { return int(args[i].(graph.Int)) }
	switch op {
	case "detect":
		return nil, DetectAndSetCounts(ctx, st, env)
	case "create":
		return nil, CreateMultipleResources(ctx, st, env)
	case "cleanup":
		return nil, CleanupCrossSubnetConnections(ctx, st, env)
	case "pipeline":
		for _, step := range []enrich.Step{DetectAndSetCounts, CreateMultipleResources, CleanupCrossSubnetConnections} {
			if err := step(ctx, st, env); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case "extend_sg":
		extendSecurityGroups(st)
		return nil, nil
	case "singular":
		return nil, x.handleSingularReferences(ctx)
	case "suffix":
		names, err := x.addNumberSuffix(number(0), str(1))
		return graph.NewStrList(names.Slice()...), err
	case "parents":
		names, err := graph.NamesFromValue(args[2])
		if err != nil {
			return nil, err
		}
		x.multiple = names.Slice()
		return nil, x.addMultiplesToParents(number(0), str(1))
	case "needs":
		multiple, err := x.needsMultiple(str(0), str(1))
		return graph.Bool(multiple), err
	case "parent_count":
		found, err := x.anyParentHasCount(str(0))
		return graph.Bool(found), err
	case "variant":
		kind, _ := handlers.CheckVariant(env, str(0), enrich.AsMetadata(args[1]))
		return graph.Str(kind), nil
	case "consolidated":
		return graph.Str(x.consolidatedInto(str(0))), nil
	case "parse":
		n, err := parseCount(args[0])
		return bigValue(n), err
	case "instances":
		n, err := x.instanceCount("", args[0].(*graph.Dict))
		return bigValue(n), err
	}
	patterns, err := compilePatterns(env.Rules.Tables.MultiInstancePatterns)
	if err != nil {
		return nil, err
	}
	switch op {
	case "matching":
		return graph.NewStrList(matchingNodes(st, str(0), patterns)...), nil
	case "count_refs":
		p := patterns[number(0)]
		return graph.NewList(
			graph.Int(p.countReferences(args[1], st.Graph)),
			graph.NewStrList(p.references(args[1])...)), nil
	}
	return nil, errors.New("unknown function " + op)
}
