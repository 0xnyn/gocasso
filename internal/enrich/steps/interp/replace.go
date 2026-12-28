package interp

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// mockData is an entry of DATA_REPLACEMENTS.
type mockData struct {
	ref    string
	values []string
}

// dataReplacements is DATA_REPLACEMENTS: made-up values for data sources.
//
// Upstream quirk (KW-169): "data.aws_availability_zones_names" is not how anyone refers
// to the names of zones, so the usual reference becomes "UNKNOWN".
func dataReplacements() []mockData {
	return []mockData{
		{"data.aws_availability_zones_names", []string{"us-east-1a", "us-east-1b", "us-east-1c"}},
		{"data.aws_subnet_ids", []string{"subnet-a", "subnet-b", "subnet-c"}},
		{"data.aws_vpc_ids", []string{"vpc-a", "vpc-b", "vpc-c"}},
		{"data.aws_security_group_ids", []string{"sg-a", "sg-b", "sg-c"}},
	}
}

// replaceData is replace_data_values. The result is a list if the text was a
// single reference, else a string.
//
// Upstream quirk (KW-169): a reference without a made-up value becomes "UNKNOWN" only
// while nothing has been replaced yet; later ones have to wait for the next
// pass.
func replaceData(refs []string, text string) graph.Value {
	whole := strings.HasPrefix(text, "${data.") && len(refs) == 1
	value := text
	var list *graph.List
	for _, ref := range refs {
		for _, mock := range dataReplacements() {
			if !strings.Contains(ref, mock.ref) {
				continue
			}
			names := graph.NewStrList(mock.values...)
			if whole {
				list = names
			} else {
				value = strings.ReplaceAll(value, ref, graph.PyStr(names))
			}
		}
		if list == nil && value == text {
			value = strings.ReplaceAll(value, ref, `"UNKNOWN"`)
		}
	}
	if list != nil {
		return list
	}
	return graph.Str(value)
}

// replaceLocals is replace_local_values.
//
// Upstream quirk (KW-68): if the project has no locals, anything that looks like one,
// such as "db.local.example.com", ends the program.
//
// Upstream quirk (KW-170): a local that main does not have becomes None, but if main has
// no locals at all it stays, without a warning.
//
// Upstream quirk (KW-170): attributes and indexes are part of the name looked up, so
// local.tags.x and local.zones[0] are never found.
func (r *resolver) replaceLocals(refs []string, value graph.Value, module string) (graph.Value, error) {
	for _, ref := range refs {
		text := graph.PyStr(value)
		parts := strings.Split(ref, "local.")
		if len(parts) < 2 {
			return nil, indexError("list")
		}
		name := graph.Cleanup(parts[1])
		all, err := required(r.st.Locals, "all_locals")
		if err != nil {
			return nil, err
		}
		if all.Len() == 0 && r.st.Corrects(enrich.KW68) {
			r.st.MarkCorrected(enrich.KW68)
			continue // it is some text, not a local
		}
		if all.Len() == 0 {
			return nil, &ExitError{Message: "Cannot find definition for local var " + ref}
		}
		for _, scope := range []string{module, "main"} {
			if scope == "main" && !graph.Truthy(all.Get("main")) {
				break
			}
			if !all.Has(scope) {
				continue
			}
			locals, err := asDict(all.Get(scope))
			if err != nil {
				return nil, err
			}
			if local, ok := locals.Lookup(name); ok {
				text = strings.Replace(text, ref, graph.PyStr(local), 1)
				break
			}
			if scope == "main" {
				text = strings.ReplaceAll(text, ref, "None")
				r.warnf("Cannot resolve %s, assigning empty value in module %s", ref, module)
				break
			}
		}
		value = graph.Str(text)
	}
	return value, nil
}

