package relations

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// ReverseRelations is reverse_relations: it turns links round that leave a type
// of FORCED_DEST or enter one of FORCED_ORIGIN.
//
// Upstream quirks (KW-03, KW-04):
//   - This inverts the meaning of some links (KW-03).
//   - A link can be turned twice (KW-04). The links of a node are read when its
//     turn comes, so those it was given before are seen, but only if it had
//     other links: an empty list is replaced by a new one, and the loop still
//     holds the old.
//   - A turned link can point from a node that did not exist, which it creates.
func ReverseRelations(_ context.Context, st *enrich.State, env enrich.Env) error {
	tables := &env.Rules.Tables
	annotated := annotationText(tables.AutoAnnotations)
	turn := func(from, to string) {
		links := st.Graph.Get(to)
		if links.Len() == 0 {
			links = graph.NewNames()
			st.Graph.Set(to, links)
		}
		links.AppendNew(from)
		st.RemoveLink(from, to)
	}
	nodes := st.Graph.CloneShallow()
	once := st.Corrects(enrich.KW04)
	if once {
		// Each link is looked at once, as it was before any was turned.
		nodes = st.Graph.Clone()
	}
	for node, links := range nodes.All() {
		name := graph.NoModuleName(node)
		kind, _, _ := strings.Cut(name, ".")
		if slices.Contains(tables.GroupNodes, kind) { // its links are its content
			continue
		}
		isDest := indexOfPrefix(tables.ForcedDest, name) >= 0
		// Upstream quirk (KW-93): a type is exempt if it occurs anywhere in the text of
		// the automatic annotations: as the start of a longer type, or as one
		// that an annotation links to, and not only as the annotated type.
		exempt := strings.Contains(annotated, kind) || strings.HasPrefix(name, "tv_")
		byText := exempt
		if st.Corrects(enrich.KW93) {
			exempt = strings.HasPrefix(name, "tv_") || annotatesType(tables.AutoAnnotations, kind)
		}
		rank := indexOfPrefix(tables.ForcedOrigin, name)
		if once && !slices.Equal(links.Slice(), st.Graph.Get(node).Slice()) {
			st.MarkCorrected(enrich.KW04)
		}
		for _, target := range links.Slice() {
			if isDest {
				turn(node, target)
			}
			// Between two origins, the one earlier in the list wins.
			targetRank := indexOfPrefix(tables.ForcedOrigin, graph.NoModuleName(target))
			toOrigin := targetRank >= 0 && (rank < 0 || targetRank > rank)
			if toOrigin && exempt != byText {
				st.MarkCorrected(enrich.KW93)
			}
			if toOrigin && !exempt {
				turn(node, target)
			}
		}
	}
	return nil
}

// annotatesType reports whether an automatic annotation that does not follow
// FORCED_ORIGIN is about a type.
func annotatesType(rules []model.AutoAnnotation, kind string) bool {
	return slices.ContainsFunc(rules, func(r model.AutoAnnotation) bool {
		return !r.FollowForcedOrigin && graph.TypeMatches(kind, r.Prefix)
	})
}

