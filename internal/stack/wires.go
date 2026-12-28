package stack

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/units"
)

// TerragruntWires reads wires from the inputs and dependency blocks of
// terragrunt.hcl.
type TerragruntWires struct {
	root    string // for the names of files
	configs map[UnitID]*units.Config
	byDir   map[string]UnitID
}

// Feed implements [Wires].
func (t *TerragruntWires) Feed(unit UnitID, in Input) ([]Wire, bool) {
	c := t.configs[unit]
	if c == nil || in.Variable == "" {
		return nil, false
	}
	fed := c.Feed(in.Variable, in.Path)
	var wires []Wire
	unnamed := func(dependency, reason string) {
		if id, ok := t.dependency(c, dependency); ok {
			wires = append(wires, Wire{
				To: unit, Var: in, From: id, Reason: reason,
				Origin: Origin{Source: "terragrunt", File: relative(t.root, filepath.Join(c.Dir, units.ConfigName))},
			})
		}
	}
	for _, o := range fed.Outputs {
		id, ok := t.dependency(c, o.Dependency)
		if !ok {
			continue // reported when the units were read
		}
		wires = append(wires, Wire{
			To: unit, Var: in, From: id, Output: o.Name, Path: o.Path, Assumed: o.Assumed,
			Origin: Origin{Source: "terragrunt", File: relative(t.root, o.File), Line: o.Line},
		})
	}
	for _, d := range fed.Unnamed {
		unnamed(d, "the name of the output is computed")
	}
	return wires, true
}

func (t *TerragruntWires) dependency(c *units.Config, name string) (UnitID, bool) {
	d, ok := c.Dependency(name)
	if !ok || d.Dir == "" {
		return "", false
	}
	return t.id(d.Dir), true
}

func (t *TerragruntWires) id(dir string) UnitID {
	if id, ok := t.byDir[dir]; ok {
		return id
	}
	return UnitID(relative(t.root, dir)) // a unit outside of the stack
}

func relative(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil {
		path = rel
	}
	return filepath.ToSlash(path)
}

// ManualWires are wires that the user lists, and with them the units that
// terraform_remote_state data sources read; see [Mapping].
type ManualWires struct {
	wires  []Wire
	remote []remoteState
}

type remoteState struct {
	unit UnitID // "" is any
	data string // address, or the name alone
	from UnitID
	file string
	// matched is set if the unit was found by its backend.
	matched bool
}

// Feed implements [Wires].
func (m *ManualWires) Feed(unit UnitID, in Input) ([]Wire, bool) {
	if in.RemoteState != "" {
		return m.state(unit, in)
	}
	var found []Wire
	for _, w := range m.wires {
		if w.To == unit && w.Var.Variable == in.Variable {
			w.Path = w.Path.Join(in.Path)
			w.Var = in
			found = append(found, w)
		}
	}
	return found, len(found) > 0
}

func (m *ManualWires) state(unit UnitID, in Input) ([]Wire, bool) {
	for _, r := range m.remote {
		if r.unit != "" && r.unit != unit || r.data != in.RemoteState && !strings.HasSuffix(in.RemoteState, ".terraform_remote_state."+r.data) {
			continue
		}
		w := Wire{To: unit, Var: in, From: r.from, Origin: Origin{Source: "terraform_remote_state", File: r.file}}
		if r.matched {
			w.Origin.Source += " (same backend)"
		}
		if name := in.Path.Names(1); name != nil {
			w.Output, w.Path = name[0], in.Path[1:]
		} else {
			w.Reason = "it uses all outputs of the state"
		}
		return []Wire{w}, true
	}
	return nil, false
}

// backend is where the state of a root module is.
type backend struct {
	kind   string
	config map[string]string
}

// identity are the settings that tell one state from another in a backend. All
// have to be there; the other settings only say how to get to it.
func identity(kind string) []string {
	switch kind {
	case "s3":
		return []string{"bucket", "key"}
	case "gcs":
		return []string{"bucket", "prefix"}
	case "azurerm":
		return []string{"storage_account_name", "container_name", "key"}
	case "local":
		return []string{"path"}
	case "http":
		return []string{"address"}
	case "consul":
		return []string{"address", "path"}
	}
	return nil
}

