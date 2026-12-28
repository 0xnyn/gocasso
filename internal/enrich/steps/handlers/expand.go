package handlers

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// numberedCopy is Python's (.+)~(\d+)$, whose $ also matches before a final
// newline.
var numberedCopy = regexp.MustCompile(`(.+)~(\p{Nd}+)\n?\z`)

// ParseDigits is int(s) for a text that matched \d+: digits of any script. It
// returns false for a number that does not fit an int.
func ParseDigits(s string) (int, bool) {
	ascii := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII {
			return r
		}
		// Every script has its ten digits in a row, in order
		for _, span := range unicode.Nd.R16 {
			if r >= rune(span.Lo) && r <= rune(span.Hi) {
				return '0' + (r-rune(span.Lo))%10
			}
		}
		for _, span := range unicode.Nd.R32 {
			if r >= rune(span.Lo) && r <= rune(span.Hi) { //nolint:gosec // G115: code points fit a rune
				return '0' + (r-rune(span.Lo))%10 //nolint:gosec // G115: code points fit a rune
			}
		}
		return r
	}, s)
	n, err := strconv.Atoi(ascii)
	return n, err == nil
}

// SubnetReferences returns an attribute that names subnets as a list: a single
// text becomes a list of one, and anything else, such as the marker for "known
// after apply", an empty list.
func SubnetReferences(v graph.Value) []graph.Value {
	switch v := v.(type) {
	case graph.Str:
		return []graph.Value{v}
	case *graph.List:
		return v.Items
	default:
		return nil
	}
}

// SubnetIDMatches is _subnet_id_matches of resource_handlers_aws, and the same
// test written out in expand_to_numbered_instances: whether the subnet's id
// occurs in the text of any reference.
//
// Upstream quirk (KW-24): an id that is not known yet reads as "", which occurs in
// every text, so such a subnet matches any reference at all (KW-24).
func SubnetIDMatches(st *enrich.State, subnet string, references []graph.Value) bool {
	id, _ := Meta(st, subnet).GetStr("id")
	return slices.ContainsFunc(references, func(ref graph.Value) bool {
		return strings.Contains(graph.PyStr(ref), id)
	})
}

// ExpandToNumberedInstances is expand_to_numbered_instances: a resource whose
// subnetKey attribute matches several subnets is replaced by a copy ~1, ~2...
// in each. The defaults are "subnet_ids", true, true and "aws_subnet".
//
// Upstream quirk (KW-23): at the end, *every* numbered link in every subnet is dropped
// if its number is not the subnet's position among all subnets, whatever
// resource it is of. A resource in only some of the subnets can so end up in
// none (KW-23).
func ExpandToNumberedInstances(st *enrich.State, resourcePattern, subnetKey string,
	skipIfNumbered, inheritConnections bool, parentPattern string,
) {
	resources := st.NodesLike(resourcePattern)
	subnets := st.NodesLike(parentPattern)
	for _, resource := range resources {
		if skipIfNumbered && strings.Contains(resource, "~") {
			continue
		}
		references := SubnetReferences(Meta(st, resource).Get(subnetKey))
		var matching []string
		for _, subnet := range subnets {
			if SubnetIDMatches(st, subnet, references) {
				matching = append(matching, subnet)
			}
		}
		if st.Corrects(enrich.KW24) {
			matching = NamedSubnets(st, resource, subnets, references, matching)
		}
		matching = st.WithoutLeaving(matching)
		st.SortNodes(matching)
		switch {
		case len(matching) > 1:
			expandInto(st, resource, matching, subnets, inheritConnections)
		case len(matching) == 1:
			Links(st, matching[0]).AppendNew(resource)
		}
	}

	subnets = st.NodesLike(parentPattern)
	st.SortNodes(subnets)
	if st.Corrects(enrich.KW23) {
		dealOutCopies(st, subnets)
		return
	}
	for i, subnet := range subnets {
		for _, link := range st.Graph.Get(subnet).Slice() {
			m := numberedCopy.FindStringSubmatch(link)
			if m == nil {
				continue
			}
			if n, ok := ParseDigits(m[2]); !ok || n != i+1 {
				st.RemoveLink(subnet, link)
			}
		}
	}
}

