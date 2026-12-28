package annot

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// AddAnnotations is add_annotations, step 8: it adds the nodes and links the
// provider's AUTO_ANNOTATIONS imply, then applies the user's annotations.
func AddAnnotations(_ context.Context, st *enrich.State, env enrich.Env) (err error) {
	defer catch(&err)
	if st.ProviderDetection.Len() == 0 {
		raise("provider_detection not found; the provider must be detected before annotations are added")
	}
	if st.Graph == nil || st.Meta == nil {
		raise("the state has no graph or no metadata")
	}
	for node := range st.Graph.All() {
		for _, rule := range env.Rules.Tables.AutoAnnotations {
			if strings.HasPrefix(graph.NoModuleName(node), rule.Prefix) {
				// Upstream quirk (KW-204): the prefix google_compute_instance is also
				// that of a group, which is a box. What it is linked to is in it.
				if graph.TypeOf(node) != rule.Prefix && rule.Arrow == model.ArrowForward && slices.Contains(env.Rules.Tables.GroupNodes, graph.TypeOf(node)) && st.Corrects(enrich.KW204) {
					st.MarkCorrected(enrich.KW204)
					continue
				}
				// Upstream quirk (KW-208): and so a registry would be in its cluster.
				if graph.TypeOf(node) == rule.Prefix && rule.Arrow == model.ArrowForward && slices.Contains(env.Rules.Tables.GroupNodes, rule.Prefix) && st.Corrects(enrich.KW208) {
					st.MarkCorrected(enrich.KW208)
					continue
				}
				autoAnnotate(st, node, rule)
			}
		}
	}
	if st.Annotations.Len() == 0 {
		return nil
	}
	warn := func(message string) { env.Warnf("add_annotations", "%s", message) }
	// Upstream quirk (KW-42): a section with a mistyped name does nothing, without a
	// word, and a malformed flow is only found when it is drawn.
	if st.Corrects(enrich.KW42) && !CheckSections(st.Annotations, warn) {
		st.MarkCorrected(enrich.KW42)
	}
	if st.Annotations, err = ResolveAnnotationNames(st.Annotations, st, env.Rules); err != nil {
		return err
	}
	if st.Corrects(enrich.KW201) {
		expandTargets(st, st.Annotations, warn)
	}
	modifyNodes(st, st.Annotations, warn)
	modifyMetadata(st, st.Annotations, warn)
	return nil
}

// autoAnnotate applies one rule to one node.
//
// Upstream quirk (KW-07): "type.*" takes the first node with that text anywhere in its
// name, whatever its module or real type, so "aws_ecr" finds an
// "aws_ecr_repository"; without one it invents "type.this" (KW-07).
//
// Upstream quirk (KW-146): a link from the implied node (a reverse arrow) is added again
// if it is there already; one to it is not.
func autoAnnotate(st *enrich.State, node string, rule model.AutoAnnotation) {
	g := st.Graph
	for _, target := range rule.Link {
		if own := ownResource(st, node, target); own == node {
			continue
		} else if own != "" {
			target = own
		}
		if strings.HasSuffix(target, ".*") {
			keyword := typeOf(target)
			found, ok := graph.FindResourceContaining(g.Keys(), keyword)
			if !ok {
				found = keyword + ".this"
				markInferred(st, found)
			}
			target = found
		} else if !g.Has(target) {
			g.SetLinks(target)
			markInferred(st, target)
		}

		if rule.Arrow == model.ArrowForward {
			links := g.Get(node).Clone() // the reference makes a new list
			links.AppendNew(target)
			g.Set(node, links)
			for _, prefix := range rule.Delete {
				for _, link := range links.Slice() {
					if strings.HasPrefix(graph.NoModuleName(link), prefix) {
						links.Remove(link)
					}
				}
			}
			if g.Get(target).Len() == 0 {
				g.SetLinks(target)
			}
		} else {
			links := g.Get(target).Clone()
			links.Append(node)
			g.Set(target, links)
		}

		if !st.Meta.Has(target) {
			st.Meta.Set(target, &graph.Dict{})
		}
	}
}

