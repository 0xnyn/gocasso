package interp

import (
	"errors"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// ErrVarfilesNotLoaded means that a fresh run has variable files but not their
// values. The reference reads the files at this point; here that is the job of
// whoever parses the source, who must set State.VarFileValues.
var ErrVarfilesNotLoaded = errors.New("varfile_list is set but varfile_values is not: variable files have not been parsed")

// loadVariables is get_variable_values: it fills variable_list, all variables
// by name, and variable_map, the variables of each module call.
//
// Upstream quirk (KW-173): names in the root module keep their case, those of modules
// and of variable_list are lower-cased, and all lookups are lower-cased, so
// var.VpcName is not found in the root module.
//
// Upstream quirk (KW-173): module folders are matched as plain substrings of the file
// path, so modules/bucket_logs also counts as modules/bucket. Variables of
// remote modules match nothing and are filed under main.
//
// Upstream quirk (KW-173): "source_dir" is stored among the variables.
//
// Upstream quirk (KW-173): arguments of a call are only added if module_source_dict is
// not empty.
func loadVariables(st *enrich.State, alreadyProcessed bool) error {
	if st.Variables.Len() == 0 {
		st.Variables = &graph.Dict{}
		st.Extras.Delete("all_variable")
	}
	list, byModule := &graph.Dict{}, &graph.Dict{}
	// module returns the variables of a module, new if there are none.
	module := func(name, sourceDir string) *graph.Dict {
		vars := byModule.GetDict(name)
		if vars.Len() == 0 {
			vars = &graph.Dict{}
			if sourceDir != "" {
				vars.Set("source_dir", graph.Str(sourceDir))
			}
			byModule.Set(name, vars)
		}
		return vars
	}

	for file, v := range st.Variables.All() {
		dir := parentDir(file)
		blocks, err := items(v)
		if err != nil {
			return err
		}
		for _, b := range blocks {
			block, err := asDict(b)
			if err != nil {
				return err
			}
			for name, definition := range block.All() {
				value, err := defaultValue(definition)
				if err != nil {
					return err
				}
				list.Set(lower(name), value)
				calls, err := callsBySubstring(file, st.ModuleSources)
				if err != nil {
					return err
				}
				if len(calls) == 0 {
					module("main", dir).Set(name, value)
				}
				for _, call := range calls {
					module(call, dir).Set(lower(name), value)
				}
			}
		}
	}
	if st.ModuleSources.Len() > 0 {
		// The values stay shared with all_module: injectModuleVariables changes
		// lists in place, and that shows in all three.
		err := eachCall(st, func(call string, params *graph.Dict) error {
			for name, value := range params.All() {
				list.Set(name, value)
				module(call, "").Set(name, value)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if st.Variables.Len() > 0 {
		overrides, err := varfileValues(st, alreadyProcessed)
		if err != nil {
			return err
		}
		for name, value := range overrides.All() {
			list.Set(lower(name), value)
			module("main", "").Set(lower(name), value)
		}
	}
	st.VariableList, st.VariableMap = list, byModule
	st.Extras.Delete("variable_list")
	st.Extras.Delete("variable_map")
	return nil
}

// defaultValue is the default of a variable block, a string in quotes, or "".
func defaultValue(definition graph.Value) (graph.Value, error) {
	has, err := contains(definition, "default")
	if err != nil {
		return nil, err
	}
	if !has {
		return graph.Str(""), nil
	}
	value, err := getItem(definition, "default")
	if s, ok := value.(graph.Str); ok {
		value = `"` + s + `"`
	}
	return value, err
}

func callsBySubstring(file string, sources *graph.Dict) ([]string, error) {
	var calls []string
	for call, source := range sources.All() {
		folder, ok := source.(graph.Str)
		if !ok {
			return nil, typeError("'in <string>' requires string as left operand, not %s", typeName(source))
		}
		if strings.Contains(file, string(folder)) {
			calls = append(calls, call)
		}
	}
	return calls, nil
}

func varfileValues(st *enrich.State, alreadyProcessed bool) (*graph.Dict, error) {
	if st.VarFileValues == nil {
		if !alreadyProcessed && st.VarFiles != nil && len(st.VarFiles.Items) > 0 {
			return nil, ErrVarfilesNotLoaded
		}
		return &graph.Dict{}, nil
	}
	return st.VarFileValues, nil
}

// eachCall calls f for every module call in all_module.
func eachCall(st *enrich.State, f func(call string, params *graph.Dict) error) error {
	all, err := required(st.Modules, "all_module")
	if err != nil {
		return err
	}
	for _, v := range all.All() {
		blocks, err := items(v)
		if err != nil {
			return err
		}
		for _, b := range blocks {
			block, err := asDict(b)
			if err != nil {
				return err
			}
			for call, v := range block.All() {
				params, err := asDict(v)
				if err != nil {
					return err
				}
				if err := f(call, params); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// extractLocals is extract_locals: it turns all_locals from lists by file into
// one dict per module.
//
// Upstream quirk (KW-174): the module comes from a ";name;" in the path, which only
// downloaded modules have. Locals of modules in local folders are filed under
// main, where equal names overwrite each other.
func extractLocals(st *enrich.State) error {
	byModule := &graph.Dict{}
	for file, v := range st.Locals.All() {
		module := "main"
		if parts := strings.Split(file, ";"); len(parts) > 1 {
			module = parts[1]
		}
		blocks, err := items(v)
		if err != nil {
			return err
		}
		for _, block := range blocks {
			if !graph.Truthy(byModule.Get(module)) {
				byModule.Set(module, block)
				continue
			}
			merged := &graph.Dict{}
			for _, part := range []graph.Value{byModule.Get(module), block} {
				locals, ok := part.(*graph.Dict)
				if !ok {
					return typeError("'%s' object is not a mapping", typeName(part))
				}
				for name, value := range locals.All() {
					merged.Set(name, value)
				}
			}
			byModule.Set(module, merged)
		}
	}
	st.Locals = byModule
	st.Extras.Delete("all_locals")
	return nil
}