// dealOutCopies corrects the end of [ExpandToNumberedInstances] (KW-23): only
// the copies of a resource that are in several subnets at once are dealt out,
// over just those subnets, and each copy stays in one at least.
func dealOutCopies(st *enrich.State, subnets []string) {
	holders := &graph.Map[*graph.Names]{} // of each numbered copy
	families := &graph.Map[*graph.Names]{}
	for i, subnet := range subnets {
		for _, link := range st.Graph.Get(subnet).All() {
			m := numberedCopy.FindStringSubmatch(link)
			if m == nil {
				continue
			}
			holders.SetDefault(link, graph.NewNames()).AppendNew(subnet)
			families.SetDefault(m[1], graph.NewNames()).AppendNew(link)
			if n, ok := ParseDigits(m[2]); !ok || n != i+1 {
				st.MarkCorrected(enrich.KW23) // the reference drops this link
			}
		}
	}
	for _, copies := range families.All() {
		var among []string
		shared := false
		for _, c := range copies.All() {
			shared = shared || holders.Get(c).Len() > 1
			for _, subnet := range holders.Get(c).All() {
				if !slices.Contains(among, subnet) {
					among = append(among, subnet)
				}
			}
		}
		if !shared {
			continue
		}
		st.SortNodes(among)
		ordered := copies.Slice()
		st.SortNodes(ordered)
		for i, c := range ordered {
			own := among[i%len(among)]
			if held := holders.Get(c); held.Len() < 2 {
				continue
			} else if !held.Contains(own) {
				own = held.At(0)
			}
			for _, subnet := range holders.Get(c).All() {
				if subnet != own {
					st.RemoveLink(subnet, c)
				}
			}
		}
	}
}

// NamedSubnets corrects what [SubnetIDMatches] finds (KW-24): the subnets that a
// resource's references name, by id if that is known, or by address. A
// reference to a subnet group stands for the subnets of the group. A subnet
// whose id is not known matches nothing by its id. faithful is what the
// reference finds, to record a difference.
func NamedSubnets(st *enrich.State, resource string, subnets []string, references []graph.Value, faithful []string) []string {
	texts := subnetTexts(st, resource, references)
	named := map[string]bool{}
	for _, subnet := range subnets {
		id, _ := Meta(st, subnet).GetStr("id")
		if planned, _ := st.OriginalMeta.GetDict(subnet).GetStr("id"); id == "" {
			id = planned
		}
		named[subnet] = slices.ContainsFunc(texts, func(text string) bool { return ContainsWord(text, id) })
	}
	scope := graph.ModuleAddress(resource)
	for _, text := range texts {
		for _, ref := range graph.References(text) {
			var same, near []string
			for _, subnet := range subnets {
				a, err := graph.ParseAddress(subnet)
				if err != nil || a.Type != ref.Type || a.Name != ref.Name ||
					ref.Key.Kind != graph.NoKey && ref.Key.String() != a.Key.String() ||
					len(ref.Module) > 0 && ref.ModulePath() != a.ModulePath() &&
						ref.ModulePath() != graph.RemoveBracketsAndNumbers(a.ModulePath()) {
					continue
				}
				same = append(same, subnet)
				if a.ModulePath() == scope {
					near = append(near, subnet)
				}
			}
			if len(near) > 0 && len(ref.Module) == 0 {
				same = near
			}
			for _, subnet := range same {
				named[subnet] = true
			}
		}
	}
	found := slices.DeleteFunc(slices.Clone(subnets), func(s string) bool { return !named[s] })
	if !slices.Equal(found, faithful) {
		st.MarkCorrected(enrich.KW24)
	}
	return found
}