// indexOfPrefix returns the position of the first prefix that name has, or -1.
func indexOfPrefix(prefixes []string, name string) int {
	return slices.IndexFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// annotationText is str() of the reference's AUTO_ANNOTATIONS, without the
// entries that follow FORCED_ORIGIN.
func annotationText(rules []model.AutoAnnotation) string {
	list := graph.NewList()
	for _, r := range rules {
		if r.FollowForcedOrigin {
			continue
		}
		rule, entry := &graph.Dict{}, &graph.Dict{}
		rule.Set("link", graph.NewStrList(r.Link...))
		if r.Delete != nil {
			rule.Set("delete", graph.NewStrList(r.Delete...))
		}
		rule.Set("arrow", graph.Str(r.Arrow))
		entry.Set(r.Prefix, rule)
		list.Append(entry)
	}
	return graph.PyStr(list)
}

// FindBidirectionalLinks is find_bidirectional_links: it records the pairs of
// nodes that link each other, and those with a node whose links always go both
// ways, such as the internet.
func FindBidirectionalLinks(_ context.Context, st *enrich.State, env enrich.Env) error {
	twoWay := func(node string) bool {
		return indexOfPrefix(env.Rules.Tables.BidirectionalNodes, graph.NoModuleName(node)) >= 0
	}
	if st.Corrects(enrich.KW01) {
		dropBaseLinks(st, env, twoWay)
	}
	pairs := graph.MutualPairs(st.Graph)
	for a, links := range st.Graph.All() {
		for _, b := range links.All() {
			if twoWay(a) || twoWay(b) {
				pairs.Add(graph.NewSet(graph.Str(a), graph.Str(b)))
			}
		}
	}
	st.BidirectionalEdges = pairs
	return nil
}

// dropBaseLinks corrects KW-01 and with it KW-02: of two nodes that link each
// other only because the base graph has the link one way and add_relations found
// the reference the other way, only the reference stays. So the arrow goes from
// what depends to what it depends on.
//
// What a box holds stays in it, and only the link from inside to the box goes. A
// link that an automatic annotation asks for keeps its direction too, such as
// that of a function to its log group.
//
// Links stay as they are if both nodes refer to each other, if the user drew
// both, or one against the dependency, and at nodes that are always linked both ways.
//
// This is done here and not in add_relations because the steps in between look
// for links in one direction or the other.
func dropBaseLinks(st *enrich.State, env enrich.Env, twoWay func(string) bool) {
	origins := newOrigins(st)
	connected := st.Annotations.GetDict("connect")
	// drawn reports whether the user drew an arrow, by the names without copy
	// numbers. An entry with a label only says something about the arrow there is.
	drawn := func(a, b string) (plain, labelled bool) {
		targets := connected.GetList(a)
		if targets == nil {
			targets = connected.GetList(beforeCopy(a))
		}
		if targets == nil {
			return false, false
		}
		for _, v := range targets.Items {
			if d, ok := v.(*graph.Dict); ok {
				labelled = labelled || d.Has(b) || d.Has(beforeCopy(b))
			} else {
				plain = plain || v == graph.Str(b) || v == graph.Str(beforeCopy(b))
			}
		}
		return plain, labelled
	}
	for _, pair := range graph.FindCircularRefs(st.Graph) {
		a, b := pair[0], pair[1]
		if a == b || twoWay(a) || twoWay(b) {
			continue
		}
		forward, back := origins.refers(a, b), origins.refers(b, a)
		plainForward, labelForward := drawn(a, b)
		plainBack, labelBack := drawn(b, a)
		switch {
		case (plainForward || labelForward) && (plainBack || labelBack):
			continue // both are the user's
		case plainForward && back && !forward, plainBack && forward && !back:
			continue // one is the user's, and the other the dependency
		case !forward && !back:
			// Only one was in the plan, and the user's is in the other direction, or
			// a label in its own.
			forward, back = plainForward || labelForward, plainBack || labelBack
		}
		if boxA, boxB := isBox(env, a), isBox(env, b); boxA || boxB {
			if boxA && boxB || !forward && !back {
				continue
			}
			forward, back = boxA, boxB
		} else if forward != back {
			if annotated(env, a, b) {
				forward, back = true, false
			} else if annotated(env, b, a) {
				forward, back = false, true
			}
		}
		switch {
		case forward && !back:
			st.RemoveLink(b, a)
		case back && !forward:
			st.RemoveLink(a, b)
		default:
			continue
		}
		st.MarkCorrected(enrich.KW01)
	}
}

func isBox(env enrich.Env, node string) bool {
	return slices.Contains(env.Rules.Tables.GroupNodes, graph.TypeOf(node))
}

// annotated reports whether an automatic annotation draws a link from one node
// to another.
func annotated(env enrich.Env, from, to string) bool {
	is := func(node, link string) bool {
		if kind, ok := strings.CutSuffix(link, ".*"); ok {
			return graph.TypeOf(node) == kind
		}
		return beforeCopy(node) == link
	}
	return slices.ContainsFunc(env.Rules.Tables.AutoAnnotations, func(r model.AutoAnnotation) bool {
		source, target := from, to
		if r.Arrow != model.ArrowForward {
			source, target = to, from
		}
		return strings.HasPrefix(graph.NoModuleName(source), r.Prefix) &&
			slices.ContainsFunc(r.Link, func(l string) bool { return is(target, l) })
	})
}

// origins finds the resources behind a node after consolidation, variants and
// numbering.
type origins struct {
	st       *enrich.State
	resource map[string][]string // by the drawn name without copy number
	// instances has the nodes with references, by type and name.
	instances map[string][]string
}

func newOrigins(st *enrich.State) *origins {
	o := &origins{st: st, resource: map[string][]string{}, instances: map[string][]string{}}
	for node := range st.References() {
		if a, err := graph.ParseAddress(node); err == nil {
			o.instances[a.Type+"."+a.Name] = append(o.instances[a.Type+"."+a.Name], node)
		}
	}
	for node := range st.GraphWithRelations.All() {
		base := beforeCopy(node)
		o.add(base, node)
		o.add(graph.WithoutOwnIndex(node), node)
		for _, name := range []string{node, base} {
			if merged, ok := st.ConsolidatedInto.GetStr(name); ok {
				o.add(merged, node)
			}
		}
	}
	return o
}

func (o *origins) add(name, node string) {
	if !slices.Contains(o.resource[name], node) {
		o.resource[name] = append(o.resource[name], node)
	}
}

// of returns the resources behind a node. A variant, such as aws_fargate.ecs,
// has those of the node it was, aws_ecs_service.ecs.
func (o *origins) of(node string) []string {
	base := beforeCopy(node)
	if found := o.resource[base]; len(found) > 0 {
		return found
	}
	a, err := graph.ParseAddress(base)
	if err != nil {
		return nil
	}
	provider, err := rules.Lookup(o.st.Provider())
	if err != nil {
		return nil
	}
	// A database can have been an instance or a cluster.
	for _, v := range provider.Tables.NodeVariants {
		for _, c := range v.Choices {
			if c.Type != a.Type {
				continue
			}
			was := a
			was.Type = v.Type
			if v.Type == "aws_rds" { // the start of a type
				was.Type = "aws_rds_cluster"
			}
			if found := o.resource[was.String()]; len(found) > 0 {
				return found
			}
		}
	}
	return nil
}

// refers reports whether add_relations found a reference from a resource behind
// a to one behind b: a link that the base graph does not have.
func (o *origins) refers(a, b string) bool {
	targets := o.of(b)
	return slices.ContainsFunc(o.of(a), func(from string) bool {
		found, base := o.st.GraphWithRelations.Get(from), o.st.OriginalGraph.Get(from)
		return slices.ContainsFunc(targets, func(to string) bool { return found.Contains(to) && !base.Contains(to) })
	})
}

// DrawDependencies is the correction of KW-03; without it it does nothing. An
// arrow goes from what depends to what it depends on, as the source says,
// whatever the types are. It runs once the provider's code has finished, which
// looks for links in the reference's directions.
//
// There are two exceptions. An automatic annotation has its own direction, and so
// does a load balancer: its arrow goes to what it sends requests to, although
// that is what refers to the balancer's target group.
//
// Boxes and links that do not come from a dependency stay as they are.
func DrawDependencies(ctx context.Context, st *enrich.State, env enrich.Env) error {
	if !st.Corrects(enrich.KW03) {
		return nil
	}
	origins := newOrigins(st)
	reverse := env.Rules.Tables.ReverseArrowList
	isBalancer := func(node string) bool {
		return slices.Contains([]string{"aws_lb", "aws_alb", "aws_nlb", "aws_gwlb", "azurerm_lb", "azurerm_application_gateway"},
			graph.TypeOf(node))
	}
	for from, links := range st.Graph.Clone().All() {
		for _, to := range links.All() {
			if from == to || isBox(env, from) || isBox(env, to) || annotated(env, from, to) || isBalancer(from) {
				continue
			}
			if !annotated(env, to, from) && !origins.dependsThrough(to, from, reverse) &&
				(!origins.depends(to, from, reverse) || origins.depends(from, to, reverse)) {
				continue
			}
			target := st.Graph.Get(to)
			if target == nil {
				continue // a link to nothing cannot be turned round
			}
			st.RemoveLink(from, to)
			target.AppendNew(from)
			st.MarkCorrected(enrich.KW03)
		}
	}
	return FindBidirectionalLinks(ctx, st, env)
}

// dependsThrough reports whether a resource behind a refers to something that
// refers to one behind b, such as a machine to an instance profile and that to a
// role, where nothing else says which of the two depends on the other.
func (o *origins) dependsThrough(a, b string, reverse []string) bool {
	if o.depends(a, b, reverse) || o.depends(b, a, reverse) {
		return false
	}
	refs := o.st.References()
	leads := func(from, to string) bool {
		targets := o.of(to)
		return slices.ContainsFunc(o.of(from), func(x string) bool {
			return slices.ContainsFunc(refs[x], func(r enrich.TypedReference) bool {
				for _, middle := range o.instances[r.Type+"."+r.Name] {
					if middle != x && refersTo(r, middle) && slices.ContainsFunc(refs[middle], func(f enrich.TypedReference) bool {
						return slices.ContainsFunc(targets, func(y string) bool { return refersTo(f, y) })
					}) {
						return true
					}
				}
				return false
			})
		})
	}
	return leads(a, b) && !leads(b, a)
}

// depends reports whether a resource behind a depends on one behind b. The base
// graph has the link from b to a then, and add_relations adds that from a to b,
// both unless b is of a type in the list of reversed arrows, for which it is the
// other way round.
func (o *origins) depends(a, b string, reverse []string) bool {
	inBase := func(node string) bool {
		kind, _, _ := strings.Cut(node, ".")
		return slices.ContainsFunc(reverse, func(r string) bool { return strings.HasPrefix(kind, r) })
	}
	inScan := func(node string) bool {
		return slices.ContainsFunc(reverse, func(r string) bool { return strings.Contains(node, r) })
	}
	base := func(x, y string) bool { return o.st.OriginalGraph.Get(x).Contains(y) }
	added := func(x, y string) bool { return o.st.GraphWithRelations.Get(x).Contains(y) && !base(x, y) }
	// The references say it themselves (KW-197).
	cites := func(x, y string) bool {
		return slices.ContainsFunc(o.st.References()[x], func(r enrich.TypedReference) bool { return refersTo(r, y) })
	}
	behindB := o.of(b)
	return slices.ContainsFunc(o.of(a), func(x string) bool {
		return slices.ContainsFunc(behindB, func(y string) bool {
			return cites(x, y) || !cites(y, x) && (base(y, x) && !inBase(y) || base(x, y) && inBase(x) ||
				added(x, y) && !inScan(x) || added(y, x) && inScan(y))
		})
	})
}
