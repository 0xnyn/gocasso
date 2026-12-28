package graph

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Limits are the sizes above which a graph or a file is refused, so that no input
// can use up the memory. 0 is no limit.
type Limits struct {
	// Nodes counts nodes and targets that are no nodes, Edges the links.
	Nodes, Edges int
	// Depth is how many boxes may be inside each other.
	Depth int
	// Address is the length of a node's address, in bytes.
	Address int
	// Bytes is the size of one file.
	Bytes int64
}

// DefaultLimits are far above any diagram that can be read. Nodes is TerraVision's
// limit.
func DefaultLimits() Limits {
	return Limits{Nodes: 10_000, Edges: 100_000, Depth: 100, Address: 2048, Bytes: 256 << 20}
}

// LimitError means that something is over one of the [Limits].
type LimitError struct {
	// What is over the limit, such as "has 12000 nodes".
	What string
	// Limit is the limit in words, and Setting the environment variable for it.
	Limit, Setting string
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("%s, over the limit of %s; set %s to a larger number, or to 0 for no limit", e.What, e.Limit, e.Setting)
}

// Named returns the error with the name of a file, as the subject of its
// sentence. Other errors are returned with the name before a colon.
func Named(name string, err error) error {
	if over := (*LimitError)(nil); errors.As(err, &over) {
		return &LimitError{name + " " + over.What, over.Limit, over.Setting}
	}
	return fmt.Errorf("%s: %w", name, err)
}

// The environment variables for the limits.
const (
	MaxNodesSetting   = "GOCASSO_MAX_NODES"
	MaxEdgesSetting   = "GOCASSO_MAX_EDGES"
	MaxDepthSetting   = "GOCASSO_MAX_DEPTH"
	MaxAddressSetting = "GOCASSO_MAX_ADDRESS"
	MaxInputSetting   = "GOCASSO_MAX_INPUT_MB"
)

func over(value, limit int, setting, format string, args ...any) error {
	if limit <= 0 || value <= limit {
		return nil
	}
	return &LimitError{fmt.Sprintf(format, args...), fmt.Sprint(limit), setting}
}

// CheckValue checks a decoded graph file, before anything else is done with it.
// It takes time in proportion to its size, and stops at the first limit. What is
// no graph is no concern of it.
func (l Limits) CheckValue(v Value) error {
	content, err := FileContent(v)
	if err != nil {
		return nil //nolint:nilerr // others say what is wrong with it
	}
	file, ok := content.(*Dict)
	if !ok {
		return nil
	}
	edges := 0
	for _, targets := range file.All() {
		if list, ok := targets.(*List); ok {
			edges += len(list.Items)
		}
	}
	if err := errors.Join(
		over(file.Len(), l.Nodes, MaxNodesSetting, "has %d nodes", file.Len()),
		over(edges, l.Edges, MaxEdgesSetting, "has %d links", edges)); err != nil {
		return err
	}
	g := NewGraph()
	for node, targets := range file.All() {
		names := NewNames()
		if list, ok := targets.(*List); ok {
			for _, item := range list.Items {
				if s, ok := item.(Str); ok {
					names.Append(string(s))
				}
			}
		}
		g.Set(node, names)
	}
	return l.Check(g)
}

// Check checks a graph.
func (l Limits) Check(g *Graph) error {
	if err := over(g.Len(), l.Nodes, MaxNodesSetting, "has %d nodes", g.Len()); err != nil {
		return err
	}
	if n := g.EdgeCount(); l.Edges > 0 && n > l.Edges {
		return over(n, l.Edges, MaxEdgesSetting, "has %d links", n)
	}
	long := func(name string) error {
		return over(len(name), l.Address, MaxAddressSetting, "has an address of %d characters (%.40s...)", len(name), name)
	}
	others := map[string]bool{}
	for node, links := range g.All() {
		if err := long(node); err != nil {
			return err
		}
		for _, target := range links.All() {
			if err := long(target); err != nil {
				return err
			}
			if !g.Has(target) {
				others[target] = true
			}
		}
	}
	nodes := g.Len() + len(others)
	if err := over(nodes, l.Nodes, MaxNodesSetting, "has %d nodes", nodes); err != nil {
		return err
	}
	if l.Depth > 0 {
		depth, box := Depth(g)
		return over(depth, l.Depth, MaxDepthSetting, "has %d containers inside each other, down to %.80s", depth, box)
	}
	return nil
}

// ReadFile is os.ReadFile for a file of at most Limits.Bytes.
func (l Limits) ReadFile(path string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if l.Bytes <= 0 {
		return io.ReadAll(f)
	}
	tooLarge := func(size string) error {
		return Named(path, &LimitError{"has " + size, fmt.Sprintf("%d MB", l.Bytes>>20), MaxInputSetting})
	}
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() && info.Size() > l.Bytes {
		return nil, tooLarge(fmt.Sprintf("%d MB", (info.Size()+1<<20-1)>>20))
	}
	data, err := io.ReadAll(io.LimitReader(f, l.Bytes+1)) // a pipe has no size
	if err == nil && int64(len(data)) > l.Bytes {
		return nil, tooLarge("more")
	}
	return data, err
}
