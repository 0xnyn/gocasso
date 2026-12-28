package build

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/relations"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// ModuleHint is the reference's advice for a source that plans nothing. Many
// repositories hold a reusable module at their root, which has nothing to
// create, or lacks variables, until something calls it.
const ModuleHint = "If the source is a reusable module, draw a folder that uses it instead, " +
	"such as examples/ or an environment folder; for a Git repository, add " +
	"//<folder> to the URL, e.g. https://github.com/org/repo//examples."

var (
	// ErrNoResources means that the plan creates nothing.
	ErrNoResources = errors.New("found no resources to create")
	// ErrNoCloudResources means that the plan has no resource of a supported
	// provider.
	ErrNoCloudResources = errors.New("No AWS, Azure or Google resources will be created with current plan.") //nolint:revive,staticcheck // the reference's text, shown to the user as it is
)

// NodeError means that a resource of the plan is not in Terraform's graph, so
// the two are not of the same configuration.
type NodeError struct {
	Node       string
	Normalized string   // the last form that was looked for
	Entries    int      // size of the graph
	Near       []string // similar names in it, at most five
}

func (e *NodeError) Error() string {
	near := "(no near matches)"
	if len(e.Near) > 0 {
		near = strings.Join(e.Near, "\n  ")
	}
	return fmt.Sprintf("Cannot map node %s to graph connections.\n  Normalized form tried: %s\n"+
		"  gvid_table has %d entries; nearest matches:\n  %s", e.Node, e.Normalized, e.Entries, near)
}

// Input is what the base graph is made from. Plan is changed: the reference
// completes the attributes in place.
type Input struct {
	// Plan is the output of "terraform show -json", Graph that of "terraform
	// graph" after dot.Read.
	Plan, Graph *graph.Dict
	// CodePath is the source folder or URL, or a list of them.
	CodePath graph.Value
	// WorkDir is the user's current directory, recorded only.
	WorkDir string
	// InitDir is the TF_DATA_DIR of the run, or "" if there was none.
	InitDir string
	// MockCreds says whether the plan was made with placeholder credentials;
	// nil if it was not made by us.
	MockCreds *bool
	// Terragrunt is set if the plan was made by Terragrunt.
	Terragrunt bool
	// Engine is the binary to name in messages. The default is terraform.
	Engine string
	// Corrections are the mistakes of the reference to correct; see
	// [enrich.Options].
	Corrections enrich.Corrections
}

// New is make_tf_data, with what its callers put in tfdata before it. If the
// plan creates nothing it returns the state so far and an error that is
// [ErrNoResources].
func New(in Input) (*enrich.State, error) {
	st := &enrich.State{Plan: in.Plan, CodePath: slashPaths(in.CodePath), Extras: &graph.Dict{}}
	st.UseCorrections(in.Corrections)
	st.Extras.Set("workdir", graph.Str(in.WorkDir))
	if in.InitDir != "" {
		st.Extras.Set("terraform_init_dir", graph.Str(in.InitDir))
	}
	if in.MockCreds != nil {
		st.Extras.Set("mockcreds", graph.Bool(*in.MockCreds))
	}
	if in.Terragrunt {
		st.Extras.Set("is_terragrunt", graph.Bool(true))
	}
	changes := in.Plan.GetList("resource_changes")
	if changes == nil || len(changes.Items) == 0 {
		engine := in.Engine
		if engine == "" {
			engine = "terraform"
		}
		return st, fmt.Errorf("'%s plan' %w. %s", engine, ErrNoResources, ModuleHint)
	}
	st.PlannedResources = changes
	st.TFGraph = in.Graph
	return st, nil
}

// slashPaths is [graph.SlashPath] for a path or a list of them.
func slashPaths(v graph.Value) graph.Value {
	switch v := v.(type) {
	case graph.Str:
		return graph.Str(graph.SlashPath(string(v)))
	case *graph.List:
		out := graph.NewList()
		for _, item := range v.Items {
			out.Append(slashPaths(item))
		}
		return out
	}
	return v
}

