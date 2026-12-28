package handlers

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// ConsolidatedNode is consolidated_node_check: the node that resources of this
// one's type are merged into, if any.
//
// With the correction of KW-05 there is none: a resource only takes in its own
// parts, which is all done in the step consolidate_nodes.
func ConsolidatedNode(env enrich.Env, node string) (string, bool) {
	if env.Options.Corrections.Has(enrich.KW05) {
		return "", false
	}
	return Family(env, node)
}

// Family is [ConsolidatedNode] whatever the corrections: the name that stands for
// a family of types.
func Family(env enrich.Env, node string) (string, bool) {
	name := graph.NoModuleName(node)
	for _, c := range env.Rules.Tables.ConsolidatedNodes {
		if node != "" && strings.HasPrefix(name, c.Prefix) {
			return c.ResourceName, true
		}
	}
	return "", false
}

// CheckVariant is check_variant: the type a resource is redrawn as, given its
// attributes, or false.
//
// Upstream quirk (KW-27, KW-28): for a variant without an attribute, the keyword is looked for
// anywhere in the text of all attributes, names included (KW-27), and the type
// is compared as a prefix of the whole address, so a resource in a module has no
// variant (KW-28).
func CheckVariant(env enrich.Env, node string, metadata *graph.Dict) (string, bool) {
	text := graph.PyStr(dropEmpty(metadata))
	corrects := env.Options.Corrections
	if corrects.Has(enrich.KW28) {
		node = graph.NoModuleName(node)
	}
	for _, v := range env.Rules.Tables.NodeVariants {
		if v.Attribute != "" {
			if graph.TypeOf(node) != v.Type {
				continue
			}
			value := attributeValue(metadata, v.Attribute)
			if value == "" {
				value = v.Default
			}
			return choice(v, func(match string) bool { return match == value })
		}
		if strings.HasPrefix(node, v.Type) {
			if v.Type == "aws_eks_cluster" && corrects.Has(enrich.KW121) && AutoModeOff(metadata) {
				return "", false
			}
			if keys := variantAttributes(v.Type); len(keys) > 0 && corrects.Has(enrich.KW27) {
				text = strings.ToLower(attributeTexts(metadata, keys))
				return choice(v, func(match string) bool { return strings.Contains(text, strings.ToLower(match)) })
			}
			return choice(v, func(match string) bool { return strings.Contains(text, match) })
		}
	}
	return "", false
}

// AutoModeOff reports whether the attributes of an EKS cluster switch auto mode
// off in so many words. The reference goes by the presence of compute_config
// (KW-121).
func AutoModeOff(metadata *graph.Dict) bool {
	for _, view := range []*graph.Dict{metadata.GetDict("plan"), metadata.GetDict("hcl"), metadata} {
		config := view.Get("compute_config")
		if text, ok := config.(graph.Str); ok {
			v, _, err := graph.LiteralEval(string(text))
			if err != nil {
				continue
			}
			config = v
		}
		if l, ok := config.(*graph.List); ok && len(l.Items) > 0 {
			config = l.Items[0]
		}
		d, _ := config.(*graph.Dict)
		if s, ok := d.GetStr("enabled"); ok && strings.EqualFold(strings.Trim(s, `"`), "false") ||
			d.Get("enabled") == graph.Value(graph.Bool(false)) {
			return true
		}
	}
	return false
}

// variantAttributes returns the attributes that a variant of a type depends on,
// for the correction of KW-27, or none if the keyword is itself the name of an
// attribute.
func variantAttributes(resourceType string) []string {
	switch resourceType {
	case "aws_rds", "aws_db_instance":
		return []string{"engine"}
	case "aws_ecs_service":
		return []string{"launch_type", "capacity_provider_strategy", "requires_compatibilities", "capacity_providers"}
	case "azurerm_linux_virtual_machine":
		return []string{"source_image_reference", "plan"}
	case "google_compute_instance":
		return []string{"machine_type"}
	case "google_sql_database_instance":
		return []string{"database_version"}
	}
	return nil
}

// attributeTexts joins the texts of attributes, from the views "plan" and "hcl"
// of the metadata if it has them, and from itself.
func attributeTexts(metadata *graph.Dict, keys []string) string {
	var b strings.Builder
	for _, view := range []*graph.Dict{metadata.GetDict("plan"), metadata.GetDict("hcl"), metadata} {
		for _, key := range keys {
			if v := view.Get(key); !IsUnset(v) && v != graph.Bool(true) {
				b.WriteString(graph.PyStr(dropEmpty(v)) + " ")
			}
		}
	}
	return b.String()
}

func choice(v model.NodeVariant, matches func(string) bool) (string, bool) {
	for _, c := range v.Choices {
		if matches(c.Match) {
			return c.Type, true
		}
	}
	return "", false
}

// dropEmpty removes attributes that are unset or only known after apply, at any
// depth.
func dropEmpty(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		kept := &graph.Dict{}
		for key, x := range v.All() {
			if x != graph.Bool(true) && !IsUnset(x) && !graph.PyEqual(x, &graph.Dict{}) {
				kept.Set(key, dropEmpty(x))
			}
		}
		return kept
	case *graph.List:
		kept := graph.NewList()
		for _, x := range v.Items {
			kept.Append(dropEmpty(x))
		}
		return kept
	default:
		return v
	}
}

// IsUnset is v in (None, "", []).
func IsUnset(v graph.Value) bool {
	switch v := v.(type) {
	case nil:
		return true
	case graph.Str:
		return v == ""
	case *graph.List:
		return len(v.Items) == 0
	default:
		return false
	}
}

// attributeValue is _attribute_value: an attribute in lower case, from the views
// "plan" and "hcl" of the metadata or else from the metadata itself; "" if it is
// unset, unknown or an expression.
func attributeValue(metadata *graph.Dict, attribute string) string {
	for _, view := range []*graph.Dict{metadata.GetDict("plan"), metadata.GetDict("hcl"), metadata} {
		value, ok := view.GetStr(attribute)
		if !ok || strings.Contains(value, "${") {
			continue
		}
		value = strings.ToLower(graph.PyStrip(strings.Trim(graph.PyStrip(value), `"'`)))
		if value != "" {
			return value
		}
	}
	return ""
}
