package graph

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMapKeepsInsertionOrder(t *testing.T) {
	t.Parallel()
	m := &Map[int]{}
	for i, k := range []string{"c", "a", "b"} {
		m.Set(k, i)
	}
	m.Set("a", 10) // keeps its place
	m.Delete("c")
	m.Set("c", 11) // goes to the end
	if got := strings.Join(m.Keys(), ""); got != "abc" {
		t.Errorf("keys = %s, want abc", got)
	}
	if v, ok := m.Pop("a"); !ok || v != 10 {
		t.Errorf("Pop(a) = %d, %v", v, ok)
	}
	if m.Has("a") || m.Len() != 2 || m.Delete("a") {
		t.Error("a is still there after Pop")
	}
	if got := m.SetDefault("b", 99); got != 2 {
		t.Errorf("SetDefault on a present key = %d, want 2", got)
	}
}

func TestMapSurvivesManyDeletes(t *testing.T) {
	t.Parallel()
	m := &Map[int]{}
	for i := range 1000 {
		m.Set(fmt.Sprint(i), i)
	}
	seen := 0
	for k, v := range m.All() { // deleting while iterating is allowed
		seen++
		if v%10 != 0 {
			m.Delete(k)
		}
		m.Set("new"+k, 0) // not visited
		m.Delete("new" + k)
	}
	want := []string{"0", "10", "20"}
	if got := m.Keys(); seen != 1000 || len(got) != 100 || !slices.Equal(got[:3], want) {
		t.Errorf("visited %d, left %d, first %v", seen, len(got), got[:3])
	}
	if len(m.entries) > 200 {
		t.Errorf("%d entries kept for 100 keys", len(m.entries))
	}
}

func TestNilContainersRead(t *testing.T) {
	t.Parallel()
	var d *Dict
	var g *Graph
	var n *Names
	var l *List
	var s *Set
	if d.Len()+g.Len()+n.Len()+s.Len() != 0 || d.Get("x") != nil || d.Has("x") ||
		g.Get("x").Contains("y") || l.Contains(nil) || s.Has(nil) || d.DeepCopy() != nil || g.Clone() != nil {
		t.Error("a nil container is not empty")
	}
	for range d.All() {
		t.Error("nil dict has entries")
	}
}

func TestNamesBehaveLikeAPythonList(t *testing.T) {
	t.Parallel()
	n := NewNames("a", "b", "b", "c")
	var visited []string
	for _, name := range n.All() {
		visited = append(visited, name)
		if name == "b" {
			n.Remove("b") // the next item moves up and is skipped
		}
	}
	if got := strings.Join(visited, ""); got != "abc" {
		t.Errorf("visited %s, want abc", got)
	}
	if got := strings.Join(n.Slice(), ""); got != "abc" {
		t.Errorf("left %s, want abc", got)
	}
}

func TestSharedAndCopiedLists(t *testing.T) {
	t.Parallel()
	g := NewGraph()
	g.SetLinks("a", "z", "y")
	shared, copied := g.CloneShallow(), g.Clone()
	sorted := SortGraph(g)
	for name, tt := range map[string]struct {
		g    *Graph
		want string
	}{"sorted": {sorted, "yz"}, "original": {g, "yz"}, "shared": {shared, "yz"}, "copied": {copied, "zy"}} {
		if got := strings.Join(tt.g.Get("a").Slice(), ""); got != tt.want {
			t.Errorf("%s = %s, want %s", name, got, tt.want)
		}
	}
}
