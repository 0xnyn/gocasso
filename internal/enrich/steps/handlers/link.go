package handlers

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// sortedKeys returns the nodes whose name contains the pattern, sorted.
func sortedKeys(st *enrich.State, pattern string) []string {
	found := st.NodesLike(pattern)
	slices.Sort(found)
	return found
}

// LinkViaSharedChild is link_via_shared_child: where target -> node -> source,
// it links source -> target. With removeIntermediate, the default, it removes
// node -> source and every link to target except from boxes.
//
// Upstream quirk (KW-144): which types are boxes comes from the AWS tables, whatever the
// provider.
func LinkViaSharedChild(st *enrich.State, sourcePattern, targetPattern string, removeIntermediate bool) {
	var boxes []string
	if removeIntermediate {
		aws, err := rules.Lookup("aws")
		if err != nil {
			Raise("%v", err)
		}
		boxes = aws.Tables.GroupNodes
	}
	sources, targets := sortedKeys(st, sourcePattern), sortedKeys(st, targetPattern)
	for _, node := range sortedKeys(st, "") {
		for _, source := range sources {
			if !st.Graph.Get(node).Contains(source) {
				continue
			}
			for _, target := range targets {
				if !st.Graph.Get(target).Contains(node) {
					continue
				}
				Links(st, source).AppendNew(target)
				if !removeIntermediate {
					continue
				}
				st.RemoveLink(node, source)
				for _, parent := range st.Parents(target, enrich.KW10) {
					if !slices.Contains(boxes, graph.TypeOf(parent)) {
						st.RemoveLink(parent, target)
					}
				}
			}
		}
	}
}

// LinkViaCommonConnection is link_via_common_connection: where source and target
// both point at a node, it links source -> target. With removeSharedConnection,
// by default false, it removes source -> node.
func LinkViaCommonConnection(st *enrich.State, sourcePattern, targetPattern string, removeSharedConnection bool) {
	sources, targets := sortedKeys(st, sourcePattern), sortedKeys(st, targetPattern)
	for _, source := range sources {
		// The links from before any change: a node that a first target shares is
		// also found for the next, though the link to it is gone by then
		before := map[string]bool{}
		for _, link := range st.Graph.Get(source).All() {
			before[link] = true
		}
		for _, target := range targets {
			if source == target {
				continue
			}
			shared := graph.NewNames()
			for _, link := range st.Graph.Get(target).All() {
				if before[link] {
					shared.AppendNew(link)
				}
			}
			if shared.Len() == 0 {
				continue
			}
			Links(st, source).AppendNew(target)
			if removeSharedConnection {
				for _, link := range shared.All() {
					st.RemoveLink(source, link)
				}
			}
		}
	}
}

// LinkByMetadataPattern is link_by_metadata_pattern: it links a source to a
// target if the text of an attribute contains a pattern.
//
// Upstream quirk (KW-145): the target is a literal name, which need not be a node. Most
// configured ones are bare types such as "aws_sns_topic" and never are.
func LinkByMetadataPattern(st *enrich.State, sourcePattern, targetResource, metadataKey, metadataValuePattern string) {
	for _, source := range sortedKeys(st, sourcePattern) {
		text := ""
		if v, ok := Meta(st, source).Lookup(metadataKey); ok {
			text = graph.PyStr(v)
		}
		if strings.Contains(text, metadataValuePattern) {
			if st.Corrects(enrich.KW145) && !st.Graph.Has(targetResource) {
				st.MarkCorrected(enrich.KW145)
				continue
			}
			if st.Corrects(enrich.KW05) && !st.Graph.Has(targetResource) {
				continue // the name of a merged node, which there is none of
			}
			st.Graph.Get(source).AppendNew(targetResource)
		}
	}
}

// CreateTransitiveLinks is create_transitive_links: where source -> intermediate
// -> target, it links source -> target. With removeIntermediate, the default, it
// deletes the intermediate node.
//
// Upstream quirk (KW-145): the intermediate node is deleted after its first target, so
// its other targets, and other sources, are not linked. Links to it from other
// nodes than the source stay, pointing at nothing.
func CreateTransitiveLinks(st *enrich.State, sourcePattern, intermediatePattern, targetPattern string, removeIntermediate bool) {
	sources, intermediates := sortedKeys(st, sourcePattern), sortedKeys(st, intermediatePattern)
	targets := sortedKeys(st, targetPattern)
	var bridged []string // to be deleted once all sources are linked, for KW-145
	defer func() {
		for _, node := range bridged {
			if st.Graph.Has(node) {
				st.DeleteNode(node, true, true)
			}
		}
	}()
	for _, source := range sources {
		for _, intermediate := range intermediates {
			if !st.Graph.Get(source).Contains(intermediate) {
				continue
			}
			linked := 0
			for _, target := range targets {
				if target == source || !st.Graph.Get(intermediate).Contains(target) {
					continue
				}
				Links(st, source).AppendNew(target)
				if removeIntermediate && st.Corrects(enrich.KW145) {
					if linked++; linked == 1 && !slices.Contains(bridged, intermediate) {
						bridged = append(bridged, intermediate)
					} else {
						st.MarkCorrected(enrich.KW145)
					}
				} else if removeIntermediate {
					st.RemoveLink(source, intermediate)
					st.DeleteNode(intermediate, false, true)
				}
			}
		}
	}
}

// LinkPeersViaIntermediary is link_peers_via_intermediary: where an intermediary
// points at sources and at targets, it links every source to every target. With
// removeIntermediary, the default, the intermediary is then deleted.
//
// Upstream quirk (KW-143): a source that is not a node becomes one.
func LinkPeersViaIntermediary(st *enrich.State, intermediaryPattern, sourcePattern, targetPattern string, removeIntermediary bool) {
	for _, intermediary := range sortedKeys(st, intermediaryPattern) {
		links := st.Graph.Get(intermediary).Slice()
		sources := st.Like(links, sourcePattern)
		targets := st.Like(links, targetPattern)
		if len(sources) == 0 || len(targets) == 0 {
			continue
		}
		for _, source := range sources {
			if !st.Graph.Has(source) {
				if st.Corrects(enrich.KW143) {
					st.MarkCorrected(enrich.KW143)
					continue
				}
				st.Graph.SetLinks(source)
			}
			st.Graph.Get(source).AppendNew(targets...)
		}
		if removeIntermediary {
			st.DeleteNode(intermediary, true, true)
		}
	}
}

// BidirectionalLink is bidirectional_link: it links every source to every
// target. With cleanupReverse, by default false, it removes one link from the
// target to the source.
//
// Upstream quirk (KW-145): despite the name the links go one way, and they are made
// between all pairs, related or not.
func BidirectionalLink(st *enrich.State, sourcePattern, targetPattern string, cleanupReverse bool) {
	sources := st.NodesLike(sourcePattern)
	targets := st.NodesLike(targetPattern)
	for _, source := range sources {
		for _, target := range targets {
			if st.Unrelated(source, target, enrich.KW119) {
				continue
			}
			st.Graph.Get(source).AppendNew(target)
			if cleanupReverse {
				st.RemoveLink(target, source)
			}
		}
	}
}
