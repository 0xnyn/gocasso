package relations

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

var (
	moduleOutput = regexp.MustCompile(`module\.([` + pyWord + `]+)\.([` + pyWord + `]+)`)
	// wholeModuleOutput also reads names with hyphens, which the original's
	// pattern does not find (KW-11), and skips the key of a module instance.
	wholeModuleOutput = regexp.MustCompile(`module\.([` + pyWord + `\-]+)(?:\[[^\]]*\])?\.([` + pyWord + `\-]+)`)
)

// scanModules is scan_module_relationships: where the arguments of a module
// call refer to another module, it links the resources of the two.
//
// Upstream quirks (KW-14): every resource of the calling module is linked to every
// resource referred to (KW-14); calls with count or for_each are left out,
// because their nodes do not start with "module.<name>."; and calls inside
// modules are taken for calls in the root module.
func (s *scanner) scanModules(ctx context.Context) error {
	if s.Modules.Len() == 0 {
		return nil
	}
	directReference := directReferencePattern(s.tables.ProviderPrefix)
	for _, calls := range s.Modules.All() {
		list, _ := calls.(*graph.List)
		for _, item := range items(list) {
			call, _ := item.(*graph.Dict)
			for name, arguments := range call.All() {
				if err := ctx.Err(); err != nil {
					return err
				}
				if arguments, ok := arguments.(*graph.Dict); ok {
					s.scanModule(name, arguments, directReference)
				}
			}
		}
	}
	return nil
}

