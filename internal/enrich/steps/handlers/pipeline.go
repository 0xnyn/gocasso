package handlers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// ApplyTransformations is apply_transformation_pipeline: it runs the operations
// in order. An operation or function that does not exist is an error, as is an
// argument that the operation does not take or lacks.
//
// Like the original it checks each operation only when its turn comes, so after
// an error the state is half changed.
func ApplyTransformations(ctx context.Context, reg Registry, list []rules.Transformation, st *enrich.State, env enrich.Env) error {
	for i, t := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		run, err := bind(reg, env.Common.Transformers, t)
		if err == nil {
			err = guarded(run, st, env)
		}
		if err != nil {
			return fmt.Errorf("transformation %d, %s: %w", i+1, t.Operation, err)
		}
	}
	return nil
}

func guarded(run boundOperation, st *enrich.State, env enrich.Env) (err error) {
	defer catch(&err)
	run(st, env)
	return nil
}

// boundOperation is an operation with its arguments.
type boundOperation func(st *enrich.State, env enrich.Env)

// arguments are the arguments of one call by name, defaults filled in, checked
// against the parameter types of the reference.
type arguments struct {
	values     map[string]rules.Value
	generators map[string]Generator
}

func (a arguments) text(name string) string {
	s, _ := a.values[name].(model.String)
	return string(s)
}

func (a arguments) flag(name string) bool {
	b, _ := a.values[name].(model.Bool)
	return bool(b)
}

func (a arguments) number(name string) int {
	n, _ := a.values[name].(model.Int)
	return int(n)
}

// texts returns a list, or a single text as a list of one.
func (a arguments) texts(name string) []string {
	if s, ok := a.values[name].(model.String); ok {
		return []string{string(s)}
	}
	l, _ := a.values[name].(model.Strings)
	return l
}

// bind looks up the operation, checks its arguments and resolves the functions
// they name.
func bind(reg Registry, specs []rules.Transformer, t rules.Transformation) (boundOperation, error) {
	at := slices.IndexFunc(specs, func(s rules.Transformer) bool { return s.Name == t.Operation })
	if at < 0 {
		return nil, fmt.Errorf("unknown transformer operation: %q", t.Operation)
	}
	args := arguments{values: map[string]rules.Value{}, generators: map[string]Generator{}}
	for _, p := range t.Params {
		spec := specs[at].Param(p.Name)
		if spec == nil {
			return nil, fmt.Errorf("unexpected argument %q", p.Name)
		}
		if !fits(spec.Type, p.Value) {
			return nil, fmt.Errorf("argument %q wants %s, not %T", p.Name, spec.Type, p.Value)
		}
		args.values[p.Name] = p.Value
		name, isText := p.Value.(model.String)
		if isText && (strings.HasSuffix(p.Name, "_function") || strings.HasSuffix(p.Name, "_generator")) {
			fn, err := reg.generator(string(name))
			if err != nil {
				return nil, fmt.Errorf("argument %q: %w", p.Name, err)
			}
			args.generators[p.Name] = fn
		}
	}
	for _, spec := range specs[at].Params {
		if _, given := args.values[spec.Name]; given {
			continue
		}
		if spec.Required {
			return nil, fmt.Errorf("missing argument %q", spec.Name)
		}
		args.values[spec.Name] = spec.Default
	}
	run := operation(t.Operation, args)
	if run == nil {
		return nil, fmt.Errorf("operation %s: %w", t.Operation, enrich.ErrNotImplemented)
	}
	return run, nil
}

// fits reports whether a value has a parameter's Python type.
func fits(pythonType string, v rules.Value) bool {
	base, optional := strings.CutSuffix(pythonType, " | None")
	switch v.(type) {
	case model.Null:
		return optional
	case model.String:
		return base == "str" || base == "Any" || strings.HasPrefix(base, "Callable[")
	case model.Strings:
		return base == "List[str]" || base == "Any"
	case model.Int:
		return base == "int"
	case model.Bool:
		return base == "bool"
	}
	return false
}

