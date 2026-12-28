package stack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

// Mapping is a file that the user writes: it lists units and connects them. It
// is a YAML file of its own, or the section "stack" of a gocasso.yml:
//
//	units:                    # optional for a folder of Terragrunt units
//	  - id: network
//	    plan: network/plan.json      # terraform show -json
//	    graph: network/graph.dot     # terraform graph; optional
//	    source: network              # the code; optional
//	    depends_on: []               # other units; optional
//	remote_state:
//	  - data: network                # data.terraform_remote_state.network
//	    from: network                # the unit whose state that is
//	    unit: app                    # only in this unit; optional
//	wires:
//	  - to: app.subnet_id            # variable subnet_id of the unit app
//	    from: network.subnet_ids[0]  # output of the unit network
//
// In a wire, the id of the unit ends at the last dot that a unit's name can end
// at, so ids may have dots and slashes. Paths start from the folder of the file.
type Mapping struct {
	File  string
	Units []MappedUnit
	wires []mappedWire
	state []remoteState
}

// MappedUnit is an entry of "units".
type MappedUnit struct {
	ID                  UnitID
	Plan, Graph, Source string // absolute, or ""
	Deps                []UnitID
}

type mappedWire struct{ to, from string }

// ReadMapping reads a mapping file.
func ReadMapping(file string) (*Mapping, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file) //nolint:gosec // the user names it
	if err != nil {
		return nil, err
	}
	v, err := annot.DecodeYAML(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	m := &Mapping{File: file}
	d, ok := v.(*graph.Dict)
	if ok && d.Has("stack") {
		if d, ok = d.Get("stack").(*graph.Dict); !ok {
			return nil, fmt.Errorf("%s: stack must be a section with units, remote_state or wires", file)
		}
	}
	if !ok {
		return nil, fmt.Errorf("%s: the file must have units, remote_state or wires", file)
	}
	if err := m.read(d); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return m, nil
}

func (m *Mapping) path(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(filepath.Dir(m.File), p)
}

func (m *Mapping) read(d *graph.Dict) error {
	if err := onlyKeys("the file", d, "units", "remote_state", "wires"); err != nil {
		return err
	}
	entries := func(section string, keys []string, required int, visit func(where string, text map[string]string, d *graph.Dict) error) error {
		v := d.Get(section)
		if v == nil {
			return nil
		}
		list, ok := v.(*graph.List)
		if !ok {
			return fmt.Errorf("%s must be a list", section)
		}
		for i, item := range list.Items {
			where := fmt.Sprintf("entry %d of %s", i+1, section)
			entry, ok := item.(*graph.Dict)
			if !ok {
				return fmt.Errorf("%s must have %s", where, strings.Join(keys[:required], " and "))
			}
			if err := onlyKeys(where, entry, keys...); err != nil {
				return err
			}
			text := map[string]string{}
			for n, k := range keys {
				value := entry.Get(k)
				s, isText := value.(graph.Str)
				if value != nil && !isText && k != "depends_on" {
					return fmt.Errorf("%s: %s must be text", where, k)
				}
				if n < required && s == "" {
					return fmt.Errorf("%s has no %s", where, k)
				}
				text[k] = string(s)
			}
			if err := visit(where, text, entry); err != nil {
				return err
			}
		}
		return nil
	}
	err := entries("units", []string{"id", "plan", "graph", "source", "depends_on"}, 1, func(where string, text map[string]string, entry *graph.Dict) error {
		u := MappedUnit{ID: UnitID(text["id"]), Plan: m.path(text["plan"]), Graph: m.path(text["graph"]), Source: m.path(text["source"])}
		if slices.ContainsFunc(m.Units, func(o MappedUnit) bool { return o.ID == u.ID }) {
			return fmt.Errorf("%s: there are two units with the id %s", where, u.ID)
		}
		if v := entry.Get("depends_on"); v != nil {
			list, ok := v.(*graph.List)
			if !ok {
				return fmt.Errorf("%s: depends_on must be a list of units", where)
			}
			for _, item := range list.Items {
				id, ok := item.(graph.Str)
				if !ok {
					return fmt.Errorf("%s: depends_on must be a list of units", where)
				}
				u.Deps = append(u.Deps, UnitID(id))
			}
		}
		m.Units = append(m.Units, u)
		return nil
	})
	if err == nil {
		err = entries("remote_state", []string{"data", "from", "unit"}, 2, func(_ string, text map[string]string, _ *graph.Dict) error {
			m.state = append(m.state, remoteState{
				unit: UnitID(text["unit"]), data: remoteAddress(text["data"]), from: UnitID(text["from"]), file: filepath.Base(m.File),
			})
			return nil
		})
	}
	if err == nil {
		err = entries("wires", []string{"to", "from"}, 2, func(_ string, text map[string]string, _ *graph.Dict) error {
			m.wires = append(m.wires, mappedWire{text["to"], text["from"]})
			return nil
		})
	}
	return err
}

func onlyKeys(where string, d *graph.Dict, keys ...string) error {
	for k := range d.All() {
		if !slices.Contains(keys, k) {
			return fmt.Errorf("%s has %q; it can have %s", where, k, strings.Join(keys, ", "))
		}
	}
	return nil
}

// resolve finds the units that the mapping names in a stack.
func (m *Mapping) resolve(s *Stack) (*ManualWires, error) {
	has := func(id UnitID) error {
		if s.Unit(id) == nil {
			return fmt.Errorf("%s: there is no unit %q in the stack", m.File, id)
		}
		return nil
	}
	out := &ManualWires{remote: m.state}
	var errs []error
	for _, r := range m.state {
		errs = append(errs, has(r.from))
		if r.unit != "" {
			errs = append(errs, has(r.unit))
		}
	}
	for _, w := range m.wires {
		to, variable, err := s.split(w.to)
		if err == nil && len(variable) != 1 {
			err = fmt.Errorf("%q must be a unit and one variable", w.to)
		}
		errs = append(errs, wrap(m.File, err))
		from, output, err := s.split(w.from)
		errs = append(errs, wrap(m.File, err))
		if errors.Join(errs...) != nil {
			continue
		}
		out.wires = append(out.wires, Wire{
			To: to, Var: Input{Variable: variable[0].Name}, From: from, Output: output[0].Name, Path: output[1:],
			Origin: Origin{Source: "manual", File: filepath.Base(m.File)},
		})
	}
	return out, errors.Join(errs...)
}

func wrap(file string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", file, err)
}

// split takes the id of a unit off a text such as "live/app.subnet_ids[0]".
func (s *Stack) split(text string) (UnitID, hclexpr.Path, error) {
	var best UnitID
	for _, u := range s.Units {
		if strings.HasPrefix(text, string(u.ID)+".") && len(u.ID) > len(best) {
			best = u.ID
		}
	}
	if best == "" {
		return "", nil, fmt.Errorf("%q does not start with the id of a unit in the stack and a dot", text)
	}
	r, ok := hclexpr.ParseRef("x" + strings.TrimPrefix(text, string(best)))
	if !ok || r.Path.Names(1) == nil {
		return "", nil, fmt.Errorf("%q: what follows the unit is not a name", text)
	}
	return best, r.Path, nil
}
