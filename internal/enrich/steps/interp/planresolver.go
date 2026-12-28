package interp

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// PlanResolver finds out what a module output refers to from the configuration
// section of a plan. It is plan_resolver.py.
type PlanResolver struct{ plan *graph.Dict }

// NewPlanResolver returns a resolver for the output of terraform show -json. A
// nil plan resolves nothing.
func NewPlanResolver(plan *graph.Dict) PlanResolver { return PlanResolver{plan} }

// Address resolves a reference like "module.vpc.vpc_id" to the address of the
// resource it comes from, or to the value if the output is a constant. It is
// resolve_module_ref_from_plan with prefer="address".
//
// Upstream quirk (KW-167): addresses in nested modules are built without the inner
// "module.", as module.a.b.aws_vpc.v, which is not the address of any node.
//
// Upstream quirk (KW-167): a reference to a variable or local is taken for a resource:
// module.a.var.z.
//
// Upstream quirk (KW-167): only the first reference of an expression counts.
func (p PlanResolver) Address(ref string) (string, bool, error) {
	return p.resolve(ref, false, nil)
}

// Value resolves a reference to the planned value of the attribute, or, if that
// is not known yet, to the resource's id, arn, name or cidr_block. It is
// resolve_module_ref_to_value, which nothing in the reference calls.
func (p PlanResolver) Value(ref string) (string, bool, error) {
	return p.resolve(ref, true, nil)
}

func (p PlanResolver) resolve(ref string, wantValue bool, visited []string) (string, bool, error) {
	if slices.Contains(visited, ref) {
		return "", false, nil
	}
	visited = append(slices.Clone(visited), ref)

	configuration, err := orEmpty(p.plan.Get("configuration"))
	if err != nil {
		return "", false, err
	}
	module, err := orEmpty(configuration.Get("root_module"))
	if err != nil {
		return "", false, err
	}
	parts := strings.Split(ref, ".")
	if len(parts) < 3 || parts[0] != "module" {
		return "", false, nil
	}
	i := 1
	for ; i < len(parts)-1; i++ {
		calls, err := orEmpty(module.Get("module_calls"))
		if err != nil {
			return "", false, err
		}
		name, _, _ := strings.Cut(parts[i], "[")
		if !calls.Has(name) {
			break
		}
		call, err := asDict(calls.Get(name))
		if err != nil {
			return "", false, err
		}
		if module, err = orEmpty(call.Get("module")); err != nil {
			return "", false, err
		}
	}
	outputs, err := orEmpty(module.Get("outputs"))
	if err != nil {
		return "", false, err
	}
	// Upstream quirk (KW-167): an index is part of the name, so module.a.subnets[0] is
	// not found.
	if !outputs.Has(parts[i]) {
		return "", false, nil
	}
	output, err := asDict(outputs.Get(parts[i]))
	if err != nil {
		return "", false, err
	}
	expression, err := orEmpty(output.Get("expression"))
	if err != nil {
		return "", false, err
	}
	if value, ok := expression.Lookup("constant_value"); ok {
		return known(value)
	}
	if !graph.Truthy(expression.Get("references")) {
		return "", false, nil
	}
	references, err := items(expression.Get("references"))
	if err != nil {
		return "", false, err
	}
	address := ""
	if i > 1 {
		address = "module." + strings.Join(parts[1:i], ".")
	}
	for _, v := range references {
		reference, ok := v.(graph.Str)
		if !ok {
			return "", false, &PythonError{
				Type:    "AttributeError",
				Message: "'" + typeName(v) + "' object has no attribute 'startswith'",
			}
		}
		resolved, ok, err := p.resolveReference(string(reference), address, wantValue, visited)
		if err != nil || ok {
			return resolved, ok, err
		}
	}
	return "", false, nil
}

// known is str(v), or nothing for None.
func known(v graph.Value) (string, bool, error) {
	if v == nil {
		return "", false, nil
	}
	return graph.PyStr(v), true, nil
}

// resolveReference is _resolve_reference: one entry of "references", as seen
// from the module with the given address.
func (p PlanResolver) resolveReference(
	ref, module string, wantValue bool, visited []string,
) (string, bool, error) {
	if inner, ok := strings.CutPrefix(ref, "module."); ok {
		if module != "" {
			ref = module + "." + inner
		}
		return p.resolve(ref, wantValue, visited)
	}
	parts := strings.Split(ref, ".")
	if len(parts) < 2 {
		return "", false, nil
	}
	target := parts[0] + "." + parts[1]
	if module != "" {
		target = module + "." + target
	}
	if !wantValue {
		// The original looks the resource up first and returns the same either
		// way.
		return target, true, nil
	}
	planned, err := orEmpty(p.plan.Get("planned_values"))
	if err != nil {
		return "", false, err
	}
	resources, err := moduleResources(module, planned)
	if err != nil {
		return "", false, err
	}
	for _, v := range resources {
		resource, err := asDict(v)
		if err != nil {
			return "", false, err
		}
		if !graph.PyEqual(resource.Get("address"), graph.Str(target)) {
			continue
		}
		values, err := orEmpty(resource.Get("values"))
		if err != nil {
			return "", false, err
		}
		candidates := []string{"id", "arn", "name", "cidr_block"}
		if len(parts) > 2 && parts[2] != "" {
			candidates = append([]string{parts[2]}, candidates...)
		}
		for _, attribute := range candidates {
			if value := values.Get(attribute); value != nil {
				return known(value)
			}
		}
		return "", false, nil
	}
	return "", false, nil
}

// moduleResources is _find_module_resources.
func moduleResources(module string, planned *graph.Dict) ([]graph.Value, error) {
	root, err := orEmpty(planned.Get("root_module"))
	if err != nil {
		return nil, err
	}
	if module == "" {
		return listOrEmpty(root.Get("resources"))
	}
	resources, _, err := findModule(module, root)
	return resources, err
}

func findModule(address string, node *graph.Dict) (resources []graph.Value, found bool, err error) {
	children, err := listOrEmpty(node.Get("child_modules"))
	if err != nil {
		return nil, false, err
	}
	for _, v := range children {
		child, err := asDict(v)
		if err != nil {
			return nil, false, err
		}
		if graph.PyEqual(child.Get("address"), graph.Str(address)) {
			resources, err := listOrEmpty(child.Get("resources"))
			return resources, true, err
		}
		if resources, found, err := findModule(address, child); err != nil || found {
			return resources, found, err
		}
	}
	return nil, false, nil
}

// listOrEmpty is what a for loop over "v or []" sees.
func listOrEmpty(v graph.Value) ([]graph.Value, error) {
	if !graph.Truthy(v) {
		return nil, nil
	}
	return items(v)
}

// IsHCLFunctionSuffix is is_hcl_function_suffix: whether the last part of what
// looks like a module output is a function of the language, as in
// "module.a.tomap".
func IsHCLFunctionSuffix(ref string) bool {
	last := ref[strings.LastIndexByte(ref, '.')+1:]
	last, _, _ = strings.Cut(last, "[")
	switch last {
	case "tomap", "tolist", "toset", "tostring", "tonumber", "tobool", "flatten",
		"for", "if", "lookup", "merge", "length", "concat", "element", "upper",
		"lower", "trim", "trimspace", "join", "split", "format", "formatlist",
		"contains", "keys", "values", "coalesce", "try", "compact", "distinct",
		"reverse", "sort", "slice", "abs", "ceil", "floor", "max", "min", "range",
		"cidrhost", "cidrnetmask", "cidrsubnet", "cidrsubnets", "jsonencode",
		"jsondecode", "yamlencode", "yamldecode":
		return true
	}
	return false
}