// replaceVars is replace_var_values. The result is not a string if the text was
// one reference to a variable that is not.
//
// Upstream quirk (KW-67): a variable whose value mentions a variable of its own
// name, as in the usual name = var.name of a module call, becomes "UNKNOWN".
//
// Upstream quirk (KW-171): a name that is not a variable of the module is searched, as a
// substring of names and values, in all modules, and the first module that has
// it anywhere gives the value: another module's, or None.
//
// Upstream quirk (KW-171): in both cases the remaining references are left for the next
// pass.
//
// Upstream quirk (KW-172): whether the variable is used as an object is decided by
// looking for its name in all object references, so var.name takes
// var.db.name_prefix for its own.
//
// Upstream quirk (KW-172): a value is put in quotes unless it has some or starts with
// "[", so an object becomes a quoted text.
func (r *resolver) replaceVars(refs, objectRefs []string, value graph.Value, module string) (graph.Value, error) {
	if module == "" {
		module = "main"
	}
	for _, ref := range refs {
		text := graph.PyStr(value)
		parts := strings.Split(lower(ref), "var.")
		if len(parts) < 2 {
			return nil, indexError("list")
		}
		name := strings.NewReplacer("}", "", " ", "", ".", "").Replace(parts[1])
		all, err := required(r.st.VariableMap, "variable_map")
		if err != nil {
			return nil, err
		}
		if !all.Has(module) {
			return graph.Str(text), nil
		}
		vars, err := asDict(all.Get(module))
		if err != nil {
			return nil, err
		}
		if v, ok := vars.Lookup(name); ok {
			if strings.Contains(graph.PyStr(v), "var."+name) {
				if caller := r.callerOf(module); caller != module && r.st.Corrects(enrich.KW67) {
					r.st.MarkCorrected(enrich.KW67)
					outside, err := r.resolve(graph.PyStr(v), caller, 1)
					if err != nil {
						return nil, err
					}
					return graph.Str(strings.Replace(text, ref, outside, 1)), nil
				}
				return graph.Str(strings.Replace(text, ref, `"UNKNOWN"`, 1)), nil
			}
			if text, err = replaceKnownVar(text, ref, name, v, objectRefs); err != nil {
				return nil, err
			}
			value = graph.Str(text)
			continue
		}
		if r.st.Corrects(enrich.KW171) {
			replacement, err := r.unknownVar(all, module, name)
			if err != nil {
				return nil, err
			}
			value = graph.Str(strings.Replace(text, ref, replacement, 1))
			continue
		}
		if owners := graph.ListOfParentsIn(all, name, false); len(owners) > 0 {
			// The module itself comes first if it is among them.
			owner := owners[0]
			for _, o := range owners {
				if o == module {
					owner = o
				}
			}
			other, err := asDict(all.Get(owner))
			if err != nil {
				return nil, err
			}
			return graph.Str(strings.Replace(text, ref, graph.PyStr(other.Get(name)), 1)), nil
		}
		if r.st.VariableList == nil {
			return nil, keyError("variable_list")
		}
		value = graph.Str(text)
		if v, ok := r.st.VariableList.Lookup(name); ok {
			if graph.PyStrip(text) == ref {
				value = v
			} else {
				value = graph.Str(strings.Replace(text, ref, graph.PyStr(v), 1))
			}
		}
		if !graph.Truthy(value) {
			return nil, &ExitError{Message: "No variable value supplied for " + ref +
				" but it is referenced in module " + module}
		}
	}
	return value, nil
}

// callerOf returns the module that calls a module: the one whose file has the
// call, or main.
func (r *resolver) callerOf(module string) string {
	for file, calls := range r.st.Modules.All() {
		list, _ := calls.(*graph.List)
		if list == nil {
			continue
		}
		for _, item := range list.Items {
			if call, _ := item.(*graph.Dict); call.Has(module) {
				if callers := moduleCallsForFile(file, r.st.ModuleSources); len(callers) > 0 {
					return callers[0]
				}
				return "main"
			}
		}
	}
	return "main"
}

// unknownVar corrects KW-171: a variable that its module does not have under
// that very name is looked up without regard to case, then in the root module,
// where those of remote modules are filed, and is unknown otherwise.
func (r *resolver) unknownVar(all *graph.Dict, module, name string) (string, error) {
	found := `"UNKNOWN"`
search:
	for _, scope := range []string{module, "main"} {
		vars, err := asDict(all.Get(scope))
		if err != nil {
			if scope == "main" && !all.Has(scope) {
				break
			}
			return "", err
		}
		for key, v := range vars.All() {
			if lower(key) == name && !strings.Contains(graph.PyStr(v), "var."+name) {
				found = `"` + strings.Trim(graph.PyStr(v), `"`) + `"`
				break search
			}
		}
	}
	faithful := ""
	if owners := graph.ListOfParentsIn(all, name, false); len(owners) > 0 {
		faithful = strings.Trim(graph.PyStr(all.GetDict(owners[0]).Get(name)), `"`)
	}
	if strings.Trim(found, `"`) != faithful {
		r.st.MarkCorrected(enrich.KW171)
	}
	return found, nil
}

// replaceKnownVar replaces a variable whose value is v.
func replaceKnownVar(text, ref, name string, v graph.Value, objectRefs []string) (string, error) {
	isObject := false
	for _, objectRef := range objectRefs {
		if strings.Contains(objectRef, name) {
			ref, isObject = objectRef, true
		}
	}
	object, isDict := v.(*graph.Dict)
	once := strings.Count(text, name) < 2
	var replacement string
	switch {
	case once && isObject && isDict:
		parts := strings.Split(ref, ".")
		if len(parts) < 3 {
			return "", indexError("list")
		}
		// Upstream quirk (KW-172): a key the object lacks gives the whole object.
		field, ok := object.Lookup(parts[2])
		if !ok {
			field = object
		}
		replacement = graph.PyStr(field)
		if _, isStr := field.(graph.Str); isStr &&
			!strings.HasPrefix(replacement, "[") && !strings.HasPrefix(replacement, "{") {
			replacement = `"` + replacement + `"`
		}
	case once && (!isObject || graph.PyEqual(v, graph.Str(""))):
		replacement = graph.PyStr(v)
		if !strings.Contains(replacement, `"`) && !strings.HasPrefix(replacement, "[") {
			replacement = `"` + replacement + `"`
		}
	default:
		// Upstream quirk (KW-172): also taken when the name merely occurs twice in the
		// text, as with var.name and var.name_prefix; then nothing is quoted.
		replacement = graph.PyStr(v) + " "
	}
	return strings.Replace(text, ref, replacement, 1), nil
}
