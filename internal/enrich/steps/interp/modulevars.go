package interp

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// outputFileMatchesModule is output_file_matches_module: whether a source file
// belongs to a module call.
func outputFileMatchesModule(file, module string, sources *graph.Dict) (bool, error) {
	if strings.Contains(file, ";"+module+";") {
		return true, nil
	}
	source, ok := sources.Lookup(module)
	if !ok {
		return false, nil
	}
	folder, ok := source.(graph.Str)
	if !ok {
		return false, typeError("expected str, bytes or os.PathLike object, not %s", typeName(source))
	}
	return strings.HasPrefix(file, graph.NormPath(string(folder))+"/"), nil
}

// eachOutput calls f for the "value" of every output called name of a module.
// If f asks to stop, the rest of that file is skipped, but not other files.
func eachOutput(st *enrich.State, module, name string, f func(value graph.Value) (stop bool, err error)) error {
	all, err := required(st.Outputs, "all_output")
	if err != nil {
		return err
	}
	for file, v := range all.All() {
		if matches, err := outputFileMatchesModule(file, module, st.ModuleSources); err != nil {
			return err
		} else if !matches {
			continue
		}
		blocks, err := items(v)
		if err != nil {
			return err
		}
		for _, b := range blocks {
			block, err := asDict(b)
			if err != nil {
				return err
			}
			if !block.Has(name) {
				continue
			}
			value, err := getPath(block, name, "value")
			if err != nil {
				return err
			}
			if stop, err := f(value); err != nil {
				return err
			} else if stop {
				break
			}
		}
	}
	return nil
}

// outputText is _coerce_output_value. Unlike everywhere else, lists and objects
// become JSON.
func outputText(v graph.Value) string {
	switch v.(type) {
	case nil, *graph.List, *graph.Dict, *graph.Set:
		return string(graph.EncodeJSON(v, graph.JSONFormat{}))
	default:
		return graph.PyStr(v)
	}
}

// replaceModuleOutputs is replace_module_vars.
//
// Upstream quirk (KW-164): the module searched is the first one named in the *text*, not
// the one of the reference at hand. With references to two modules, the second
// is looked up in the first.
//
// Upstream quirk (KW-164): the name of an output ends at the first character that is not
// a letter or "_", so module.vpc.subnet1_id is looked up as "subnet".
//
// Upstream quirk (KW-164): an output that mentions a variable or local is not
// substituted; the unchanged text is resolved again instead, now in the scope
// of the module.
//
// Upstream quirk (KW-164): "module.<name>." is put before whatever the output holds, a
// plain value or a data source included.
//
// Upstream quirk (KW-164): ".*.id" is then removed everywhere in the text if there is a
// "[" anywhere in it.
func (r *resolver) replaceModuleOutputs(
	refs []string, value graph.Value, current string, depth int,
) (graph.Value, error) {
	s, ok := value.(graph.Str)
	if !ok { // a list of made-up data source values
		return value, nil
	}
	text := string(s)
	for _, ref := range refs {
		// Upstream quirk (KW-164): a module whose own name ends in "module" loses that
		// end when a dot follows: my_module is looked up as "my_".
		around := strings.Split(text, "module.")
		if len(around) < 2 {
			continue
		}
		module, _, _ := strings.Cut(around[1], ".")
		parts := strings.Split(ref, ".")
		if len(parts) < 2 {
			return nil, indexError("list")
		}
		output := graph.FindBetween(ref, parts[1]+".", " ")
		isResource := moduleResource.MatchString(ref)

		old := text
		err := eachOutput(r.st, module, output, func(v graph.Value) (bool, error) {
			var err error
			text, err = r.replaceOutput(text, ref, module, outputText(v), depth)
			return false, err
		})
		if err != nil {
			return nil, err
		}
		if text == old && !isResource {
			resource, ok, err := NewPlanResolver(r.st.Plan).Address(ref)
			switch {
			case err != nil:
				return nil, err
			case ok:
				text = strings.ReplaceAll(text, ref, resource)
			case IsHCLFunctionSuffix(ref):
				// The pattern caught a function call; leave it alone.
			default:
				text = strings.ReplaceAll(text, ref, `"UNKNOWN"`)
				r.warnf("Cannot resolve %s, assigning UNKNOWN value in module %s", ref, current)
			}
		}
		if strings.Contains(text, "[") && strings.Contains(text, "*.id") {
			text = graph.PyStrip(strings.ReplaceAll(text, ".*.id", ""))
		}
	}
	return graph.Str(text), nil
}

// replaceOutput replaces a reference by the content of one output.
func (r *resolver) replaceOutput(text, ref, module, output string, depth int) (string, error) {
	scoped := "module." + module + "." + ref
	if strings.Contains(ref, "module.") && !moduleResource.MatchString(ref) &&
		strings.Contains(ref, "[") && !strings.Contains(ref, "[*]") && strings.Contains(output, "*.id") {
		text = strings.ReplaceAll(text, ref, scoped)
		text = strings.ReplaceAll(text, ref, output)
		index := strings.ReplaceAll(graph.FindBetween(ref, "[", "]"), " ", "")
		text = strings.ReplaceAll(text, ".*.id", "["+index+"]")
		return graph.PyStrip(graph.StripVarCurlies(text)), nil
	}
	if (strings.Contains(output, "module.") && moduleResourceNoHyphen.MatchString(ref)) ||
		strings.Contains(output, "var.") || strings.Contains(output, "local.") {
		return r.resolve(text, module, depth+1)
	}
	// The original also asks that scoped is not in ref, which it never is.
	if !strings.Contains(text, scoped) {
		text = strings.ReplaceAll(text, ref, scoped)
	}
	text = strings.ReplaceAll(text, ref, output)
	return graph.CleanupCurlies(graph.RemoveTerraformFunctions(text)), nil
}

