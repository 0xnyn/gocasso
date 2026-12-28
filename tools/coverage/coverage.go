package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/tools/mdx"
)

// provider has what the tables of one provider say.
type provider struct {
	name     string
	title    string
	rules    *rules.Provider
	icons    *icons.Table
	invented map[string]bool
	types    []string // all types the tables name, sorted
}

// status is what becomes of a resource of one type.
type status struct {
	icon     string // file, without folder resource_images
	box      string // class
	merged   string // the node it becomes part of
	variants []string
	handlers []string // patterns
	hidden   bool
	invented bool // not a Terraform type
}

// gap reports whether a node of the type is drawn without an image.
func (s status) gap() bool { return s.icon == "" && s.box == "" && s.merged == "" && !s.hidden }

// special reports whether there is more than an icon.
func (s status) special() bool {
	return s.box != "" || s.merged != "" || len(s.variants)+len(s.handlers) > 0 || s.hidden || s.invented
}

func collect() ([]*provider, error) {
	invented := map[string]bool{}
	for _, p := range rules.Common().RenamedTypes {
		invented[p.Key], invented[p.Value] = true, true
	}
	// These have the same name in graph files, so they are not in that table.
	for _, typ := range []string{"aws_account", "aws_az", "aws_eks_service", "aws_group", "aws_region", "azurerm_group", "tv"} {
		invented[typ] = true
	}
	var out []*provider
	for _, name := range rules.Names() {
		r, err := rules.Lookup(name)
		if err != nil {
			return nil, err
		}
		table, err := icons.For(name)
		if err != nil {
			return nil, err
		}
		p := &provider{name: name, title: r.Tables.ProviderName, rules: r, icons: table, invented: invented}
		p.types = p.named()
		out = append(out, p)
	}
	return out, nil
}

