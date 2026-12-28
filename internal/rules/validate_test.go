package rules

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

func TestValidate(t *testing.T) {
	t.Parallel()
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestValidateFindsProblems breaks one thing at a time in the AWS tables.
func TestValidateFindsProblems(t *testing.T) {
	t.Parallel()
	type tables struct {
		p     *Provider
		c     *model.Common
		icons *icons.Table
	}
	step := func(x tables) *Transformation { return &x.p.Handlers[0].Transformations[0] }
	for _, tc := range []struct {
		want  string
		wreck func(tables)
	}{
		{"unknown operation nope", func(x tables) { step(x).Operation = "nope" }},
		{"has no parameter nope", func(x tables) {
			step(x).Params = append(step(x).Params, model.Param{Name: "nope", Value: model.Bool(true)})
		}},
		{"parameter resource_pattern is given twice", func(x tables) { step(x).Params = append(step(x).Params, step(x).Params[0]) }},
		{"needs parameter resource_pattern", func(x tables) { step(x).Params = nil }},
		{"parameter resource_pattern wants str, not model.Int", func(x tables) { step(x).Params[0].Value = model.Int(1) }},
		{"a type nothing is known about", func(x tables) { x.c.Transformers[0].Params[0].Type = "bytes" }},
		{"names an unknown function nope", func(x tables) { x.p.Handlers[4].Function = "nope" }},
		{"parameter intermediate_node_generator names an unknown function nope", func(x tables) {
			params := x.p.Handlers[11].Transformations[1].Params
			at := slices.IndexFunc(params, func(p model.Param) bool { return p.Name == "intermediate_node_generator" })
			params[at].Value = model.String("nope")
		}},
		{"unknown execution order", func(x tables) { x.p.Handlers[4].Order = "during" }},
		{"does nothing", func(x tables) { x.p.Handlers[4].Function = "" }},
		{"orders a function it does not have", func(x tables) { x.p.Handlers[0].Order = model.OrderBefore }},
		{"no pattern or no description", func(x tables) { x.p.Handlers[0].Description = "" }},
		{"duplicates in handlers", func(x tables) { x.p.Handlers[1].Pattern = x.p.Handlers[0].Pattern }},
		{"duplicates in icons", func(x tables) { x.icons.Icons[1].Type = x.icons.Icons[0].Type }},
		{`duplicates in acronyms are [], expected ["acm"]`, func(x tables) { x.p.Tables.AcronymsList = nil }},
		{"but detection uses", func(x tables) { x.p.Tables.ProviderPrefix = []string{"amazon_"} }},
		{"unknown draw stage", func(x tables) { x.p.Tables.DrawOrder[0] = "NOPE" }},
		{"does not end with everything else", func(x tables) { x.p.Tables.DrawOrder = x.p.Tables.DrawOrder[:4] }},
		{"unknown arrow", func(x tables) { x.p.Tables.AutoAnnotations[0].Arrow = "up" }},
		{"links to nothing", func(x tables) { x.p.Tables.AutoAnnotations[0].Link = nil }},
		{"default variant", func(x tables) { x.p.Tables.NodeVariants[2].Default = "nope" }},
		{"error parsing regexp", func(x tables) { x.p.Tables.MultiInstancePatterns[0].ResourcePattern = "(" }},
		{"exactly one group", func(x tables) { x.p.Tables.MultiInstancePatterns[0].ResourcePattern = "a" }},
		{"is not a group", func(x tables) { x.p.Tables.LogicalGroupNodes[0] = "aws_nope" }},
		{"no icon or container class", func(x tables) { x.p.Tables.OuterNodes[0] = "tv_aws_nope" }},
		{"no icon or container class", func(x tables) { x.p.Tables.GroupNodes[0] = "aws_lambda_function" }}, // an icon is not enough
		{"unknown class", func(x tables) { x.icons.ContainerTypes[0].Class = "Nope" }},
		{"both an icon and a container class", func(x tables) { x.icons.ContainerTypes[0].Type = "aws_lambda_function" }},
		{"is not folder/file", func(x tables) { x.icons.Icons[0].Icon = "nope" }},
	} {
		p, err := Lookup("aws")
		if err != nil {
			t.Fatal(err)
		}
		table, err := icons.For("aws")
		if err != nil {
			t.Fatal(err)
		}
		x := tables{p, Common(), table}
		tc.wreck(x)
		got := errors.Join(validateProvider(p, []*Provider{p}, x.c, table)...)
		if got == nil || !strings.Contains(got.Error(), tc.want) {
			t.Errorf("want an error with %q, got %v", tc.want, got)
		}
	}
}

func TestValidateCommonFindsProblems(t *testing.T) {
	t.Parallel()
	for want, wreck := range map[string]func(*model.Common){
		"supported providers":    func(c *model.Common) { c.Tables.SupportedProviders = nil },
		"duplicates":             func(c *model.Common) { c.Transformers[1].Name = c.Transformers[0].Name },
		"both required and":      func(c *model.Common) { c.Transformers[0].Params[0].Default = model.String("x") },
		"does not fit its type":  func(c *model.Common) { c.Transformers[0].Params[1].Default = model.Int(1) },
		"not its tv_ name":       func(c *model.Common) { c.RenamedTypes[0].Value = "x" },
		"belongs to no provider": func(c *model.Common) { c.RenamedTypes[0].Key = "oci_x" },
	} {
		c := Common()
		wreck(c)
		p, err := Lookup("aws")
		if err != nil {
			t.Fatal(err)
		}
		if got := errors.Join(validateCommon(c, []*Provider{p})...); got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("want an error with %q, got %v", want, got)
		}
	}
}
