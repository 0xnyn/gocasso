package rules

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// Validate checks that the tables are consistent: with themselves, with the
// transformers and handler functions they name, and with the icon tables. It
// takes about a millisecond, so it can run at start-up.
//
// The tables are faithful copies, so upstream's own inconsistencies are listed
// in knownDuplicates and knownUndrawable. One that is listed and no longer
// exists is an error too.
func Validate() error {
	shared := common()
	providers := make([]*Provider, 0, len(Names()))
	var errs []error
	for _, name := range Names() {
		p, err := Lookup(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		providers = append(providers, p)
	}
	for _, p := range providers {
		table, err := icons.For(p.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, validateProvider(p, providers, shared, table)...)
	}
	errs = append(errs, validateCommon(shared, providers)...)
	return errors.Join(errs...)
}

// problems collects findings about one provider.
type problems struct {
	provider string
	errs     []error
}

func (p *problems) add(format string, args ...any) {
	p.errs = append(p.errs, fmt.Errorf(p.provider+": "+format, args...))
}

func validateProvider(p *Provider, all []*Provider, shared *model.Common, table *icons.Table) []error {
	out := &problems{provider: p.Name}
	validateIdentity(out, p, shared)
	validateHandlers(out, p, all, shared)
	validateTables(out, p)
	validateDuplicates(out, p, table)
	validateIcons(out, table)
	validateDrawable(out, p, shared, table)
	return out.errs
}

func validateIdentity(out *problems, p *Provider, shared *model.Common) {
	if p.Tables.ProviderName == "" || len(p.Prefixes()) == 0 {
		out.add("no name or no resource prefixes")
	}
	if !slices.Contains(shared.Tables.SupportedProviders, p.Name) {
		out.add("not a supported provider")
	}
	var detected []string
	for _, pair := range shared.Tables.ProviderPrefixes {
		if pair.Value == p.Name {
			detected = append(detected, pair.Key)
		}
	}
	if !slices.Equal(detected, p.Prefixes()) {
		out.add("prefixes are %q, but detection uses %q", p.Prefixes(), detected)
	}
}

func validateHandlers(out *problems, p *Provider, all []*Provider, shared *model.Common) {
	// Generator names are looked up in every provider's handlers, whatever the
	// provider
	var generators []string
	for _, other := range all {
		generators = append(generators, other.HandlerFunctions...)
	}
	for i := range p.Handlers {
		h := &p.Handlers[i]
		if h.Pattern == "" || h.Description == "" {
			out.add("handler %d has no pattern or no description", i+1)
		}
		if h.Function == "" && len(h.Transformations) == 0 {
			out.add("handler %s does nothing", h.Pattern)
		}
		if h.Function != "" && !slices.Contains(p.HandlerFunctions, h.Function) {
			out.add("handler %s names an unknown function %s", h.Pattern, h.Function)
		}
		switch h.Order {
		case model.OrderDefault, model.OrderBefore, model.OrderAfter:
		default:
			out.add("handler %s has an unknown execution order %q", h.Pattern, h.Order)
		}
		if h.Order != model.OrderDefault && h.Function == "" {
			out.add("handler %s orders a function it does not have", h.Pattern)
		}
		for j := range h.Transformations {
			for _, problem := range checkTransformation(&h.Transformations[j], shared.Transformers, generators) {
				out.add("handler %s, step %d: %s", h.Pattern, j+1, problem)
			}
		}
	}
}

// checkTransformation compares a step with the transformer it names.
func checkTransformation(t *Transformation, transformers []Transformer, generators []string) []string {
	at := slices.IndexFunc(transformers, func(spec Transformer) bool { return spec.Name == t.Operation })
	if at < 0 {
		return []string{"unknown operation " + t.Operation}
	}
	spec := &transformers[at]
	var out []string
	seen := map[string]bool{}
	for _, p := range t.Params {
		if seen[p.Name] {
			out = append(out, "parameter "+p.Name+" is given twice")
		}
		seen[p.Name] = true
		param := spec.Param(p.Name)
		if param == nil {
			out = append(out, t.Operation+" has no parameter "+p.Name)
			continue
		}
		accepted, known := accepts(param.Type, p.Value)
		if !known {
			out = append(out, fmt.Sprintf("parameter %s has a type nothing is known about: %s", p.Name, param.Type))
		} else if !accepted {
			out = append(out, fmt.Sprintf("parameter %s wants %s, not %T", p.Name, param.Type, p.Value))
		}
		if name, ok := p.Value.(model.String); ok && isFunctionParam(p.Name) && !slices.Contains(generators, string(name)) {
			out = append(out, fmt.Sprintf("parameter %s names an unknown function %s", p.Name, name))
		}
	}
	for _, param := range spec.Params {
		if param.Required && !seen[param.Name] {
			out = append(out, t.Operation+" needs parameter "+param.Name)
		}
	}
	return out
}

// isFunctionParam reports whether the reference replaces a parameter's text
// with the function of that name.
func isFunctionParam(name string) bool {
	return strings.HasSuffix(name, "_function") || strings.HasSuffix(name, "_generator")
}

// accepts reports whether a value fits a parameter's Python type, and whether
// that type is one it knows.
func accepts(pythonType string, v Value) (accepted, known bool) {
	if inner, optional := strings.CutSuffix(pythonType, " | None"); optional {
		if _, isNull := v.(model.Null); isNull {
			return true, true
		}
		pythonType = inner
	}
	_, isString := v.(model.String)
	_, isStrings := v.(model.Strings)
	switch {
	case pythonType == "str", strings.HasPrefix(pythonType, "Callable["): // by name
		return isString, true
	case pythonType == "Any": // move_into_group's pattern
		return isString || isStrings, true
	case pythonType == "List[str]":
		return isStrings, true
	case pythonType == "int":
		_, ok := v.(model.Int)
		return ok, true
	case pythonType == "bool":
		_, ok := v.(model.Bool)
		return ok, true
	case pythonType == "Dict[str, Any]": // not expressible in a table
		return false, true
	}
	return false, false
}

func validateTables(out *problems, p *Provider) {
	t := &p.Tables
	for _, c := range t.ConsolidatedNodes {
		if c.Prefix == "" || !strings.Contains(c.ResourceName, ".") {
			out.add("consolidation of %q into %q is incomplete", c.Prefix, c.ResourceName)
		}
	}
	for _, stage := range t.DrawOrder {
		if t.DrawPrefixes(stage) == nil {
			out.add("unknown draw stage %s", stage)
		}
	}
	if n := len(t.DrawOrder); n == 0 || t.DrawOrder[n-1] != model.DrawEverythingElse {
		out.add("the draw order does not end with everything else")
	}
	for _, a := range t.AutoAnnotations {
		if a.Arrow != model.ArrowForward && a.Arrow != model.ArrowReverse {
			out.add("automatic annotation of %s has an unknown arrow %q", a.Prefix, a.Arrow)
		}
		if len(a.Link) == 0 {
			out.add("automatic annotation of %s links to nothing", a.Prefix)
		}
	}
	for _, v := range t.NodeVariants {
		if len(v.Choices) == 0 {
			out.add("variants of %s have no choices", v.Type)
		}
		if v.Default != "" && !slices.ContainsFunc(v.Choices, func(c model.VariantChoice) bool { return c.Match == v.Default }) {
			out.add("the default variant %q of %s does not exist", v.Default, v.Type)
		}
	}
	for _, m := range t.MultiInstancePatterns {
		if len(m.ResourceTypes) == 0 || len(m.TriggerAttributes) == 0 {
			out.add("multi-instance pattern %q has no types or no attributes", m.Description)
		}
		if re, err := regexp.Compile(m.ResourcePattern); err != nil {
			out.add("multi-instance pattern %q: %v", m.Description, err)
		} else if re.NumSubexp() != 1 {
			out.add("multi-instance pattern %q needs exactly one group", m.Description)
		}
	}
	for _, l := range t.LogicalGroupNodes {
		if !slices.Contains(t.GroupNodes, l) {
			out.add("logical group %s is not a group", l)
		}
	}
}

// knownDuplicates lists what upstream has twice, by "provider table".
func knownDuplicates(provider, table string) []string {
	switch provider + " " + table {
	case "aws acronyms":
		return []string{"acm"}
	case "azure acronyms":
		return []string{"vnet"}
	case "gcp acronyms":
		return []string{"sql"}
	case "gcp group nodes":
		return []string{"tv_gcp_external_saas", "tv_gcp_external_data", "tv_gcp_external_3p", "tv_gcp_external_1p"}
	}
	return nil
}

func validateDuplicates(out *problems, p *Provider, table *icons.Table) {
	t := &p.Tables
	check := func(name string, keys []string) {
		found, known := duplicates(keys), knownDuplicates(p.Name, name)
		if !slices.Equal(found, known) {
			out.add("duplicates in %s are %q, expected %q", name, found, known)
		}
	}
	check("handlers", keys(p.Handlers, func(h HandlerConfig) string { return h.Pattern }))
	check("handler functions", p.HandlerFunctions)
	check("prefixes", t.ProviderPrefix)
	check("consolidated nodes", keys(t.ConsolidatedNodes, func(c model.ConsolidatedNode) string { return c.Prefix }))
	check("node variants", keys(t.NodeVariants, func(v model.NodeVariant) string { return v.Type }))
	for _, v := range t.NodeVariants {
		check("variants of "+v.Type, keys(v.Choices, func(c model.VariantChoice) string { return c.Match }))
	}
	check("implied connections", pairKeys(t.ImpliedConnections))
	check("name replacements", pairKeys(t.NameReplacements))
	check("acronyms", t.AcronymsList)
	check("group nodes", t.GroupNodes)
	check("logical group nodes", t.LogicalGroupNodes)
	check("edge nodes", t.EdgeNodes)
	check("outer nodes", t.OuterNodes)
	check("reverse arrow list", t.ReverseArrowList)
	check("forced destinations", t.ForcedDest)
	check("forced origins", t.ForcedOrigin)
	check("bidirectional nodes", t.BidirectionalNodes)
	check("disconnect list", t.DisconnectList)
	check("shared services", t.SharedServices)
	check("always draw line", t.AlwaysDrawLine)
	check("never draw line", t.NeverDrawLine)
	check("hidden nodes", t.HideNodes)
	check("singular expansion", t.SkipSingularExpansion)
	check("box link skip", t.BoxLinkSkip)
	check("simplified removal", t.SimplifiedRemoveNodes)
	check("simplified gateways", t.SimplifiedGatewayTypes)
	check("simplified internet gateways", t.SimplifiedInternetGatewayTypes)
	check("simplified compute", t.SimplifiedComputeTypes)
	check("permission links", keys(t.PermissionLinks, func(l model.PermissionLink) string { return l.ResourceType }))
	check("permission sources", t.PermissionSources)
	check("load balancer components", t.LoadBalancerComponents)
	check("group links", keys(t.GroupLinks, func(l model.GroupLink) string { return l.ResourceType }))
	check("icons", keys(table.Icons, func(i icons.TypeIcon) string { return i.Type }))
	check("container types", keys(table.ContainerTypes, func(c icons.ContainerType) string { return c.Type }))
	check("container classes", keys(table.ContainerClasses, func(c icons.Container) string { return c.Class }))
}

func keys[T any](items []T, key func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, key(item))
	}
	return out
}