// named returns the types that the tables name in full. Tables of prefixes are
// left out where the prefix has no icon either: it need not be a type.
func (p *provider) named() []string {
	set := map[string]bool{}
	for _, i := range p.icons.Icons {
		set[i.Type] = true
	}
	for _, c := range p.icons.ContainerTypes {
		set[c.Type] = true
	}
	t := &p.rules.Tables
	for _, list := range [][]string{t.GroupNodes, t.HideNodes} {
		for _, typ := range list {
			set[typ] = true
		}
	}
	for _, v := range t.NodeVariants {
		if v.Attribute != "" {
			set[v.Type] = true
		}
		for _, c := range v.Choices {
			set[c.Type] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func (p *provider) status(typ string) status {
	s := status{invented: p.invented[typ] || strings.HasPrefix(typ, "tv_")}
	if icon, ok := p.icons.IconPath(typ); ok {
		s.icon = strings.TrimPrefix(icon, "resource_images/")
	}
	if c := p.icons.Container(typ); c != nil {
		s.box = c.Class
	}
	t := &p.rules.Tables
	s.hidden = slices.Contains(t.HideNodes, typ)
	for _, c := range t.ConsolidatedNodes {
		if strings.HasPrefix(typ, c.Prefix) {
			s.merged = c.ResourceName
			break
		}
	}
	for _, v := range t.NodeVariants {
		if v.Type != typ && (v.Attribute != "" || !strings.HasPrefix(typ, v.Type)) {
			continue
		}
		for _, c := range v.Choices {
			if c.Type != typ && !slices.Contains(s.variants, c.Type) {
				s.variants = append(s.variants, c.Type)
			}
		}
	}
	for i := range p.rules.Handlers {
		// A pattern that is the prefix of all types says nothing about one.
		if h := &p.rules.Handlers[i]; h.Matches(typ) && !slices.Contains(p.rules.Prefixes(), h.Pattern) {
			s.handlers = append(s.handlers, h.Pattern)
		}
	}
	return s
}

const intro = `
The Terraform resource types that gocasso's rule and icon tables know, and what becomes of each. A type that is not here is drawn too, with a blank icon. [Rule tables](../docs/reference/rules.md) has the tables themselves.

To regenerate this page, run ` + "`go generate ./tools/coverage`" + `. To find the types of a provider that have no icon, give the tool the provider's real list; it does not run Terraform itself:

` + "```sh\nterraform providers schema -json > schema.json   # in a folder with the providers\ngo run ./tools/coverage -schema schema.json\n```" + `

| Column | Meaning |
|---|---|
| Icon | Image file, or none |
| Box | Drawn as a box around others, in this style |
| Merged into | Drawn as part of this node, together with its family |
| Variants | Redrawn as one of these, depending on its attributes |
| Handlers | Patterns of the handlers that run if the code has the type. They rearrange the graph, not always this node |
| Hidden | In the graph, but not drawn |

Types marked * are gocasso's own, not Terraform's. The tables, which are TerraVision's, also have names that no provider has, such as ` + "`aws_acm`" + `; the comparison above lists them.
`

// page is the document. It depends on nothing but the tables.
func page(providers []*provider) string {
	var b strings.Builder
	b.WriteString("# Resource types\n\n")
	b.WriteString(mdx.Comment("Code generated by tools/coverage. DO NOT EDIT.") + "\n")
	b.WriteString(intro)
	b.WriteString("\n## Summary\n\n| Provider | Types | With an icon | Boxes | Merged | With variants | With a handler | Hidden | Own types | Known, but no image |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, p := range providers {
		c := map[string]int{}
		for _, typ := range p.types {
			s := p.status(typ)
			for what, yes := range map[string]bool{
				"icon": s.icon != "", "box": s.box != "", "merged": s.merged != "", "variants": len(s.variants) > 0,
				"handler": len(s.handlers) > 0, "hidden": s.hidden, "own": s.invented, "gap": s.gap(),
			} {
				if yes {
					c[what]++
				}
			}
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n", p.title, len(p.types),
			c["icon"], c["box"], c["merged"], c["variants"], c["handler"], c["hidden"], c["own"], c["gap"])
	}
	for _, p := range providers {
		fmt.Fprintf(&b, "\n## %s\n\n### With a rule\n\n| Type | Icon | Box | Merged into | Variants | Handlers | Hidden |\n|---|---|---|---|---|---|---|\n", p.title)
		var plain, blank []string
		for _, typ := range p.types {
			s := p.status(typ)
			if s.gap() {
				blank = append(blank, typ)
			}
			if !s.special() {
				if s.icon != "" {
					plain = append(plain, typ)
				}
				continue
			}
			name := code(typ)
			if s.invented {
				name += " *"
			}
			hidden := ""
			if s.hidden {
				hidden = "yes"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", name, code(s.icon), code(s.box), code(s.merged),
				codes(s.variants), codes(s.handlers), hidden)
		}
		fmt.Fprintf(&b, "\n### With an icon only\n\n%d types.\n\n%s\n", len(plain), codes(plain))
		if len(blank) > 0 {
			fmt.Fprintf(&b, "\n### Known, but without an image\n\n%s\n", codes(blank))
		}
	}
	return b.String()
}

func code(s string) string {
	if s == "" {
		return ""
	}
	return "`" + s + "`"
}

func codes(list []string) string {
	var out []string
	for _, s := range list {
		out = append(out, code(s))
	}
	return strings.Join(out, ", ")
}

// readSchema returns the resource types in the output of terraform providers
// schema -json, by the provider's address.
func readSchema(r io.Reader) (map[string][]string, error) {
	var doc struct {
		Format    string `json:"format_version"`
		Providers map[string]struct {
			// Decoding into an empty struct drops the schemas, which are large.
			Resources map[string]struct{} `json:"resource_schemas"`
		} `json:"provider_schemas"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, fmt.Errorf("not the output of terraform providers schema -json: %w", err)
	}
	if doc.Format == "" || len(doc.Providers) == 0 {
		return nil, errors.New("not the output of terraform providers schema -json, or without any provider")
	}
	out := map[string][]string{}
	for name, p := range doc.Providers {
		out[name] = slices.Sorted(maps.Keys(p.Resources))
	}
	return out, nil
}

// compare reports how the tables cover the types of real providers.
func compare(providers []*provider, schema map[string][]string) string {
	var b strings.Builder
	present := map[*provider]map[string]bool{}
	for _, address := range slices.Sorted(maps.Keys(schema)) {
		types := schema[address]
		var p *provider
		for _, candidate := range providers {
			if slices.ContainsFunc(types, func(typ string) bool { return candidate.owns(typ) }) {
				p = candidate
			}
		}
		if p == nil {
			fmt.Fprintf(&b, "%s: %d resource types, none of a cloud with rules\n\n", address, len(types))
			continue
		}
		if present[p] == nil {
			present[p] = map[string]bool{}
		}
		var icon, box, merged, hidden int
		var gaps []string
		for _, typ := range types {
			present[p][typ] = true
			switch s := p.status(typ); {
			case s.hidden:
				hidden++
			case s.merged != "":
				merged++
			case s.box != "":
				box++
			case s.icon != "":
				icon++
			default:
				gaps = append(gaps, typ)
			}
		}
		known := len(types) - len(gaps)
		fmt.Fprintf(&b, "%s (%s): %d resource types, %d covered (%d%%)\n", address, p.name, len(types), known, known*100/max(len(types), 1))
		fmt.Fprintf(&b, "  own icon %d, box %d, merged into another node %d, hidden %d\n  no icon %d\n", icon, box, merged, hidden, len(gaps))
		for _, typ := range gaps {
			fmt.Fprintf(&b, "    %s\n", typ)
		}
		b.WriteString("\n")
	}
	for _, p := range providers {
		if present[p] == nil {
			continue
		}
		var gone []string
		for _, typ := range p.types {
			if !present[p][typ] && !p.status(typ).invented {
				gone = append(gone, typ)
			}
		}
		fmt.Fprintf(&b, "%s: %d types of the tables are not in these providers\n", p.name, len(gone))
		for _, typ := range gone {
			fmt.Fprintf(&b, "    %s\n", typ)
		}
	}
	return b.String()
}

func (p *provider) owns(typ string) bool {
	return slices.ContainsFunc(p.rules.Prefixes(), func(prefix string) bool { return strings.HasPrefix(typ, prefix) })
}