// same reports whether two backends certainly hold the same state.
func (b backend) same(o backend) bool {
	keys := identity(b.kind)
	return b.kind == o.kind && len(keys) > 0 && !slices.ContainsFunc(keys, func(k string) bool {
		return b.config[k] == "" || b.config[k] != o.config[k]
	})
}

// constants returns the texts among the settings of a backend. A path is made
// absolute.
func newBackend(kind string, settings *graph.Dict, dir string) backend {
	b := backend{kind, map[string]string{}}
	for name, v := range settings.All() {
		if s, ok := v.(graph.Str); ok && !strings.Contains(string(s), "${") {
			b.config[name] = string(s)
		}
	}
	if kind == "local" {
		if b.config["path"] == "" && !settings.Has("path") {
			b.config["path"] = "terraform.tfstate"
		}
		if path := b.config["path"]; path != "" && !filepath.IsAbs(path) && dir != "" {
			b.config["path"] = filepath.Join(dir, path)
		}
	}
	return b
}

// ownBackend reads the backend block in the code of a unit. Without one, the
// state is a file beside the code.
func ownBackend(u *Unit) (backend, bool) {
	if u.CodePath == "" {
		return backend{}, false
	}
	files, err := filepath.Glob(filepath.Join(globEscape(u.CodePath), "*.tf"))
	if err != nil || len(files) == 0 {
		return backend{}, false
	}
	for _, file := range files {
		text, err := readText(file)
		if err != nil {
			return backend{}, false
		}
		parsed, err := pyhcl2.Parse(text)
		if err != nil {
			if strings.Contains(text, "backend") || strings.Contains(text, "cloud") {
				return backend{}, false
			}
			continue
		}
		for _, block := range dicts(parsed.GetList("terraform")) {
			if block.Has("cloud") {
				return backend{}, false
			}
			for _, b := range dicts(block.GetList("backend")) {
				for kind := range b.All() {
					return newBackend(kind, b.GetDict(kind), u.CodePath), true
				}
			}
		}
	}
	return newBackend("local", &graph.Dict{}, u.CodePath), true
}

// matchBackends finds the units that terraform_remote_state data sources read by
// their backends. It takes only what is certain: all settings that name the
// state are plain text on both sides, and exactly one unit has them.
func matchBackends(s *Stack) *ManualWires {
	own := map[UnitID]backend{}
	for _, u := range s.Units {
		if b, ok := ownBackend(u); ok {
			own[u.ID] = b
		}
	}
	m := &ManualWires{}
	for _, u := range s.Units {
		if u.Plan == nil {
			continue
		}
		for _, mod := range u.configuration().modules {
			for _, block := range dicts(mod.conf.GetList("resources")) {
				if kind, _ := block.GetStr("type"); kind != "terraform_remote_state" {
					continue
				}
				address, _ := blockAddress(block)
				expressions := block.GetDict("expressions")
				kind, _ := expressions.GetDict("backend").GetStr("constant_value")
				settings := expressions.GetDict("config").GetDict("constant_value")
				if settings == nil {
					continue
				}
				if !settings.Has("path") && kind == "local" {
					continue
				}
				wanted := newBackend(kind, settings, cmpDir(u))
				var found []UnitID
				for _, other := range s.Units {
					if b, ok := own[other.ID]; ok && other.ID != u.ID && b.same(wanted) {
						found = append(found, other.ID)
					}
				}
				if len(found) == 1 {
					m.remote = append(m.remote, remoteState{unit: u.ID, data: join(mod.path, address), from: found[0], matched: true})
				}
			}
		}
	}
	return m
}

func cmpDir(u *Unit) string {
	if u.CodePath != "" {
		return u.CodePath
	}
	return u.Dir
}

func remoteAddress(name string) string {
	if strings.Contains(name, "data.") {
		return name
	}
	return "data.terraform_remote_state." + name
}
