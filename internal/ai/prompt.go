package ai

import (
	_ "embed" // for the prompt
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/rules"
)

// promptTemplate is ANNOTATION_PROMPT, unchanged.
//
//go:embed prompt.txt
var promptTemplate string

// NewPrompt returns the whole text that is sent to a model about the finished
// graph of st: the names of all nodes and links, the actors it may add, and
// what the project says about itself. sourceDir is the folder with the README,
// or "". Secrets that Terraform marks, or that look like some, are taken out of
// the README, comments and tags; names are sent as they are, as the reply has
// to use them. For a state of strict mode there are only the names that it has:
// no README, comments or tags.
func NewPrompt(st *enrich.State, sourceDir string) (string, error) {
	return newPrompt(st, sourceDir, false)
}

// newPrompt with compat makes the same text as the reference, byte for byte.
// Only the tests ask for it.
func newPrompt(st *enrich.State, sourceDir string, compat bool) (string, error) {
	scope, err := newScope(st)
	if err != nil {
		return "", err
	}
	actors := scope.actors
	if compat {
		actors = impliedActors(scope.rules)
	}
	nodes := st.Graph.Keys()
	slices.Sort(nodes)
	var edges []string
	for _, node := range nodes {
		for _, target := range st.Graph.Get(node).All() {
			edges = append(edges, node+" -> "+target)
		}
	}
	if len(edges) == 0 {
		edges = []string{"(graph has no edges)"}
	}
	text := promptTemplate
	for _, part := range [][2]string{
		{"{inventory}", strings.Join(nodes, "\n")},
		{"{edges}", strings.Join(edges, "\n")},
		{"{actors}", actorsBlock(actors)},
		{"{context}", contextBlock(st, sourceDir, overlay.NewRedactor(st, compat), compat)},
	} {
		text = strings.ReplaceAll(text, part[0], part[1])
	}
	return text, nil
}

// actorsBlock is _build_actors_block without the search for the actors.
func actorsBlock(actors []string) string {
	if len(actors) == 0 {
		return "(no external actor identifiers defined for this provider)"
	}
	var lines []string
	for _, actor := range actors {
		description := strings.ReplaceAll(actor[strings.LastIndexByte(actor, '.')+1:], "_", " ")
		padding := strings.Repeat(" ", max(0, 45-utf8.RuneCountInString(actor)))
		lines = append(lines, "  "+actor+padding+" - "+description)
	}
	return strings.Join(lines, "\n")
}

// impliedActors returns the tv_ nodes that the provider's AUTO_ANNOTATIONS link
// to, sorted.
func impliedActors(p *rules.Provider) []string {
	var actors []string
	for _, rule := range p.Tables.AutoAnnotations {
		for _, link := range rule.Link {
			if strings.HasPrefix(link, "tv_") {
				actors = append(actors, link)
			}
		}
	}
	slices.Sort(actors)
	return slices.Compact(actors)
}

// scope is what a suggestion may refer to.
type scope struct {
	graph *graph.Graph
	rules *rules.Provider
	// actors are the nodes that may be added.
	actors []string
}

func newScope(st *enrich.State) (*scope, error) {
	if st == nil || st.Graph.Len() == 0 {
		return nil, ErrEmptyGraph
	}
	provider := st.Provider()
	if provider == "" { // a graph file
		p, err := graph.ProviderOfGraph(st.Graph)
		if err != nil {
			return nil, fmt.Errorf("AI suggestions: %w", err)
		}
		provider = string(p)
	}
	p, err := rules.Lookup(provider)
	if err != nil {
		return nil, fmt.Errorf("AI suggestions: %w", err)
	}
	table, err := icons.For(provider)
	if err != nil {
		return nil, fmt.Errorf("AI suggestions: %w", err)
	}
	s := &scope{graph: st.Graph, rules: p}
	for _, actor := range impliedActors(p) {
		if st.Graph.Has(actor) {
			continue // nothing to add
		}
		// Without an icon it is drawn as an empty box: tv_azure_users, a
		// misspelling, and tv_gcp_internet. And the links of a box,
		// such as tv_aws_onprem, are its content: an arrow from it would move
		// the resource out of its network and into the box.
		if _, ok := table.IconPath(graph.TypeOf(actor)); ok && !s.isBox(actor) {
			s.actors = append(s.actors, actor)
		}
	}
	return s, nil
}

// isBox reports whether a node is drawn around the nodes it links to.
func (s *scope) isBox(node string) bool {
	t := graph.TypeOf(node)
	return slices.Contains(s.rules.Tables.GroupNodes, t) || slices.Contains(s.rules.Tables.LogicalGroupNodes, t)
}