// injectModuleVariables is inject_module_variables: it resolves the arguments of
// module calls and stores them in variable_map.
//
// Upstream quirk (KW-165): this comes after the metadata is resolved, so nothing there
// profits. It does harm instead: lists in all_module are changed in place, and
// items without "var." become None, so later steps miss their references.
//
// Upstream quirk (KW-165): arguments are resolved with the variables of the root module,
// also for a call inside another module, and by exact name only.
func (r *resolver) injectModuleVariables() error {
	return eachCall(r.st, func(call string, params *graph.Dict) error {
		source, err := getItem(params, "source")
		if err != nil {
			return err
		}
		for name, value := range params.All() {
			if name != "depends_on" && strings.Contains(graph.PyStr(value), "module.") {
				text, err := handleModuleVars(graph.PyStr(value), r.st)
				if err != nil {
					return err
				}
				value = graph.Str(text)
			}
			if strings.Contains(graph.PyStr(value), "var.") {
				if value, err = r.replaceArgument(value, source); err != nil {
					return err
				}
			}
			if name == "source" || name == "version" {
				continue
			}
			vars, err := getItem(r.st.VariableMap, call)
			if err != nil {
				return err
			}
			d, err := asDict(vars)
			if err != nil {
				return err
			}
			d.Set(name, value)
		}
		return nil
	})
}

func (r *resolver) replaceArgument(value, source graph.Value) (graph.Value, error) {
	main, err := getItem(r.st.VariableMap, "main")
	if err != nil {
		return nil, err
	}
	list, ok := value.(*graph.List)
	if !ok {
		return replaceVariables(value, source, main, r.env.Options.TFVars)
	}
	for i, item := range list.Items {
		if list.Items[i], err = replaceVariables(item, source, main, r.env.Options.TFVars); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// replaceVariables is replace_variables of helpers.py. tfVars are the TF_VAR_
// environment variables, which win over variables that have a value.
//
// Upstream quirk (KW-165): the result is None if there is no variable in the text.
//
// Upstream quirk (KW-166): a variable without a value is skipped; the message for it is
// only reached when the value is the text "NOTFOUND".
func replaceVariables(v, source, variables graph.Value, tfVars map[string]string) (graph.Value, error) {
	if list, ok := source.(*graph.List); ok {
		first, err := firstItem(list)
		if err != nil {
			return nil, err
		}
		source = first
	}
	text := graph.PyStrip(graph.PyStr(v))
	refs := varRef.FindAllString(text, -1)
	if len(refs) == 0 {
		return nil, nil //nolint:nilnil // None
	}
	for _, ref := range refs {
		name := strings.TrimPrefix(ref, "var.")
		known, err := getItem(variables, name)
		if err != nil {
			continue
		}
		if graph.PyStr(known) == "" {
			text = strings.ReplaceAll(text, ref, `""`)
			continue
		}
		replacement := graph.PyStr(known)
		if fromEnv := tfVars[name]; fromEnv != "" {
			replacement = fromEnv
		}
		if replacement == "NOTFOUND" {
			file, ok := source.(graph.Str)
			if !ok {
				continue // making the message fails, and that is ignored
			}
			return nil, &ExitError{Message: "No variable value supplied for var." + name + " in " +
				baseName(dirName(string(file))) + "/" + baseName(string(file))}
		}
		text = strings.ReplaceAll(text, "${"+ref+"}", replacement)
		text = strings.ReplaceAll(text, ref, replacement)
	}
	return graph.Str(text), nil
}

// handleModuleVars is handle_module_vars: it replaces the first module output in
// an argument of a module call.
//
// Upstream quirk (KW-165): only the first reference is replaced, and by nothing if there
// is no such output. "$", "{" and "}" go in any case.
//
// Upstream quirk (KW-166): a splat over ids looks up the count of a node named like the
// whole expression, which cannot exist, and so raises KeyError.
func handleModuleVars(text string, st *enrich.State) (string, error) {
	parts := strings.Split(text, ".")
	if len(parts) < 2 {
		return "", indexError("list")
	}
	output := graph.FindBetween(text, parts[1]+".", " ")
	module := graph.FindBetween(text, parts[0]+".", ".")
	replacement := ""
	err := eachOutput(st, module, output, func(v graph.Value) (bool, error) {
		replacement = graph.PyStr(v)
		if !strings.Contains(replacement, "*.id") {
			return false, nil
		}
		if strings.Contains(text, "*.id") {
			if st.Meta == nil {
				return false, keyError("meta_data")
			}
			if st.Corrects(enrich.KW166) {
				st.MarkCorrected(enrich.KW166)
				return true, nil // all of them, as the output says
			}
			count, err := getPath(st.Meta, replacement, "count")
			replacement = graph.PyStr(count)
			return true, err
		}
		if strings.Contains(text, "[") && strings.Contains(text, "]") {
			index, err := parseInt(strings.ReplaceAll(graph.FindBetween(text, "[", "]"), " ", ""))
			if err != nil {
				return false, err
			}
			resource := strings.ReplaceAll(graph.StripVarCurlies(replacement), ".*.id", "")
			resource = graph.PyStrip(strings.ReplaceAll(resource, ".*", ""))
			replacement = "module." + module + "." + resource + "[" + index + "]"
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}
	if len(parts) >= 3 {
		ref := graph.PyStrip("module." + parts[1] + "." + parts[2])
		text = graph.CleanupCurlies(strings.ReplaceAll(text, ref, replacement))
	}
	return text, nil
}