// markInferred is the first half of the correction of KW-07: a resource that an
// automatic annotation makes up is marked as such in its attributes.
// [enrich.Export] leaves it out, and what draws the graph can tell it from the
// resources of the plan. The reference's own types, such as the users' icon,
// cannot be taken for resources and are not marked.
func markInferred(st *enrich.State, node string) {
	if !st.Corrects(enrich.KW07) || strings.HasPrefix(node, "tv_") {
		return
	}
	if !st.Corrects(enrich.KW05) {
		// One node stands for all of its type then, so also for a planned one that
		// was merged into something else, such as an ECS cluster into its service.
		for planned := range st.OriginalGraph.All() {
			if graph.TypeOf(planned) == graph.TypeOf(node) {
				return
			}
		}
	}
	meta := &graph.Dict{}
	if old := st.NodeMeta(node); old != nil {
		meta = old
	}
	meta.Set(enrich.InferredKey, graph.Bool(true))
	st.Meta.Set(node, meta)
	st.MarkCorrected(enrich.KW07)
}

// ownResource returns the resource of the plan that an automatic annotation of a
// node would make up another one for: with the correction of KW-05 resources
// have their own nodes, so the log group of a function need not be called
// cloudwatch. It is one that the node is linked to, the node itself, or "".
func ownResource(st *enrich.State, node, target string) string {
	if !st.Corrects(enrich.KW05) || strings.HasPrefix(target, "tv_") || strings.HasSuffix(target, ".*") {
		return ""
	}
	kind := graph.TypeOf(target)
	if graph.TypeOf(node) == kind {
		return node // such as a cluster, which needs no other
	}
	for _, link := range st.Graph.Get(node).All() {
		if graph.TypeOf(link) == kind && st.Graph.Has(link) {
			return link
		}
	}
	for other, links := range st.Graph.All() {
		if graph.TypeOf(other) == kind && links.Contains(node) {
			return other
		}
	}
	return ""
}

// ApplyAIAnnotations is apply_ai_annotations: it merges ai under the user's
// annotations and applies the result to the finished graph. It does nothing if
// ai is empty.
//
// Upstream quirk (KW-38, KW-40): the user's annotations, applied in step 8 already, are applied
// a second time, which can undo what later steps did (KW-40). Names are not
// resolved here, so those that a step has renamed do not match. The user's
// fontsize and iconsize are lost in the merge (KW-38).
func ApplyAIAnnotations(st *enrich.State, ai *graph.Dict, warn Warn) (err error) {
	defer catch(&err)
	if ai.Len() == 0 {
		return nil
	}
	merged, err := MergeAnnotations(ai, st.Annotations, nil, warn)
	if err != nil || merged.Len() == 0 {
		return err
	}
	dictOr(merged.Get("generated_by"), "generated_by") // the reference prints it
	if st.Graph == nil || st.Meta == nil {
		raise("the state has no graph or no metadata")
	}
	modifyNodes(st, merged, warn)
	modifyMetadata(st, merged, warn)
	fanOutEdgeLabels(st)
	st.Annotations = merged
	return nil
}

// fanOutEdgeLabels is _fan_out_edge_labels_to_numbered_siblings: the first copy
// of a resource that has edge labels gives them to the copies that have none,
// with each target replaced by the copy of it that they link to.
//
// Upstream quirk (KW-148): copies are told apart from other resources by the name
// without any index, module indexes included, so x[0] and x[1] with different
// links share labels too.
func fanOutEdgeLabels(st *enrich.State) {
	g, meta := st.Graph, st.Meta
	siblings := &graph.Map[[]string]{}
	for node := range g.All() {
		if strings.ContainsAny(node, "~[") {
			base := graph.RemoveNumberedSuffix(node)
			if st.Corrects(enrich.KW148) {
				if exact := graph.WithoutOwnIndex(node); exact != base {
					base = exact
					st.MarkCorrected(enrich.KW148)
				}
			}
			siblings.Set(base, append(siblings.Get(base), node))
		}
	}
	for _, copies := range siblings.All() {
		if len(copies) < 2 {
			continue
		}
		var labels graph.Value
		for _, node := range copies {
			if labels = dictOr(meta.Get(node), node).Get("edge_labels"); graph.Truthy(labels) {
				break
			}
		}
		if !graph.Truthy(labels) {
			continue
		}
		for _, node := range copies {
			if meta.Get(node) == nil {
				continue
			}
			attrs := dictOf(meta.Get(node), node)
			if graph.Truthy(attrs.Get("edge_labels")) {
				continue
			}
			actual := map[string]string{}
			for _, target := range g.Get(node).All() {
				actual[graph.RemoveNumberedSuffix(target)] = target
			}
			remapped := graph.NewList()
			for _, entry := range items(labels, "edge_labels") {
				if d, ok := entry.(*graph.Dict); ok {
					target := firstKey(d, "an edge label")
					name, ok := actual[graph.RemoveNumberedSuffix(target)]
					if !ok {
						name = target
					}
					entry = dict(name, d.Get(target))
				}
				remapped.Append(entry)
			}
			attrs.Set("edge_labels", remapped)
		}
	}
}