// directReferencePattern matches a reference to a resource in a module.
//
// Upstream quirk (KW-87): the prefixes are joined with "|" but without parentheses, so
// all but the last must be a whole type. For Azure only azapi_ resources match.
func directReferencePattern(prefixes []string) *regexp.Regexp {
	quoted := make([]string, len(prefixes))
	for i, p := range prefixes {
		quoted[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile(`module\.([` + pyWord + `]+)\.(` + strings.Join(quoted, "|") +
		`[` + pyWord + `]+)\.([` + pyWord + `]+)`)
}

func (s *scanner) scanModule(name string, arguments *graph.Dict, directReference *regexp.Regexp) {
	var origins []string
	for _, n := range s.nodes {
		if strings.HasPrefix(n, "module."+name+".") {
			origins = append(origins, n)
		}
	}
	if len(origins) == 0 {
		return
	}
	text := graph.PyStr(arguments)
	for _, ref := range uniqueMatches(directReference, text) {
		if ref[1] != name {
			s.connectAll(s.origins(origins, name, arguments, ref[0]), s.referredTo(ref[0]))
		}
	}
	outputs := uniqueMatches(moduleOutput, text)
	if s.Corrects(enrich.KW11) {
		whole := uniqueMatches(wholeModuleOutput, text)
		if len(whole) != len(outputs) {
			s.MarkCorrected(enrich.KW11)
		}
		outputs = whole
	}
	for _, ref := range outputs {
		module, output := ref[1], ref[2]
		isResource := slices.ContainsFunc(s.tables.ProviderPrefix, func(p string) bool {
			return strings.HasPrefix(output, p)
		})
		if module != name && !isResource {
			s.connectAll(s.origins(origins, name, arguments, ref[0]), s.outputResources(module, output))
		}
	}
}

// origins returns the resources of a module to link for a reference in the
// arguments of its call: all of them, or with the correction of KW-14 those
// that use an argument with the reference.
func (s *scanner) origins(all []string, module string, arguments *graph.Dict, ref string) []string {
	if !s.Corrects(enrich.KW14) {
		return all
	}
	taking := s.takers(all, module, argumentsWith(arguments, ref))
	if len(taking) < len(all) {
		s.MarkCorrected(enrich.KW14)
	}
	return taking
}

// referredTo returns the nodes that a reference in a module is to. The
// correction of KW-10 compares addresses.
func (s *scanner) referredTo(ref string) []string {
	faithful := containing(s.nodes, ref)
	if !s.Corrects(enrich.KW10) {
		return faithful
	}
	var nodes []string
	for _, r := range graph.References(ref) {
		nodes = append(nodes, s.nodesOf(r, "", true)...)
	}
	if !sameNames(faithful, nodes) {
		s.MarkCorrected(enrich.KW10)
	}
	return nodes
}

// uniqueMatches returns the distinct matches with their groups, in the order
// found. The reference puts them in a set.
func uniqueMatches(re *regexp.Regexp, text string) [][]string {
	var found [][]string
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if !seen[m[0]] {
			seen[m[0]] = true
			found = append(found, m)
		}
	}
	return found
}

// containing returns the nodes with text anywhere in their name.
func containing(nodes []string, text string) []string {
	return graph.FindAllResourcesContaining(nodes, text)
}

// connectAll links every origin to every target, except boxes.
func (s *scanner) connectAll(origins, targets []string) {
	for _, origin := range origins {
		if !s.Graph.Has(origin) || s.isGroup(origin) {
			continue
		}
		for _, target := range targets {
			if !s.isGroup(target) {
				s.addConnection(origin, target)
			}
		}
	}
}

func (s *scanner) isGroup(node string) bool {
	return slices.Contains(s.tables.GroupNodes, graph.TypeOf(node))
}

// moduleOutputResources is resolve_module_output_to_resources: the nodes that
// the value of a module's output refers to. A node may be listed twice.
//
// Upstream quirk (KW-88): references are looked up in all modules, by substring, not
// only in the module that has the output.
func moduleOutputResources(st *enrich.State, nodes []string, module, output string) []string {
	return resourcesOfOutput(st, module, output, func(value string) []string {
		var resources []string
		for _, ref := range graph.ExtractTerraformResource(value) {
			resources = append(resources, containing(nodes, ref)...)
		}
		return resources
	})
}

// outputResources is moduleOutputResources with the corrections that apply: of
// KW-10, which compares addresses, and of KW-88, which looks only in the module
// that has the output.
func (s *scanner) outputResources(module, output string) []string {
	faithful := moduleOutputResources(s.State, s.nodes, module, output)
	exact, scoped := s.Corrects(enrich.KW10), s.Corrects(enrich.KW88)
	if !exact && !scoped {
		return faithful
	}
	nodes := resourcesOfOutput(s.State, module, output, func(value string) []string {
		var found []string
		for _, ref := range graph.References(value) {
			candidates := slices.DeleteFunc(slices.Clone(s.nodes), func(n string) bool {
				a, err := graph.ParseAddress(n)
				return err != nil || a.Type != ref.Type || a.Name != ref.Name
			})
			if !exact {
				candidates = containing(s.nodes, ref.Type+"."+ref.Name)
			}
			if scoped {
				candidates = slices.DeleteFunc(candidates, func(n string) bool {
					return !lastModuleIs(graph.ModuleAddress(n), module)
				})
			}
			found = append(found, s.withKey(candidates, ref.Key)...)
		}
		return found
	})
	if !sameNames(faithful, nodes) {
		for _, id := range []enrich.Correction{enrich.KW10, enrich.KW88} {
			if s.Corrects(id) {
				s.MarkCorrected(id)
			}
		}
	}
	return nodes
}

// lastModuleIs reports whether a module path ends in a call of that name.
func lastModuleIs(path, name string) bool {
	path = withoutKeys(path)
	return path == "module."+name || strings.HasSuffix(path, ".module."+name)
}

// resourcesOfOutput finds the value of a module's output and returns what find
// makes of it.
func resourcesOfOutput(st *enrich.State, module, output string, find func(value string) []string) []string {
	var resources []string
	for file, blocks := range st.Outputs.All() {
		if !outputFileMatchesModule(file, module, st.ModuleSources) {
			continue
		}
		list, _ := blocks.(*graph.List)
		for _, item := range items(list) {
			block, _ := item.(*graph.Dict)
			if !block.Has(output) {
				continue
			}
			// Without a value there is no reference in the text either.
			value := graph.PyStr(block.GetDict(output).Get("value"))
			resources = append(resources, find(value)...)
			break
		}
	}
	return resources
}

// outputFileMatchesModule is output_file_matches_module: whether a source file
// belongs to a module, either because its path holds ";<module>;", as in the
// cache of remote modules, or because it is below the module's directory.
//
// Upstream quirk (KW-88): files of modules nested below that directory match too.
func outputFileMatchesModule(file, module string, sources *graph.Dict) bool {
	if strings.Contains(file, ";"+module+";") {
		return true
	}
	source, ok := sources.GetStr(module)
	return ok && strings.HasPrefix(file, graph.NormPath(source)+"/")
}