// MakeGraph is tf_makegraph: it fills Graph, Meta, NodeList, Hidden and the
// snapshots of a state from [New].
func MakeGraph(st *enrich.State) error {
	name, err := DetectProvider(st)
	if err != nil {
		return err
	}
	provider, err := rules.Lookup(string(name))
	if err != nil {
		return err
	}
	if err := setup(st, provider.Tables.HideNodes); err != nil {
		return err
	}
	table, err := gvidTable(st.TFGraph)
	if err != nil {
		return err
	}
	if err := processEdges(st, table, provider.Tables.ReverseArrowList); err != nil {
		return err
	}
	relations.AddVPCImpliedRelations(st)
	st.OriginalGraph = st.Graph.Clone()
	st.OriginalMeta = st.Meta.DeepCopy()

	for _, prefix := range []string{"aws_", "azurerm_", "azuread_", "azurestack_", "azapi_", "google_"} {
		if len(graph.KeysContaining(&st.Graph.Map, prefix)) > 0 {
			return nil
		}
	}
	return ErrNoCloudResources
}

// managed returns the planned changes of managed resources.
func managed(st *enrich.State) ([]*graph.Dict, error) {
	if st.PlannedResources == nil {
		return nil, nil
	}
	var out []*graph.Dict
	for i, v := range st.PlannedResources.Items {
		change, ok := v.(*graph.Dict)
		if !ok {
			return nil, fmt.Errorf("resource change %d of the plan is not an object", i)
		}
		if mode, _ := change.GetStr("mode"); mode != "managed" {
			continue
		}
		if _, ok := change.GetStr("address"); !ok {
			return nil, fmt.Errorf("resource change %d of the plan has no address", i)
		}
		out = append(out, change)
	}
	return out, nil
}

// DetectProvider is _detect_provider: the provider of most planned instances;
// of several with as many, the first in the plan.
//
// Upstream quirk (KW-75): this is not the provider that enrichment uses. That comes from
// graph.DetectProviders, which counts resource blocks in the source, those of
// modules included. With both clouds in one configuration the two can disagree;
// the base graph then has the arrows and hidden types of one provider and
// enrichment the rules of the other.
func DetectProvider(st *enrich.State) (graph.Provider, error) {
	changes, err := managed(st)
	if err != nil {
		return graph.Unknown, err
	}
	count := &graph.Map[int]{}
	for _, change := range changes {
		address, _ := change.GetStr("address")
		p := graph.ProviderForResource(address)
		// Upstream quirk (KW-178): a resource that is only called like a type counts,
		// such as random_id.google_key.
		if own := graph.ProviderForType(address); own != p && st.Corrects(enrich.KW178) {
			p = own
			st.MarkCorrected(enrich.KW178)
		}
		if p != graph.Unknown {
			count.Set(string(p), count.Get(string(p))+1)
		}
	}
	best := graph.Unknown
	for p, n := range count.All() {
		if n > count.Get(string(best)) {
			best = graph.Provider(p)
		}
	}
	if best == graph.Unknown {
		return best, fmt.Errorf("%w. Could not detect cloud provider from Terraform plan. "+
			"Ensure your Terraform code contains cloud resources (aws_, azurerm_, google_, etc.)", graph.ErrNoProvider)
	}
	return best, nil
}

// setup is setup_tfdata: a node for each planned instance, with its attributes.
func setup(st *enrich.State, hidden []string) error {
	st.Graph, st.Meta = graph.NewGraph(), &graph.Dict{}
	st.Outputs = &graph.Dict{}
	st.NodeList = graph.NewNames()
	st.Hidden = graph.NewStrList(hidden...)
	st.Annotations = &graph.Dict{}
	changes, err := managed(st)
	if err != nil {
		return err
	}
	for _, object := range changes {
		address, _ := object.GetStr("address")
		node := nodeName(address, object.Get("index"))
		// Upstream quirk (KW-181): a key with a quote or backslash is escaped in the
		// address, so it is not recognised there and is added once more.
		if key, ok := object.GetStr("index"); ok && node != address && st.Corrects(enrich.KW181) {
			if a, err := graph.ParseAddress(address); err == nil && a.Key.Kind == graph.StringKey && a.Key.Str == key {
				node = address
				st.MarkCorrected(enrich.KW181)
			}
		}
		st.Graph.SetLinks(node)
		st.NodeList.AppendNew(node)
		change := object.GetDict("change")
		if change == nil {
			return fmt.Errorf("the plan has no change for %s", address)
		}
		details := change.GetDict("after")
		if details == nil {
			continue // to be deleted: a node without attributes
		}
		// Upstream quirk (KW-129): a value that is known after apply becomes True, which
		// cannot be told from a real true. Where a part of it is unknown it is a
		// list or dict with True in it.
		for name, unknown := range change.GetDict("after_unknown").All() {
			if details.Get(name) == nil {
				details.Set(name, unknown)
			}
		}
		details.Set("module", graph.Str(moduleName(address, object)))
		st.Meta.Set(node, details)
	}
	return nil
}