// wildcard returns the text before the first "*", if there is one.
func wildcard(pattern string) (prefix string, ok bool) {
	prefix, _, ok = strings.Cut(pattern, "*")
	return prefix, ok
}

// patterns matches nodes with the patterns of the user's annotations.
type patterns struct {
	st   *enrich.State
	warn Warn
	// refused has the patterns that the user has been warned about.
	refused map[string]bool
}

// match reports whether a pattern is about a node: by the reference's rule, that
// the name starts with prefix, the text before the first "*", or with the
// correction of KW-35 as a glob, where "*" stands for any text.
//
// A glob is compared with the whole name and with the name without modules, each
// with and without index and copy number. One that would match every node, such
// as "*", matches none, with a warning.
func (p *patterns) match(pattern, node, prefix string) bool {
	faithful := strings.HasPrefix(graph.NoModuleName(node), prefix)
	if !p.st.Corrects(enrich.KW35) {
		return faithful
	}
	matches := p.glob(pattern, node)
	if matches != faithful {
		p.st.MarkCorrected(enrich.KW35)
	}
	return matches
}

func (p *patterns) glob(pattern, node string) bool {
	if strings.Trim(pattern, "*.") == "" {
		if !p.refused[pattern] {
			p.refused[pattern] = true
			p.warn.say("the pattern '%s' matches every node; ignored", pattern)
		}
		return false
	}
	for _, name := range []string{node, graph.WithoutOwnIndex(node)} {
		if globMatches(pattern, name) || globMatches(pattern, graph.NoModuleName(name)) {
			return true
		}
	}
	return false
}

// nodes returns the nodes of the graph that a pattern matches.
func (p *patterns) nodes(pattern string) []string {
	return slices.DeleteFunc(p.st.Graph.Keys(), func(n string) bool { return !p.glob(pattern, n) })
}