// operation returns the named operation with its arguments, or nil.
func operation(name string, a arguments) boundOperation {
	switch name {
	case "expand_to_numbered_instances":
		return func(st *enrich.State, _ enrich.Env) {
			ExpandToNumberedInstances(st, a.text("resource_pattern"), a.text("subnet_key"),
				a.flag("skip_if_numbered"), a.flag("inherit_connections"), a.text("parent_pattern"))
		}
	case "expand_shared_children":
		return func(st *enrich.State, _ enrich.Env) {
			ExpandSharedChildren(st, a.text("parent_pattern"), a.text("child_pattern"), a.flag("skip_if_numbered"))
		}
	case "create_group_node":
		// The metadata parameter takes a dict, which no table can hold
		return func(st *enrich.State, _ enrich.Env) {
			CreateGroupNode(st, a.text("group_name"), a.texts("children"), nil)
		}
	case "move_to_parent":
		return func(st *enrich.State, _ enrich.Env) {
			MoveToParent(st, a.text("resource_pattern"), a.text("from_parent_pattern"), a.text("to_parent_pattern"))
		}
	case "move_into_group":
		return func(st *enrich.State, env enrich.Env) {
			MoveIntoGroup(st, env, a.texts("resource_pattern"), a.text("group_name"),
				a.flag("detach_incoming"), a.flag("skip_hidden"))
		}
	case "delete_nodes":
		return func(st *enrich.State, _ enrich.Env) {
			DeleteNodes(st, a.text("resource_pattern"), a.flag("remove_from_parents"))
		}
	case "move_to_vpc_parent":
		return func(st *enrich.State, _ enrich.Env) {
			MoveToVPCParent(st, a.text("resource_pattern"), a.text("container_pattern"),
				a.text("parent_pattern"), a.text("through_pattern"))
		}
	case "redirect_to_security_group":
		return func(st *enrich.State, _ enrich.Env) {
			RedirectToSecurityGroup(st, a.text("resource_pattern"))
		}
	case "group_shared_services":
		return func(st *enrich.State, env enrich.Env) {
			GroupSharedServices(st, env, a.texts("service_patterns"), a.text("group_name"),
				a.text("always_include"), a.flag("skip_contained"), a.number("minimum"))
		}
	case "auto_group_by_type":
		return func(st *enrich.State, env enrich.Env) {
			AutoGroupByType(st, env, a.texts("resource_types"), a.number("threshold"),
				a.number("any_type_minimum"), a.text("group_prefix"))
		}
	case "link_via_shared_child":
		return func(st *enrich.State, _ enrich.Env) {
			LinkViaSharedChild(st, a.text("source_pattern"), a.text("target_pattern"), a.flag("remove_intermediate"))
		}
	case "link_via_common_connection":
		return func(st *enrich.State, _ enrich.Env) {
			LinkViaCommonConnection(st, a.text("source_pattern"), a.text("target_pattern"),
				a.flag("remove_shared_connection"))
		}
	case "link_by_metadata_pattern":
		return func(st *enrich.State, _ enrich.Env) {
			LinkByMetadataPattern(st, a.text("source_pattern"), a.text("target_resource"),
				a.text("metadata_key"), a.text("metadata_value_pattern"))
		}
	case "create_transitive_links":
		return func(st *enrich.State, _ enrich.Env) {
			CreateTransitiveLinks(st, a.text("source_pattern"), a.text("intermediate_pattern"),
				a.text("target_pattern"), a.flag("remove_intermediate"))
		}
	case "link_peers_via_intermediary":
		return func(st *enrich.State, _ enrich.Env) {
			LinkPeersViaIntermediary(st, a.text("intermediary_pattern"), a.text("source_pattern"),
				a.text("target_pattern"), a.flag("remove_intermediary"))
		}
	case "insert_intermediate_node":
		return func(st *enrich.State, env enrich.Env) {
			InsertIntermediateNode(st, env, a.text("parent_pattern"), a.text("child_pattern"),
				a.generators["intermediate_node_generator"], a.flag("create_if_missing"),
				a.flag("one_per_parent"), a.texts("plan_metadata_keys"))
		}
	case "bidirectional_link":
		return func(st *enrich.State, _ enrich.Env) {
			BidirectionalLink(st, a.text("source_pattern"), a.text("target_pattern"), a.flag("cleanup_reverse"))
		}
	}
	return nil
}