// subnetTexts returns the references as texts, with those to a subnet group
// replaced by the group's own.
func subnetTexts(st *enrich.State, resource string, references []graph.Value) []string {
	var texts []string
	for _, reference := range references {
		text := graph.PyStr(reference)
		group := ""
		for node := range st.Meta.All() {
			if node == resource || !strings.Contains(graph.TypeOf(node), "_subnet_group") {
				continue
			}
			name, _ := st.OriginalMeta.GetDict(node).GetStr("name")
			byAddress := slices.ContainsFunc(graph.References(text), func(r graph.Reference) bool {
				a, err := graph.ParseAddress(node)
				return err == nil && r.Type == a.Type && r.Name == a.Name &&
					(len(r.Module) == 0 || r.ModulePath() == a.ModulePath())
			})
			if byAddress || name != "" && name == text {
				group = node
				if byAddress && graph.ModuleAddress(node) == graph.ModuleAddress(resource) {
					break
				}
			}
		}
		if group == "" {
			texts = append(texts, text)
			continue
		}
		for _, view := range []*graph.Dict{st.Meta, st.OriginalMeta} {
			if ids := view.GetDict(group).Get("subnet_ids"); ids != nil {
				texts = append(texts, graph.PyStr(ids))
			}
		}
	}
	return texts
}

// ContainsWord reports whether an id or name occurs in a text as a whole, and not
// as part of a longer one.
func ContainsWord(text, id string) bool {
	if id == "" {
		return false
	}
	inWord := func(r rune) bool { return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; ; {
		i := strings.Index(text[at:], id)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(text[:at+i])
		after, _ := utf8.DecodeRuneInString(text[at+i+len(id):])
		if !inWord(before) && !inWord(after) {
			return true
		}
		at += i + len(id)
	}
}

func expandInto(st *enrich.State, resource string, matching, subnets []string, inheritConnections bool) {
	var copies []string
	for i, subnet := range matching {
		numbered := fmt.Sprintf("%s~%d", resource, i+1)
		copies = append(copies, numbered)
		links := graph.NewNames()
		if inheritConnections {
			links = st.Graph.Get(resource).Clone()
		}
		st.Graph.Set(numbered, links)
		SetMeta(st, numbered, CopyMeta(st, resource))
		Links(st, subnet).AppendNew(numbered)
		st.RemoveLink(subnet, resource)
	}
	// What else points at the resource now points at every copy. Copies made
	// only for the eye are matched to their callers later, per subnet.
	if inheritConnections {
		for node, targets := range st.Graph.All() {
			at := targets.Index(resource)
			if at < 0 || slices.Contains(subnets, node) {
				continue
			}
			links := targets.Slice()
			missing := slices.DeleteFunc(slices.Clone(copies), targets.Contains)
			targets.Replace(slices.Replace(links, at, at+1, missing...))
		}
	}
	st.DeleteNode(resource, false, true)
}

// ExpandSharedChildren is expand_shared_children: a child that several parents
// list is replaced by a copy ~1, ~2... for each. What else points at the child
// then points at the first copy. By default skipIfNumbered is true.
func ExpandSharedChildren(st *enrich.State, parentPattern, childPattern string, skipIfNumbered bool) {
	parents := st.NodesLike(parentPattern)
	children := st.NodesLike(childPattern)
	for _, child := range children {
		if skipIfNumbered && strings.Contains(child, "~") {
			continue
		}
		var owners []string
		for _, p := range parents {
			if st.Graph.Get(p).Contains(child) {
				owners = append(owners, p)
			}
		}
		st.SortNodes(owners)
		if len(owners) < 2 {
			continue
		}
		for i, owner := range owners {
			clone := fmt.Sprintf("%s~%d", child, i+1)
			st.Graph.Set(clone, st.Graph.Get(child).Clone())
			for _, view := range []*graph.Dict{st.Meta, st.OriginalMeta} {
				if source := view.Get(child); source != nil {
					view.Set(clone, graph.DeepCopy(source))
				}
			}
			st.RemoveLink(owner, child)
			Links(st, owner).AppendNew(clone)
		}
		for _, referrer := range graph.ListOfParents(st.Graph, child, true) {
			st.RemoveLink(referrer, child)
			Links(st, referrer).AppendNew(child + "~1")
		}
		st.DeleteNode(child, false, true)
	}
}
