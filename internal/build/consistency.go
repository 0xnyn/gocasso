package build

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// MismatchError means that plan, graph and source are not of the same project.
type MismatchError struct{ Message string }

func (e *MismatchError) Error() string { return e.Message }

// CheckConsistency is validate_consistency, which plan-file mode runs once the
// source is parsed.
//
// Upstream quirk (KW-184): only the first managed resource is looked at, and its name
// without type is enough to find it in the graph. As the graph was built from
// the plan, that part cannot fail here.
func CheckConsistency(st *enrich.State) error {
	changes, err := managed(st)
	if err != nil || len(changes) == 0 {
		return err
	}
	if st.Corrects(enrich.KW184) && !typesMissing(st, changes) {
		if first, _ := changes[0].GetStr("type"); st.Resources.Len() > 0 && !hasType(st.Resources, typePrefix(first)) {
			st.MarkCorrected(enrich.KW184)
		}
		return nil // the graph was made from the plan and has them all
	}
	address, _ := changes[0].GetStr("address")
	kind, _ := changes[0].GetStr("type")
	prefix := typePrefix(kind)
	if st.Resources.Len() > 0 && !hasType(st.Resources, prefix) {
		return &MismatchError{fmt.Sprintf("Inputs appear to be from different projects. "+
			"Plan resources use '%s' prefix but source directory contains no matching resource types.", prefix)}
	}
	if st.Graph == nil || st.Graph.Len() == 0 {
		return nil
	}
	last := address[strings.LastIndex(address, ".")+1:]
	for node := range st.Graph.All() {
		if strings.Contains(node, address) || strings.Contains(node, last) {
			return nil
		}
	}
	return &MismatchError{fmt.Sprintf("Inputs appear to be from different projects. "+
		"Plan resource '%s' not found in graph.", address)}
}

// typePrefix returns the provider's part of a type, such as "aws_".
func typePrefix(kind string) string {
	prefix, _, _ := strings.Cut(kind, "_")
	return prefix + "_"
}

// typesMissing reports whether the source has no resource of any provider in the
// plan. One that is missing can come from a module that was not found.
func typesMissing(st *enrich.State, changes []*graph.Dict) bool {
	return st.Resources.Len() > 0 && !slices.ContainsFunc(changes, func(change *graph.Dict) bool {
		kind, _ := change.GetStr("type")
		return hasType(st.Resources, typePrefix(kind))
	})
}

func hasType(resources *graph.Dict, prefix string) bool {
	for _, v := range resources.All() {
		blocks, ok := v.(*graph.List)
		if !ok {
			continue
		}
		for _, b := range blocks.Items {
			block, ok := b.(*graph.Dict)
			if !ok {
				continue
			}
			for name := range block.All() {
				if strings.HasPrefix(name, prefix) {
					return true
				}
			}
		}
	}
	return false
}
