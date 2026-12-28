package graph

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// naiveOuter follows every box outwards anew, as TerraVision does.
func naiveOuter(parents *Graph, node string) map[string]bool {
	seen := map[string]bool{}
	for _, box := range parents.Get(node).Slice() {
		pending := parents.Get(box).Slice()
		for len(pending) > 0 {
			outer := pending[0]
			pending = pending[1:]
			if !seen[outer] {
				seen[outer] = true
				pending = append(pending, parents.Get(outer).Slice()...)
			}
		}
	}
	return seen
}

func TestOuterBoxes(t *testing.T) {
	t.Parallel()
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a test
		parents := NewGraph()
		n := 2 + r.IntN(30)
		for i := range n {
			names := NewNames()
			for range r.IntN(4) {
				names.AppendNew(fmt.Sprint(r.IntN(n)))
			}
			if names.Len() > 0 {
				parents.Set(fmt.Sprint(i), names)
			}
		}
		outer := OuterBoxes(parents)
		for node, boxes := range parents.All() {
			if boxes.Len() < 2 {
				continue
			}
			around := naiveOuter(parents, node)
			for _, box := range boxes.All() {
				if outer[node][box] != around[box] {
					t.Fatalf("seed %d: %s in %s: %v, want %v", seed, node, box, outer[node][box], around[box])
				}
			}
		}
	}
	// More boxes than fit into one round.
	parents := NewGraph()
	const n = ancestorChunk + 1000
	for i := range n {
		parents.SetLinks(fmt.Sprint(i), fmt.Sprint(i+1))
	}
	parents.SetLinks("x", "0", fmt.Sprint(n), "apart")
	if got := OuterBoxes(parents)["x"]; len(got) != 1 || !got[fmt.Sprint(n)] {
		t.Errorf("%v", got)
	}
}

func TestGroups(t *testing.T) {
	t.Parallel()
	g := map[string][]string{"a": {"b"}, "b": {"c", "nowhere"}, "c": {"b", "d"}, "d": {"d"}, "e": {"a"}}
	groups := Groups([]string{"a", "b", "c", "d", "e"}, func(n string) []string { return g[n] })
	var got []string
	for _, group := range groups {
		slices.Sort(group)
		got = append(got, strings.Join(group, ""))
	}
	if want := []string{"d", "bc", "a", "e"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestDepth(t *testing.T) {
	t.Parallel()
	star := `{"google_container_cluster.c": [`
	for i := range 200 {
		star += fmt.Sprintf(`"google_container_node_pool.p%d",`, i)
	}
	star = strings.TrimSuffix(star, ",") + "]"
	for i := range 200 {
		star += fmt.Sprintf(`,"google_container_node_pool.p%d":["google_container_cluster.c"]`, i)
	}
	for text, want := range map[string]int{
		`{"aws_instance.a":["aws_instance.b"]}`:                       0,
		`{"aws_vpc.a":[]}`:                                            0, // holds nothing, so nothing is nested
		`{"aws_vpc.a":["aws_instance.b"]}`:                            1,
		`{"aws_vpc.a":["aws_subnet.b"]}`:                              2,
		`{"aws_vpc.a":["aws_subnet.b"],"aws_subnet.b":["aws_vpc.a"]}`: 2,
		`{"aws_group.a":["aws_group.b"],"aws_group.b":["aws_group.c"],"aws_group.c":["aws_group.a"]}`: 3,
		star + "}": 2, // as TerraVision exports a cluster with many pools
	} {
		g, err := LoadFile([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := Depth(g); got != want {
			t.Errorf("%.80s: %d, want %d", text, got, want)
		}
	}
}

func TestLargeSets(t *testing.T) {
	t.Parallel()
	s := NewSet()
	for i := range 100 {
		s.Add(NewSet(Str(fmt.Sprint(i)), Str("x")))
		s.Add(Str(fmt.Sprint(i)))
		s.Add(Int(i))
	}
	if s.Add(NewSet(Str("x"), Str("7"))); s.Len() != 300 || !s.Has(NewSet(Str("x"), Str("99"))) || !s.Has(Float(5)) || s.Has(Str("100")) {
		t.Errorf("%d items", s.Len())
	}
	if !s.Remove(Str("5")) || s.Has(Str("5")) {
		t.Error("a removed item is there")
	}
	if s.Add(Str("5")); !s.Has(Str("5")) || s.Len() != 300 {
		t.Error("an item cannot be put back")
	}
}

func TestRepeatedKeys(t *testing.T) {
	t.Parallel()
	v, keys, err := DecodeJSONKeys([]byte(`{"a":1,"graph":{"b":[],"b":[1],"b":[2]},"a":{"c":1,"c":2}}`))
	if err != nil || PyStr(v) != `{'a': {'c': 2}, 'graph': {'b': [2]}}` {
		t.Errorf("%s, %v", PyStr(v), err)
	}
	if want := []RepeatedKey{{"graph", "b"}, {"a", "c"}, {"", "a"}}; !slices.Equal(keys, want) {
		t.Errorf("%v", keys)
	}
}