// nodeName makes the name of a node. A count index is followed by its number
// from one: aws_subnet.private[0]~1. A for_each key is in the address already.
func nodeName(address string, index graph.Value) string {
	switch i := index.(type) {
	case nil:
		return address
	case graph.Int:
		return fmt.Sprintf("%s~%d", address, int64(i)+1)
	default:
		key := graph.PyStr(index)
		if strings.HasSuffix(address, `["`+key+`"]`) {
			return address
		}
		return address + "[" + key + "]"
	}
}

// moduleName returns the name of the module call that a resource is in, without
// its key, or "main".
//
// Differs from upstream, which stops with a KeyError where "module." is in the
// address but not as a module: aws_x.y["module.z"].
func moduleName(address string, object *graph.Dict) string {
	module, ok := object.GetStr("module_address")
	if !ok || !strings.Contains(address, "module.") {
		return "main"
	}
	parts := graph.AddressParts(module)
	name, _, _ := strings.Cut(parts[len(parts)-1], "[")
	return name
}

// gvidTable is _build_gvid_table: the name of each object in Terraform's graph
// by its number.
//
// Upstream quirk (KW-182): objects in a module go by their name, all others by their
// label. In the full graph that OpenTofu prints, where every name starts with
// "[root]", all go by their label.
func gvidTable(tfgraph *graph.Dict) ([]string, error) {
	objects := tfgraph.GetList("objects")
	if objects == nil {
		return nil, errors.New("Terraform's graph is empty") //nolint:staticcheck // a proper name
	}
	table := make([]string, len(objects.Items))
	for i, v := range objects.Items {
		item, ok := v.(*graph.Dict)
		if !ok {
			return nil, fmt.Errorf("object %d of Terraform's graph is not an object", i)
		}
		gvid, ok := item.Get("_gvid").(graph.Int)
		if !ok || gvid < 0 || int(gvid) > i {
			return nil, fmt.Errorf("object %d of Terraform's graph has the number %s", i, graph.PyRepr(item.Get("_gvid")))
		}
		name, _ := item.GetStr("name")
		if !strings.HasPrefix(name, "module.") {
			name = graph.PyStr(item.Get("label"))
		}
		table[gvid] = name
	}
	return table, nil
}

// findNode is find_node_in_gvid_table: the number of a planned instance in
// Terraform's graph, which knows no instances.
//
// Upstream quirk (KW-182): if all else fails the module path is dropped, so a node can
// be taken for one of the same name at the top level. That happens to one in a
// module that the plan deletes, which Terraform's graph does not have. With the
// correction it has the number -1, and no links.
func findNode(st *enrich.State, node string, index map[string]int, table []string) (int, error) {
	normalized := graph.InstanceBase(node)
	short := graph.NoModuleNoNumberName(node)
	for _, name := range []string{node, normalized, short} {
		i, ok := index[name]
		if !ok {
			continue
		}
		if name == short && name != normalized && st.Corrects(enrich.KW182) && len(instancesOf(st.Graph, short)) > 0 {
			st.MarkCorrected(enrich.KW182)
			return -1, nil
		}
		return i, nil
	}
	base := node[strings.LastIndex(node, ".")+1:]
	base, _, _ = strings.Cut(base, "[")
	base, _, _ = strings.Cut(base, "~")
	e := &NodeError{Node: node, Normalized: normalized, Entries: len(table)}
	for _, name := range table {
		if base != "" && strings.Contains(name, base) && len(e.Near) < 5 {
			e.Near = append(e.Near, name)
		}
	}
	return 0, e
}

// inSameInstance is _in_same_instance: the name of an entry of Terraform's graph
// as it is in the module instance of node. The graph has an entry once for all
// instances of a module call; a link from an instance stays within it
// (upstream's issue #298).
func inSameInstance(entry, node string) string {
	scope := graph.ModuleAddress(node)
	if !strings.Contains(scope, "[") {
		return entry
	}
	parts := graph.AddressParts(scope)
	for i, p := range parts {
		parts[i], _, _ = strings.Cut(p, "[")
	}
	if rest, ok := strings.CutPrefix(entry, strings.Join(parts, ".")+"."); ok {
		return scope + "." + rest
	}
	return entry
}