func pairKeys(pairs []model.Pair) []string {
	return keys(pairs, func(p model.Pair) string { return p.Key })
}

// duplicates returns each text that occurs more than once, in the order of its
// second occurrence.
func duplicates(items []string) []string {
	var out []string
	count := map[string]int{}
	for _, item := range items {
		if count[item]++; count[item] == 2 {
			out = append(out, item)
		}
	}
	return out
}

func validateIcons(out *problems, table *icons.Table) {
	for _, i := range table.Icons {
		if folder, file, ok := strings.Cut(i.Icon, "/"); !ok || folder == "" || file == "" {
			out.add("icon %q of %s is not folder/file", i.Icon, i.Type)
		}
	}
	for _, c := range table.ContainerTypes {
		if table.Class(c.Class) == nil {
			out.add("container type %s has an unknown class %s", c.Type, c.Class)
		}
		if _, ok := table.IconPath(c.Type); ok {
			out.add("%s has both an icon and a container class", c.Type)
		}
	}
}

func validateCommon(shared *model.Common, providers []*Provider) []error {
	out := &problems{provider: "common"}
	if !slices.Equal(shared.Tables.SupportedProviders, Names()) {
		out.add("supported providers are %q, not %q", shared.Tables.SupportedProviders, Names())
	}
	check := func(name string, items []string) {
		if found := duplicates(items); found != nil {
			out.add("duplicates in %s: %q", name, found)
		}
	}
	check("transformers", keys(shared.Transformers, func(t Transformer) string { return t.Name }))
	check("renamed types", pairKeys(shared.RenamedTypes))
	for i := range shared.Transformers {
		t := &shared.Transformers[i]
		check("parameters of "+t.Name, keys(t.Params, func(p model.TransformerParam) string { return p.Name }))
		for _, p := range t.Params {
			if p.Required != (p.Default == nil) {
				out.add("%s of %s is both required and optional, or neither", p.Name, t.Name)
			}
			if p.Default == nil {
				continue
			}
			if ok, known := accepts(p.Type, p.Default); !ok || !known {
				out.add("the default of %s of %s does not fit its type %s", p.Name, t.Name, p.Type)
			}
		}
	}
	for _, r := range shared.RenamedTypes {
		if r.Value != "tv_"+r.Key {
			out.add("%s is renamed to %s, which is not its tv_ name", r.Key, r.Value)
		}
		if !slices.ContainsFunc(providers, func(p *Provider) bool {
			return slices.ContainsFunc(p.Prefixes(), func(prefix string) bool { return strings.HasPrefix(r.Key, prefix) })
		}) {
			out.add("renamed type %s belongs to no provider", r.Key)
		}
	}
	return out.errs
}
