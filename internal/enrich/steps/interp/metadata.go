package interp

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// mergeMetadata is merge_metadata: it joins each node to its block in the
// source, and the attributes of the block win over those of the plan. Empty
// values and those not known yet (True) are dropped.
//
// Upstream quirk (KW-161): a node without a block gets no metadata at all, and if no
// node has one, the old meta_data stays.
func (r *resolver) mergeMetadata() error {
	st := r.st
	if st.Resources.Len() == 0 {
		r.warnf("Unable to find any resources")
		st.Resources, st.Meta = &graph.Dict{}, &graph.Dict{}
		st.Extras.Delete("all_resource")
		st.Extras.Delete("meta_data")
		return nil
	}
	if st.NodeList == nil {
		return keyError("node_list")
	}
	meta := &graph.Dict{}
	// Upstream quirk (KW-163): addImpliedResources may append to the list, and the new
	// node is then visited too.
	for _, node := range st.NodeList.All() {
		lookup := withoutModuleKeys(node)
		resourceType, name := parseResourceNode(lookup)
		base, _, _ := strings.Cut(name, "[")
		item, key, err := r.findBlock(resourceType, base, lookup)
		if err != nil {
			return err
		}
		if a, err := graph.ParseAddress(lookup); err == nil && item != nil && st.Corrects(enrich.KW13) {
			resourceType = a.Type
		}
		if item == nil {
			continue
		}
		if err := addImpliedResources(st, meta, item, resourceType, key); err != nil {
			return err
		}
		if st.OriginalMeta == nil {
			return keyError("original_metadata")
		}
		if planned, ok := st.OriginalMeta.Lookup(node); ok {
			block, err := getPath(item, resourceType, key)
			if err != nil {
				return err
			}
			merged, err := mergeAttributes(planned, block)
			if err != nil {
				return err
			}
			meta.Set(node, merged)
			if strings.Contains(node, "~") || graph.Truthy(merged.Get("count")) {
				copyToInstances(st, meta, node)
			}
		} else {
			r.warnf("Key is not in container:  %s", node)
		}
		st.Meta = meta
		st.Extras.Delete("meta_data")
	}
	return nil
}

func mergeAttributes(planned, block graph.Value) (*graph.Dict, error) {
	plan, err := asDict(planned)
	if err != nil {
		return nil, err
	}
	hcl, err := asDict(graph.DeepCopy(block))
	if err != nil {
		return nil, err
	}
	if count := hcl.Get("count"); graph.Truthy(count) {
		hcl.Set("original_count", graph.Str(graph.PyStr(count)))
	}
	all := &graph.Dict{}
	for _, attributes := range []*graph.Dict{plan, hcl} {
		for name, value := range attributes.All() {
			all.Set(name, value)
		}
	}
	merged := &graph.Dict{}
	for name, value := range all.All() {
		if !carriesNothing(value) {
			merged.Set(name, value)
		}
	}
	return merged, nil
}

// carriesNothing is true for True, "", {}, [] and None, but not for False or 0.
func carriesNothing(v graph.Value) bool {
	switch v := v.(type) {
	case nil:
		return true
	case graph.Bool:
		return bool(v)
	case graph.Str, *graph.List, *graph.Dict:
		return !graph.Truthy(v)
	default:
		return false
	}
}

// withoutModuleKeys is without_module_keys: the node without the keys and
// indexes of its module calls. The resource's own index stays.
func withoutModuleKeys(node string) string {
	parts := graph.AddressParts(node)
	for i := 0; i+2 < len(parts) && parts[i] == "module"; i += 2 {
		parts[i+1], _, _ = strings.Cut(parts[i+1], "[")
	}
	return strings.Join(parts, ".")
}

