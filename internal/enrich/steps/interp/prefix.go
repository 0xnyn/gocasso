package interp

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// PrefixModuleNames is prefix_module_names, step 1: in all_resource, a resource
// of a module folder is renamed to module.<call>.<type>.<name>, with one copy of
// its block for each call of the folder.
//
// Upstream quirk (KW-13): only the bare name of the call is used, so a resource two
// modules deep gets the name of the inner call alone, and that is not its
// address.
//
// Upstream quirk (KW-168): a name counts as prefixed if it contains "module." anywhere,
// also one of a resource called "my_module.x".
func PrefixModuleNames(ctx context.Context, st *enrich.State, _ enrich.Env) error {
	all, err := required(st.Resources, "all_resource")
	if err != nil {
		return err
	}
	for file, blocks := range all.All() {
		if err := ctx.Err(); err != nil {
			return err
		}
		callers := moduleCallsForFile(file, st.ModuleSources)
		if len(callers) == 0 {
			continue
		}
		elements, err := items(blocks)
		if err != nil {
			return err
		}
		renamed := graph.NewList()
		for _, element := range elements {
			block, err := asDict(element)
			if err != nil {
				return err
			}
			done, err := allPrefixed(block)
			if err != nil {
				return err
			}
			if done {
				renamed.Append(block)
				continue
			}
			for _, call := range callers {
				c, err := copyForCall(block, call)
				if err != nil {
					return err
				}
				renamed.Append(c)
			}
		}
		all.Set(file, renamed)
	}
	return nil
}

func allPrefixed(block *graph.Dict) (bool, error) {
	for _, resources := range block.All() {
		names, err := items(resources)
		if err != nil {
			return false, err
		}
		for _, name := range names {
			prefixed, err := contains(name, "module.")
			if err != nil || !prefixed {
				return false, err
			}
		}
	}
	return true, nil
}

func copyForCall(block *graph.Dict, call string) (*graph.Dict, error) {
	c := &graph.Dict{}
	for resourceType, v := range block.All() {
		resources, err := asDict(v)
		if err != nil {
			return nil, err
		}
		renamed := &graph.Dict{}
		for name, attrs := range resources.All() {
			if !strings.Contains(name, "module.") {
				name = "module." + call + "." + resourceType + "." + name
			}
			renamed.Set(name, graph.DeepCopy(attrs))
		}
		c.Set(resourceType, renamed)
	}
	return c, nil
}

// moduleCallsForFile is _module_calls_for_file: the module calls whose folder
// holds the file. Only the longest folder counts.
//
// Upstream quirk (KW-168): the folder may occur anywhere in the path, so a relative one
// also matches further down.
func moduleCallsForFile(file string, sources *graph.Dict) []string {
	path := graph.NormPath(file)
	var calls []string
	longest := -1
	for call, source := range sources.All() {
		folder := graph.NormPath(graph.PyStr(source))
		if !strings.Contains(path, folder+"/") {
			continue
		}
		n := utf8.RuneCountInString(folder)
		if n > longest {
			longest, calls = n, nil
		}
		if n == longest {
			calls = append(calls, call)
		}
	}
	return calls
}
