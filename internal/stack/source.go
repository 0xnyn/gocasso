package stack

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// folder is the parsed code of one folder, which is one module. A nil folder has
// nothing.
type folder struct {
	resources map[string]*graph.Dict // by type.name, data sources with "data."
	locals    map[string]graph.Value
	outputs   map[string]*graph.Dict
	calls     map[string]*graph.Dict
}

func (f *folder) resource(address string) *graph.Dict {
	if f == nil {
		return nil
	}
	return f.resources[address]
}

func (f *folder) local(name string) (graph.Value, bool) {
	if f == nil {
		return nil, false
	}
	v, ok := f.locals[name]
	return v, ok
}

func (f *folder) output(name string) (graph.Value, bool) {
	if f == nil {
		return nil, false
	}
	return f.outputs[name].Lookup("value")
}

func (f *folder) argument(call, name string) (graph.Value, bool) {
	if f == nil {
		return nil, false
	}
	return f.calls[call].Lookup(name)
}

// code is the parsed source of a unit by folder.
type code struct {
	folders map[string]*folder
	calls   *graph.Dict // module_source_dict: the folder of a call, by its bare name
}

func readFolders(source *graph.Dict) code {
	c := code{map[string]*folder{}, source.GetDict("module_source_dict")}
	each := func(key string, visit func(f *folder, block *graph.Dict)) {
		files := source.GetDict(key)
		for file := range files.All() {
			dir := path.Dir(filepath.ToSlash(filepath.Clean(file)))
			f := c.folders[dir]
			if f == nil {
				f = &folder{map[string]*graph.Dict{}, map[string]graph.Value{}, map[string]*graph.Dict{}, map[string]*graph.Dict{}}
				c.folders[dir] = f
			}
			for _, block := range dicts(files.GetList(file)) {
				visit(f, block)
			}
		}
	}
	blocks := func(prefix string) func(f *folder, block *graph.Dict) {
		return func(f *folder, block *graph.Dict) {
			for kind := range block.All() {
				named := block.GetDict(kind)
				for name := range named.All() {
					f.resources[prefix+kind+"."+name] = named.GetDict(name)
				}
			}
		}
	}
	each("all_resource", blocks(""))
	each("all_data", blocks("data."))
	each("all_locals", func(f *folder, block *graph.Dict) {
		for name, v := range block.All() {
			f.locals[name] = v
		}
	})
	each("all_output", func(f *folder, block *graph.Dict) {
		for name := range block.All() {
			f.outputs[name] = block.GetDict(name)
		}
	})
	each("all_module", func(f *folder, block *graph.Dict) {
		for name := range block.All() {
			f.calls[name] = block.GetDict(name)
		}
	})
	return c
}

// of finds the folder of a module, or nil. The code has to have every resource
// that the plan has for the module; else it is that of another version.
func (c code) of(m *module, codePath string) *folder {
	take := func(dir string) *folder {
		if f := c.folders[filepath.ToSlash(filepath.Clean(dir))]; f != nil && f.fits(m) {
			return f
		}
		return nil
	}
	if m.parent == nil {
		if codePath == "" {
			return nil
		}
		return take(codePath)
	}
	if from, ok := m.call.GetStr("source"); ok && strings.HasPrefix(from, ".") {
		if around := c.dirOf(m.parent, codePath); around != "" {
			if f := take(filepath.Join(around, from)); f != nil {
				return f
			}
		}
	}
	if dir, ok := c.calls.GetStr(m.name); ok {
		if f := take(dir); f != nil {
			return f
		}
	}
	// Downloaded modules are in folders with the name of the call in them; see
	// package getter. Modules in different places can have calls of one name.
	var found *folder
	for dir, f := range c.folders {
		if strings.Contains(dir+"/", ";"+m.name+";/") && f.fits(m) {
			if found != nil {
				return nil
			}
			found = f
		}
	}
	return found
}

func (c code) dirOf(m *module, codePath string) string {
	if m.parent == nil {
		return codePath
	}
	for dir, f := range c.folders {
		if f == m.source && f != nil {
			return dir
		}
	}
	return ""
}

func (f *folder) fits(m *module) bool {
	for _, block := range dicts(m.conf.GetList("resources")) {
		mode, _ := block.GetStr("mode")
		if address, _ := blockAddress(block); (mode == "managed" || mode == "data") && f.resources[address] == nil {
			return false
		}
	}
	return true
}