// parseResourceNode is parse_resource_node.
//
// Upstream quirk (KW-13): for a resource two modules deep the type is "module", so no
// block is found for it.
func parseResourceNode(node string) (resourceType, name string) {
	if !strings.HasPrefix(node, "module.") {
		resourceType, name, _ = strings.Cut(node, ".")
		return resourceType, name
	}
	parts := strings.SplitN(node, ".", 4)
	if len(parts) > 2 {
		resourceType = parts[2]
	}
	if len(parts) > 3 {
		name = parts[3]
	}
	return resourceType, name
}

// findBlock is find_resource_in_all_resource: the element of all_resource that
// holds the node, and the node's key in it; nil if there is none.
//
// Upstream quirk (KW-12): the first element with the type is taken if it has
// the bare name in any file, if its first name occurs anywhere in the node, or
// if it is of the same module under *another name*. Resources then get the
// attributes, and so the links, of another one.
//
// Upstream quirk (KW-161): a type with an empty dict of resources raises TypeError.
func (r *resolver) findBlock(resourceType, base, node string) (graph.Value, string, error) {
	a, err := graph.ParseAddress(node)
	nested := len(a.Module) > 1
	if err == nil && (nested && r.st.Corrects(enrich.KW13) || !nested && r.st.Corrects(enrich.KW12)) {
		return r.findOwnBlock(a)
	}
	return r.faithfulBlock(resourceType, base, node)
}

// findOwnBlock corrects KW-12 and, for a resource more than one module deep,
// KW-13: the block with the resource's own type and name, in its own module.
// Step 1 has put the name of the innermost call before those in modules. Without
// one the attributes are those of the plan.
func (r *resolver) findOwnBlock(a graph.Address) (graph.Value, string, error) {
	want, id := a.Name, enrich.KW12
	if n := len(a.Module); n > 0 {
		want = "module." + a.Module[n-1].Name + "." + a.Type + "." + a.Name
	}
	if len(a.Module) > 1 {
		id = enrich.KW13
	}
	resourceType, name := parseResourceNode(a.String())
	base, _, _ := strings.Cut(name, "[")
	faithful, _, err := r.faithfulBlock(resourceType, base, a.String())
	if err != nil {
		return nil, "", err
	}
	for file, v := range r.st.Resources.All() {
		elements, err := items(v)
		if err != nil {
			return nil, "", err
		}
		// Files of a remote module are in a cache folder "...;<call>;", and step 1
		// leaves the names in them alone.
		key, remote := want, remoteModule(file)
		if n := len(a.Module); remote != "" && n > 0 && remote == a.Module[n-1].Name {
			key = a.Name
		} else if remote != "" && n == 0 {
			continue
		}
		for _, element := range elements {
			block, _ := element.(*graph.Dict)
			for _, k := range []string{want, key} {
				if block.GetDict(a.Type).Has(k) {
					if faithful != element {
						r.st.MarkCorrected(id)
					}
					return element, k, nil
				}
			}
		}
	}
	if faithful != nil {
		r.st.MarkCorrected(id)
	}
	none, attributes := &graph.Dict{}, &graph.Dict{}
	attributes.Set(want, &graph.Dict{})
	none.Set(a.Type, attributes)
	return none, want, nil
}

// remoteModule returns the name of the call that a file of a remote module was
// fetched for, or "" for any other file. The root module itself, if it was
// fetched, is "main".
func remoteModule(file string) string {
	parts := strings.Split(file, ";")
	if len(parts) < 3 {
		return ""
	}
	if call := parts[len(parts)-2]; call != "main" {
		return call
	}
	return ""
}

func (r *resolver) faithfulBlock(resourceType, base, node string) (graph.Value, string, error) {
	for _, v := range r.st.Resources.All() {
		elements, err := items(v)
		if err != nil {
			return nil, "", err
		}
		for _, element := range elements {
			if has, err := contains(element, resourceType); err != nil {
				return nil, "", err
			} else if !has {
				continue
			}
			resources, err := getItem(element, resourceType)
			if err != nil {
				return nil, "", err
			}
			key, err := matchingKey(resources, base, node)
			if err != nil {
				return nil, "", err
			}
			if key != nil {
				return element, *key, nil
			}
		}
	}
	return nil, "", nil
}