// processEdges is _process_edges: it turns the edges of Terraform's graph, which
// run from a resource to what it needs, into links between instances. Mostly
// the link is the other way round: from what is needed to what needs it.
//
// Upstream quirks (KW-183), all kept:
//   - An edge is used if its other end occurs anywhere in the name of any node,
//     so aws_x.web passes because of aws_x.web_admin.
//   - The link goes to the bare name of a resource with several instances,
//     which is no node; add_relations and later steps resolve that. If only
//     one node starts with the name, it goes there, also if that is another
//     resource.
//   - The list of types with reversed arrows is matched against the part before
//     the first dot, which is "module" for a resource in a module, so their
//     arrows are never reversed.
//   - An instance with an index of its own gets no links from here.
//   - A reversed link can add a bare name as a node, without attributes.
//
// The correction of KW-183 compares whole addresses, for the first three. A bare
// name stays the way to say "all instances", as later steps expect it.
func processEdges(st *enrich.State, table []string, reverse []string) error {
	index := map[string]int{}
	for i, name := range table {
		if _, ok := index[name]; !ok {
			index[name] = i
		}
	}
	tails, err := tailsByHead(st.TFGraph, len(table))
	if err != nil {
		return err
	}
	for node := range st.Graph.All() {
		id, err := findNode(st, node, index, table)
		if err != nil {
			return err
		}
		for _, tail := range tails[id] {
			name := inSameInstance(table[tail], node)
			found := false
			var starting []string
			for key := range st.Graph.All() {
				found = found || strings.Contains(key, name)
				if strings.HasPrefix(key, name) {
					starting = append(starting, key)
				}
			}
			kind, _, _ := strings.Cut(table[tail], ".")
			if st.Corrects(enrich.KW183) {
				instances := instancesOf(st.Graph, name)
				sameKind := graph.TypeOf(table[tail])
				if found != (len(instances) > 0) || found && (reversed(kind, reverse) != reversed(sameKind, reverse) ||
					!st.Graph.Has(name) && (len(starting) == 1) != (len(instances) == 1)) {
					st.MarkCorrected(enrich.KW183)
				}
				found, starting, kind = len(instances) > 0, instances, sameKind
			}
			if !found {
				continue
			}
			if !st.Graph.Has(name) && len(starting) == 1 {
				name = starting[0]
			}
			if reversed(kind, reverse) {
				links := st.Graph.SetDefault(name, graph.NewNames())
				if !graph.HasOwnIndex(name) {
					links.AppendNew(node)
				}
			} else if !graph.HasOwnIndex(node) {
				st.Graph.Get(node).AppendNew(name)
			}
		}
	}
	return nil
}

func reversed(kind string, reverse []string) bool {
	return slices.ContainsFunc(reverse, func(r string) bool { return strings.HasPrefix(kind, r) })
}

// instancesOf returns the nodes that are instances of a resource, whose name has
// no index of its own. If the name has no module keys either, as in Terraform's
// graph, they may be in any instance of the module.
func instancesOf(g *graph.Graph, name string) []string {
	var out []string
	for node := range g.All() {
		if node == name || graph.WithoutOwnIndex(node) == name || graph.InstanceBase(node) == name {
			out = append(out, node)
		}
	}
	return out
}

// tailsByHead lists, for each object, the tails of the edges that end there, in
// the order of the edges.
func tailsByHead(tfgraph *graph.Dict, objects int) (map[int][]int, error) {
	out := map[int][]int{}
	edges := tfgraph.GetList("edges")
	if edges == nil {
		return out, nil
	}
	for i, v := range edges.Items {
		edge, _ := v.(*graph.Dict)
		tail, okTail := edge.Get("tail").(graph.Int)
		head, okHead := edge.Get("head").(graph.Int)
		if !okTail || !okHead || tail < 0 || head < 0 || int(tail) >= objects || int(head) >= objects {
			return nil, fmt.Errorf("edge %d of Terraform's graph has no valid ends", i)
		}
		out[int(head)] = append(out[int(head)], int(tail))
	}
	return out, nil
}

// AddSource puts what source.Read found into the state, under the reference's
// keys.
func AddSource(st *enrich.State, tfdata *graph.Dict) error {
	d := st.Dict()
	for key, v := range tfdata.All() {
		d.Set(key, v)
	}
	merged, err := enrich.FromDict(d)
	if err != nil {
		return err
	}
	merged.InheritCorrections(st)
	*st = *merged
	return nil
}

// CodePath is how the reference records the source in plan-file mode: a URL as
// it is, a local path made absolute.
func CodePath(source, workDir string) string {
	if graph.CheckForDomain(source) || strings.HasPrefix(source, "git::") || strings.Contains(source, "://") {
		return source
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(workDir, source)
	}
	return filepath.Clean(source)
}