// globMatches reports whether a text is a pattern with each "*" replaced by any
// text.
func globMatches(pattern, text string) bool {
	parts := strings.Split(pattern, "*")
	rest, ok := strings.CutPrefix(text, parts[0])
	if !ok || len(parts) == 1 {
		return ok && rest == ""
	}
	for _, part := range parts[1 : len(parts)-1] {
		if _, rest, ok = strings.Cut(rest, part); !ok {
			return false
		}
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}

// modifyNodes is modify_nodes: add, connect, disconnect and remove, in this
// order, so that a removal always wins.
//
// Upstream quirk (KW-35, KW-36): a pattern is not a glob. The source in connect and
// disconnect, and a name in remove, match every node whose name without modules
// starts with the text before the first "*"; so "*.logs" matches everything,
// and in remove deletes the whole graph (KW-35, KW-36). Targets have no
// patterns.
//
// Upstream quirk (KW-200): an arrow with a label is added also if there is one
// the other way, and disconnect only takes away one direction, so that a later
// step can draw the other.
//
// Upstream quirk (KW-201): a pattern among the targets becomes a node of that
// name. A pattern in remove that matches nothing, or all resources, does so
// without a word.
//
// Upstream quirk (KW-147): a source that a pattern matches may be the target itself,
// which then links to itself. A target need not exist. A removed node stays in
// the lists of others, and its metadata stays.
func modifyNodes(st *enrich.State, a *graph.Dict, warn Warn) {
	g := st.Graph
	globs := &patterns{st: st, warn: warn, refused: map[string]bool{}}
	if add := a.Get("add"); graph.Truthy(add) {
		for _, node := range items(add, "add") {
			g.SetDefault(strOf(node, "a node to add"), graph.NewNames())
		}
	}
	for source, targets := range dictOr(a.Get("connect"), "connect").All() {
		for _, target := range items(targets, "connect of "+source) {
			labelled := false
			if d, ok := target.(*graph.Dict); ok {
				target = graph.Str(firstKey(d, "a target of "+source))
				labelled = st.Corrects(enrich.KW200)
			}
			// back reports whether a label is for an arrow that is there the other way.
			back := func(node string) bool {
				to := strOf(target, "a target of "+source)
				if !labelled || g.Get(node).Contains(to) || !g.Get(to).Contains(node) {
					return false
				}
				st.MarkCorrected(enrich.KW200)
				return true
			}
			prefix, pattern := wildcard(source)
			if !pattern {
				if !g.Has(source) {
					warn.say("connect source '%s' not in graphdict; skipping", source)
					continue
				}
				if !back(source) {
					g.Get(source).AppendNew(strOf(target, "a target of "+source))
				}
				continue
			}
			for node, links := range g.All() {
				if globs.match(source, node, prefix) {
					to := strOf(target, "a target of "+source)
					if st.Corrects(enrich.KW147) && to == node {
						st.MarkCorrected(enrich.KW147)
						continue
					}
					if !back(node) {
						links.AppendNew(to)
					}
				}
			}
		}
	}
	for source, targets := range dictOr(a.Get("disconnect"), "disconnect").All() {
		for _, target := range items(targets, "disconnect of "+source) {
			target, ok := target.(graph.Str)
			if !ok {
				continue // no node has such a name
			}
			prefix, pattern := wildcard(source)
			if !pattern {
				if links := g.Get(source); links != nil {
					links.Remove(string(target))
				}
				removeBack(st, source, string(target))
				continue
			}
			for node, links := range g.All() {
				if globs.match(source, node, prefix) {
					links.Remove(string(target))
					removeBack(st, node, string(target))
				}
			}
		}
	}
	for _, v := range itemsOr(a.Get("remove"), "remove") {
		name := strOf(v, "a node to remove")
		prefix, pattern := wildcard(name)
		if !pattern {
			if !g.Has(name) && st.Corrects(enrich.KW201) {
				warn.say("remove: %s is not in the graph.%s", name, didYouMean(name, g.Keys()))
			}
			remove(st, name)
			continue
		}
		var matched []string
		for _, node := range g.Keys() {
			if globs.match(name, node, prefix) {
				matched = append(matched, node)
			}
		}
		if st.Corrects(enrich.KW201) && !globs.refused[name] {
			if len(matched) == 0 {
				warn.say("remove: the pattern '%s' matches no node", name)
			} else if everyResource(g, matched) {
				warn.say("remove: the pattern '%s' matches every resource; ignored", name)
				st.MarkCorrected(enrich.KW201)
				continue
			}
		}
		for _, node := range matched {
			remove(st, node)
		}
	}
}

// removeBack corrects the disconnect section (KW-200): it takes away the link
// from the target too. Which way an arrow is drawn is decided later.
func removeBack(st *enrich.State, source, target string) {
	if st.Corrects(enrich.KW200) && st.RemoveLink(target, source) {
		st.MarkCorrected(enrich.KW200)
	}
}

// DisconnectDrawn is the end of the correction of KW-200: it takes the links in
// the disconnect section out of the finished graph again, in either direction and
// for all copies, as steps after 8 add links of their own.
func DisconnectDrawn(_ context.Context, st *enrich.State, env enrich.Env) error {
	if !st.Corrects(enrich.KW200) || st.Annotations.GetDict("disconnect").Len() == 0 {
		return nil
	}
	resolved, err := ResolveAnnotationNames(st.Annotations, st, env.Rules)
	if err != nil {
		return err
	}
	globs := &patterns{st: st, refused: map[string]bool{}}
	named := func(name string) []string {
		if strings.Contains(name, "*") {
			return globs.nodes(name)
		}
		return slices.DeleteFunc(st.Graph.Keys(), func(n string) bool { return n != name && beforeCopy(n) != name })
	}
	for source, v := range resolved.GetDict("disconnect").All() {
		targets, _ := v.(*graph.List)
		if targets == nil {
			continue
		}
		from := named(source)
		for _, item := range targets.Items {
			target, _ := item.(graph.Str)
			for _, b := range named(string(target)) {
				for _, a := range from {
					for _, pair := range [][2]string{{a, b}, {b, a}} {
						if st.RemoveLink(pair[0], pair[1]) {
							st.MarkCorrected(enrich.KW200)
						}
					}
				}
			}
		}
	}
	return nil
}

// everyResource reports whether nodes are all of a graph, except those that are
// no resources.
func everyResource(g *graph.Graph, nodes []string) bool {
	resources := 0
	for node := range g.All() {
		if !strings.HasPrefix(node, "tv_") {
			resources++
		}
	}
	return resources > 1 && len(nodes) >= resources
}

func didYouMean(name string, known []string) string {
	if suggestion := closestNode(name, known); suggestion != "" {
		return " Did you mean " + suggestion + "?"
	}
	return ""
}

// expandTargets corrects KW-201 for the targets in connect and disconnect: a
// pattern stands for the nodes that it matches, with its label if it has one. A
// target that is no node becomes one, as in the reference, but not in silence.
func expandTargets(st *enrich.State, a *graph.Dict, warn Warn) {
	globs := &patterns{st: st, warn: warn, refused: map[string]bool{}}
	added := map[string]bool{}
	switch add := a.Get("add").(type) {
	case *graph.Dict:
		for _, name := range add.Keys() {
			added[name] = true
		}
	case *graph.List:
		for _, name := range add.Items {
			added[graph.PyStr(name)] = true
		}
	}
	for _, section := range []string{"connect", "disconnect"} {
		for source, v := range a.GetDict(section).All() {
			list, ok := v.(*graph.List)
			if !ok {
				continue
			}
			expanded := graph.NewList()
			for _, item := range list.Items {
				name, _ := item.(graph.Str)
				target := string(name)
				entry, labelled := item.(*graph.Dict)
				if labelled && entry.Len() == 1 {
					target = entry.Keys()[0]
				}
				if !strings.Contains(target, "*") {
					if section == "connect" && target != "" && !st.Graph.Has(target) && !added[target] {
						warn.say("connect: %s is not in the graph and is added to it.%s", target, didYouMean(target, st.Graph.Keys()))
					}
					expanded.Append(item)
					continue
				}
				st.MarkCorrected(enrich.KW201)
				nodes := slices.DeleteFunc(globs.nodes(target), func(n string) bool { return n == source })
				if len(nodes) == 0 && !globs.refused[target] {
					warn.say("%s: the pattern '%s' matches no node", section, target)
				}
				for _, node := range nodes {
					if labelled {
						expanded.Append(dict(node, entry.Get(target)))
					} else {
						expanded.Append(graph.Str(node))
					}
				}
			}
			a.GetDict(section).Set(source, expanded)
		}
	}
}

// remove takes a node out of the graph, and with the correction of KW-147 the
// links to it too.
func remove(st *enrich.State, node string) {
	st.Graph.Delete(node)
	if !st.Corrects(enrich.KW147) {
		return
	}
	for _, links := range st.Graph.All() {
		for links.Remove(node) {
			st.MarkCorrected(enrich.KW147)
		}
	}
}

// labelBack gives the labels on the arrows of a node to the other ends too, where
// the graph has a link the other way: that may be the one that is drawn (KW-200).
func labelBack(st *enrich.State, node string, targets graph.Value) {
	list, _ := targets.(*graph.List)
	if list == nil {
		return
	}
	for _, item := range list.Items {
		d, ok := item.(*graph.Dict)
		if !ok {
			continue
		}
		for target, text := range d.All() {
			if !st.Graph.Get(target).Contains(node) {
				continue
			}
			attributes := childDict(st.Meta, target, "metadata of "+target)
			attributes.Set("edge_labels", joinLabels(st, attributes.Get("edge_labels"), graph.NewList(dict(node, text))))
		}
	}
}

// joinLabels corrects KW-148: the labels of the connect section are added to
// those that the node has, of which one for the same target gives way, and a
// target without a label is none.
func joinLabels(st *enrich.State, before, connect graph.Value) graph.Value {
	labels := graph.NewList()
	labelled := map[string]bool{}
	list, _ := connect.(*graph.List)
	if list == nil {
		return connect
	}
	for _, item := range list.Items {
		if d, ok := item.(*graph.Dict); ok {
			labels.Append(d)
			for target := range d.All() {
				labelled[target] = true
			}
		} else {
			st.MarkCorrected(enrich.KW148)
		}
	}
	kept := graph.NewList()
	if old, ok := before.(*graph.List); ok {
		for _, item := range old.Items {
			if d, ok := item.(*graph.Dict); ok && d.Len() > 0 && !labelled[d.Keys()[0]] {
				kept.Append(d)
				st.MarkCorrected(enrich.KW148)
			}
		}
	}
	kept.Append(labels.Items...)
	return kept
}

// modifyMetadata is modify_metadata: the attributes under add and update, and
// the connect section as edge labels of its source. Values are shared with the
// annotations, as upstream.
//
// Upstream quirk (KW-36): a source with a "*" in connect is looked for literally, star
// included, so labels on a pattern are lost (KW-36). In update the text before
// the "*" may be anywhere in the name, unlike in modifyNodes.
//
// Upstream quirk (KW-148): edge labels replace those the node had, and also hold the
// targets that have no label.
//
// Upstream quirk (KW-149): add may be a list for modifyNodes and MergeAnnotations, but
// here the reference stops with a TypeError; so does this.
func modifyMetadata(st *enrich.State, a *graph.Dict, warn Warn) {
	g, meta := st.Graph, st.Meta
	globs := &patterns{st: st, warn: warn, refused: map[string]bool{}}
	added := a.Get("add")
	if list, ok := added.(*graph.List); ok && st.Corrects(enrich.KW149) {
		// Names without attributes; modifyNodes has added them.
		added = &graph.Dict{}
		for _, node := range list.Items {
			if name, ok := node.(graph.Str); ok && !meta.Has(string(name)) {
				meta.Set(string(name), &graph.Dict{})
			}
		}
		st.MarkCorrected(enrich.KW149)
	}
	for node, attrs := range dictOr(added, "add").All() {
		if !meta.Has(node) {
			meta.Set(node, &graph.Dict{})
		}
		if attrs, ok := attrs.(*graph.Dict); ok {
			for k, v := range attrs.All() {
				dictOf(meta.Get(node), "metadata of "+node).Set(k, v)
			}
		}
	}
	for node, targets := range dictOr(a.Get("connect"), "connect").All() {
		nodes := []string{node}
		if strings.Contains(node, "*") {
			nodes = graph.KeysContaining(&meta.Map, node)
			if st.Corrects(enrich.KW36) {
				nodes = globs.nodes(node)
			}
		}
		for _, n := range nodes {
			attributes := childDict(meta, n, "metadata of "+n)
			if st.Corrects(enrich.KW148) {
				targets = joinLabels(st, attributes.Get("edge_labels"), targets)
			}
			attributes.Set("edge_labels", targets)
			if st.Corrects(enrich.KW200) {
				labelBack(st, n, targets)
			}
		}
	}
	for node, attrs := range dictOr(a.Get("update"), "update").All() {
		var nodes []string
		if prefix, pattern := wildcard(node); pattern {
			nodes = graph.KeysContaining(&meta.Map, prefix)
			if st.Corrects(enrich.KW36) {
				if found := globs.nodes(node); !slices.Equal(found, nodes) {
					st.MarkCorrected(enrich.KW36)
					nodes = found
				}
			}
		} else if meta.Has(node) || g.Has(node) {
			nodes = []string{node}
		}
		if len(nodes) == 0 {
			warn.say("%s", updateNotApplied(node, append(meta.Keys(), g.Keys()...)))
			continue
		}
		attrs, ok := attrs.(*graph.Dict)
		if !ok {
			continue
		}
		for _, n := range nodes {
			for k, v := range attrs.All() {
				childDict(meta, n, "metadata of "+n).Set(k, v)
			}
		}
	}
}
