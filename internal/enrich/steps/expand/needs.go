package expand

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// needsMultiple is needs_multiple: whether a resource should become numbered
// copies when parent does.
//
// Upstream quirk (KW-108): its only caller, add_number_suffix, goes on if this is true
// *or* the resource is a node, and it only asks about nodes. So the answer never
// matters; what does is that it stops the run for some graphs, see
// [expander.anyParentHasCount].
//
// So the correction of KW-108 does not ask.
func (x *expander) needsMultiple(resource, parent string) (bool, error) {
	if x.st.Corrects(enrich.KW108) {
		for _, p := range graph.ListOfParents(x.st.Graph, resource, false) {
			if !isCopy(p) && !x.st.Meta.Has(p) {
				x.st.MarkCorrected(enrich.KW108) // the reference may stop here
			}
		}
		return true, nil
	}
	tables := &x.env.Rules.Tables
	target := resource
	if name := x.consolidatedInto(resource); name != "" && graph.Truthy(x.st.Meta.Get(resource)) {
		target = name
	}
	parentHasCount, err := x.anyParentHasCount(resource)
	if err != nil {
		return false, err
	}
	meta, err := itemDictOrEmpty(x.st.Meta, target)
	if err != nil {
		return false, err
	}
	hasCount, err := countAtLeast(meta.Get("count"), 1)
	if err != nil {
		return false, err
	}
	groupWithCount, err := x.securityGroupWithCount(resource, parent)
	if err != nil {
		return false, err
	}
	hasVariant := false
	if v, ok := x.st.Meta.Lookup(resource); ok {
		_, hasVariant = handlers.CheckVariant(x.env, resource, enrich.AsMetadata(v))
	}

	resourceType := firstType(resource)
	isGroup := slices.Contains(tables.GroupNodes, resourceType)
	targetIsGroup := slices.Contains(tables.GroupNodes, firstType(target))
	noHandler := isGroup || !slices.ContainsFunc(x.env.Rules.Handlers,
		func(h model.HandlerConfig) bool { return h.Pattern == resourceType })
	multiple := (targetIsGroup && hasCount) || groupWithCount || (parentHasCount && (hasVariant || hasCount))
	return multiple &&
		!isCopy(target) &&
		noHandler &&
		!slices.Contains(tables.SharedServices, resourceType) &&
		!strings.Contains(resource, "aws_route_table."), nil
}

// securityGroupWithCount is whether resource is a security group whose parent
// is planned more than once.
func (x *expander) securityGroupWithCount(resource, parent string) (bool, error) {
	if graph.TypeOf(resource) != "aws_security_group" {
		return false, nil
	}
	if x.st.OriginalMeta == nil {
		return false, keyError("original_metadata")
	}
	planned, err := itemDictOrEmpty(x.st.OriginalMeta, parent)
	if err != nil {
		return false, err
	}
	return countAtLeast(planned.Get("count"), 2)
}

// countAtLeast is whether a count is set and at least n.
func countAtLeast(v graph.Value, n int64) (bool, error) {
	if !graph.Truthy(v) {
		return false, nil
	}
	count, err := parseCount(v)
	if err != nil {
		return false, err
	}
	return !count.IsInt64() && count.Sign() > 0 || count.IsInt64() && count.Int64() >= n, nil
}

// anyParentHasCount is any_parent_has_count: whether a node that points at
// target is a copy or has a count.
//
// Upstream quirk (KW-108): a parent without metadata raises KeyError, which ends the
// whole run; here that is a [CrashError]. Parents are found by prefix, so an
// unrelated resource with a longer name can cause it.
//
// Upstream quirk (KW-107): only numbers count, so a parent with for_each, or a count that
// is text, has none. If no attribute is set the last one is still looked at, so
// max_capacity = 0 does count.
func (x *expander) anyParentHasCount(target string) (bool, error) {
	found := false
	for _, parent := range graph.ListOfParents(x.st.Graph, target, false) {
		if isCopy(parent) {
			return true, nil
		}
		meta, err := itemDict(x.st.Meta, parent)
		if err != nil {
			return false, err
		}
		var count graph.Value
		for _, attribute := range []string{"count", "for_each", "desired_count", "max_capacity"} {
			if count = meta.Get(attribute); graph.Truthy(count) {
				break
			}
		}
		if isInt(count) {
			found = true
		}
	}
	return found, nil
}

// consolidatedInto is consolidated_node_check, with "" for none.
func (x *expander) consolidatedInto(resource string) string {
	name, _ := handlers.ConsolidatedNode(x.env, resource)
	return name
}