func matchingKey(resources graph.Value, base, node string) (*string, error) {
	for _, key := range []string{base, node} {
		if has, err := contains(resources, key); err != nil {
			return nil, err
		} else if has {
			return &key, nil
		}
	}
	names, err := items(resources)
	if err != nil {
		return nil, err
	}
	var first graph.Value
	if len(names) > 0 {
		first = names[0]
	}
	name, ok := first.(graph.Str)
	if !ok {
		return nil, typeError("'in <string>' requires string as left operand, not %s", typeName(first))
	}
	key := string(name)
	scope := node
	if i := strings.LastIndexByte(node, '.'); i >= 0 {
		scope = node[:i]
	}
	if strings.Contains(node, key) || strings.Contains(key, scope) {
		return &key, nil
	}
	return nil, nil //nolint:nilnil // no match is not an error
}

// addImpliedResources is handle_implied_resources: an IAM policy that writes
// logs adds a CloudWatch node.
//
// Upstream quirk (KW-163): it looks for "logs:" in policy[0]. The parser gives the policy
// as a string, so that is its first character and never matches. An empty
// policy or one that is an object raises.
//
// Upstream quirk (KW-163): the new node's metadata is the policy's block itself, so
// resolving the one changes all_resource.
//
// The correction of KW-163 is that nothing is made up here, and that no policy
// ends the run.
func addImpliedResources(st *enrich.State, meta *graph.Dict, item graph.Value, resourceType, key string) error {
	implied, err := writesLogs(st, item, resourceType, key)
	if (implied || err != nil) && st.Corrects(enrich.KW163) {
		st.MarkCorrected(enrich.KW163)
		return nil
	}
	if err != nil || !implied {
		return err
	}
	attributes, err := getPath(item, resourceType, key)
	if err != nil {
		return err
	}
	const node = "aws_cloudwatch_log_group.logs"
	if !st.NodeList.Contains(node) {
		st.NodeList.Append(node)
		if st.Graph == nil {
			return keyError("graphdict")
		}
		st.Graph.SetLinks(node)
	}
	meta.Set(node, attributes)
	return nil
}

// writesLogs reports whether a block is a policy that writes logs, as the
// reference looks for it.
func writesLogs(st *enrich.State, item graph.Value, resourceType, key string) (bool, error) {
	if resourceType != "aws_iam_policy" {
		return false, nil
	}
	attributes, err := getPath(item, resourceType, key)
	if err != nil {
		return false, err
	}
	if d, ok := attributes.(*graph.Dict); ok && d.Len() == 0 && (st.Corrects(enrich.KW12) || st.Corrects(enrich.KW13)) {
		return false, nil // no block, see findOwnBlock
	}
	policy, err := getItem(attributes, "policy")
	if err != nil {
		return false, err
	}
	first, err := firstItem(policy)
	if err != nil {
		return false, err
	}
	return contains(first, "logs:")
}

// copyToInstances is handle_numbered_nodes: every instance of the node's
// resource gets a copy of the node's metadata, with the number of instances as
// count.
//
// Upstream quirk (KW-162): instances are found by substring, so module.a.x.y[0] and
// x.y[0] count as instances of x.y.
func copyToInstances(st *enrich.State, meta *graph.Dict, node string) {
	resource := graph.WithoutOwnIndex(node)
	instances := graph.FindAllResourcesContaining(st.NodeList.Slice(), resource+"[")
	if st.Corrects(enrich.KW162) {
		all := len(instances)
		instances = slices.DeleteFunc(instances, func(n string) bool { return graph.WithoutOwnIndex(n) != resource })
		if len(instances) != all {
			st.MarkCorrected(enrich.KW162)
		}
	}
	for _, instance := range instances {
		c := meta.GetDict(node).DeepCopy()
		c.Set("count", graph.Int(len(instances)))
		meta.Set(instance, c)
	}
}
