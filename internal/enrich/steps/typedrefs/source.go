package typedrefs

import (
	"path"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// folder is the parsed code of one folder, which is one module.
type folder struct {
	resources map[string]*graph.Dict // type.name to the block
	prefixed  map[string]*graph.Dict // module.<call>.type.name, in a dump from after step 1
	locals    map[string]graph.Value
	outputs   map[string]*graph.Dict
	calls     map[string]*graph.Dict // arguments of the module calls
}

func readFolders(st *enrich.State) map[string]*folder {
	folders := map[string]*folder{}
	// each visits the blocks of all files.
	each := func(files *graph.Dict, visit func(f *folder, block *graph.Dict)) {
		for file, v := range files.All() {
			dir := path.Dir(graph.NormPath(file))
			f := folders[dir]
			if f == nil {
				f = &folder{
					resources: map[string]*graph.Dict{}, prefixed: map[string]*graph.Dict{}, locals: map[string]graph.Value{},
					outputs: map[string]*graph.Dict{}, calls: map[string]*graph.Dict{},
				}
				folders[dir] = f
			}
			list, _ := v.(*graph.List)
			if list == nil {
				continue
			}
			for _, item := range list.Items {
				if block, ok := item.(*graph.Dict); ok {
					visit(f, block)
				}
			}
		}
	}
	each(st.Resources, func(f *folder, block *graph.Dict) {
		for typ := range block.All() {
			for name, v := range block.GetDict(typ).All() {
				body, ok := v.(*graph.Dict)
				switch {
				case !ok:
				case strings.HasPrefix(name, "module."):
					f.prefixed[name] = body
				default:
					f.resources[typ+"."+name] = body
				}
			}
		}
	})
	each(st.Locals, func(f *folder, block *graph.Dict) {
		for name, v := range block.All() {
			f.locals[name] = v
		}
	})
	each(st.Outputs, func(f *folder, block *graph.Dict) {
		for name := range block.All() {
			f.outputs[name] = block.GetDict(name)
		}
	})
	each(st.Modules, func(f *folder, block *graph.Dict) {
		for name := range block.All() {
			f.calls[name] = block.GetDict(name)
		}
	})
	return folders
}

// block returns the source of a resource, or nil.
func (f *folder) block(call, typ, name string) *graph.Dict {
	if f == nil {
		return nil
	}
	if b := f.resources[typ+"."+name]; b != nil {
		return b
	}
	return f.prefixed["module."+call+"."+typ+"."+name]
}

// module is one module call, or the root module.
type module struct {
	name   string // of the call
	parent *module
	path   string // module.a.module.b
	plan   *graph.Dict
	call   *graph.Dict // in the plan
	source *folder
	dir    string
	calls  map[string]*module
}

// arguments returns those of the call in the source.
func (m *module) arguments() *graph.Dict {
	if m.parent == nil || m.parent.source == nil {
		return nil
	}
	return m.parent.source.calls[m.name]
}

// tree puts the modules of the plan together with their folders. Without a
// configuration in the plan it goes by the calls in the source.
type tree struct {
	st      *enrich.State
	folders map[string]*folder
	dirs    []string // sorted
	planned bool
}

func readModules(st *enrich.State) (*module, bool) {
	t := &tree{st: st, folders: readFolders(st)}
	for dir := range t.folders {
		t.dirs = append(t.dirs, dir)
	}
	slices.Sort(t.dirs)
	config := st.Plan.GetDict("configuration").GetDict("root_module")
	t.planned = config.Len() > 0
	root := &module{plan: config, dir: t.rootDir(config)}
	t.fill(root, 0)
	return root, t.planned
}

// maxNesting ends the reading of a source whose modules call each other.
const maxNesting = 32

func (t *tree) fill(m *module, depth int) {
	m.source = t.folders[m.dir]
	m.calls = map[string]*module{}
	add := func(name string, call *graph.Dict) {
		if m.calls[name] != nil || depth > maxNesting {
			return
		}
		child := &module{name: name, parent: m, call: call, plan: call.GetDict("module"), path: joinPath(m.path, "module."+name)}
		child.dir = t.childDir(m, child)
		m.calls[name] = child
		t.fill(child, depth+1)
	}
	calls := m.plan.GetDict("module_calls")
	for name := range calls.All() {
		add(name, calls.GetDict(name))
	}
	if !t.planned && m.source != nil {
		for name := range m.source.calls {
			add(name, nil)
		}
	}
}

func joinPath(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

// rootDir returns the folder of the root module: the code path if there are
// files in it, else the folder that has most of what the plan has.
func (t *tree) rootDir(config *graph.Dict) string {
	paths := []graph.Value{t.st.CodePath}
	if l, ok := t.st.CodePath.(*graph.List); ok {
		paths = l.Items
	}
	for _, p := range paths {
		if s, ok := p.(graph.Str); ok && t.folders[graph.NormPath(string(s))] != nil {
			return graph.NormPath(string(s))
		}
	}
	return t.best(t.dirs, "", config)
}

// best returns the folder that has most of the resources and calls of a module
// in the plan, or "" if none has any.
func (t *tree) best(dirs []string, call string, config *graph.Dict) string {
	if len(dirs) == 1 {
		return dirs[0]
	}
	found, most := "", 0
	for _, dir := range dirs {
		f, n := t.folders[dir], 0
		if list := config.GetList("resources"); list != nil {
			for _, item := range list.Items {
				r, _ := item.(*graph.Dict)
				typ, _ := r.GetStr("type")
				name, _ := r.GetStr("name")
				if f.block(call, typ, name) != nil {
					n++
				}
			}
		}
		for name := range config.GetDict("module_calls").All() {
			if f.calls[name] != nil {
				n++
			}
		}
		if n > most {
			found, most = dir, n
		}
	}
	return found
}

// childDir returns the folder of a called module, or "".
func (t *tree) childDir(m, child *module) string {
	source, _ := child.arguments().GetStr("source")
	if source == "" {
		source, _ = child.call.GetStr("source")
	}
	if strings.HasPrefix(source, ".") {
		if m.dir == "" {
			return ""
		}
		if dir := graph.NormPath(m.dir + "/" + source); t.folders[dir] != nil {
			return dir
		}
	}
	// A module from elsewhere is in a cache folder that is named after the call.
	var cached []string
	_, subfolder, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(source, "https://"), "git::https://"), "//")
	subfolder, _, _ = strings.Cut(subfolder, "?")
	for _, dir := range t.dirs {
		if strings.Contains(dir+"/", ";"+child.name+";/") && (subfolder == "" || strings.HasSuffix(dir, "/"+subfolder)) {
			cached = append(cached, dir)
		}
	}
	if len(cached) > 0 {
		return t.best(cached, child.name, child.plan)
	}
	if known, ok := t.st.ModuleSources.GetStr(child.name); ok && t.folders[graph.NormPath(known)] != nil {
		return graph.NormPath(known)
	}
	return ""
}
