package overlay

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// StateID is the ID of the overlay that [ReadState] returns.
const StateID = "deployed"

// deployed is a resource instance in a state.
type deployed struct {
	address      string
	values, mask graph.Value
}

// ReadState reads a Terraform state: the output of terraform show -json, or a
// state file of format version 4, as terraform state pull prints it. The name
// is for messages. Each resource instance gets one fact with its attributes;
// data sources are left out, as they are not deployed.
//
// State holds secrets in plain text. The redactor learns those that the state
// marks and takes out all it recognises.
func ReadState(name string, data []byte, r *redact.Redactor) (Overlay, error) {
	v, err := graph.DecodeJSON(data)
	if err != nil {
		return Overlay{}, fmt.Errorf("%s is not a Terraform state: %w", name, err)
	}
	doc, ok := v.(*graph.Dict)
	if !ok {
		return Overlay{}, fmt.Errorf("%s is not a Terraform state", name)
	}
	var list []deployed
	switch version, _ := doc.Get("version").(graph.Int); {
	case doc.Has("resource_changes") || doc.Has("planned_values"):
		return Overlay{}, fmt.Errorf("%s is a plan, not a state: use the output of terraform show -json without a plan file, or of terraform state pull", name)
	case doc.Has("format_version"):
		values := doc.GetDict("values") // absent if nothing is deployed
		learnOutputs(r, values.GetDict("outputs"))
		list = shownState(values.GetDict("root_module"))
	case doc.GetList("resources") != nil && version == 4:
		learnOutputs(r, doc.GetDict("outputs"))
		if list, err = rawState(doc.GetList("resources")); err != nil {
			return Overlay{}, fmt.Errorf("%s: %w", name, err)
		}
	case doc.Has("version"):
		return Overlay{}, fmt.Errorf("%s is a state of format version %s; only version 4 can be read", name, graph.PyStr(doc.Get("version")))
	default:
		return Overlay{}, fmt.Errorf("%s is not a Terraform state", name)
	}
	for _, d := range list {
		r.Learn(d.values, d.mask)
		r.Study("", d.values)
	}
	o := Overlay{ID: StateID, Title: "Deployed", Source: name, Complete: true}
	for _, d := range list {
		attrs, _ := d.values.(*graph.Dict)
		clean := r.Attributes(attrs, d.mask)
		f := Fact{Address: d.address}
		keys := clean.Keys()
		slices.Sort(keys)
		for _, key := range keys {
			f.Rows = append(f.Rows, Row{Label: key, Value: clean.Get(key)})
		}
		o.Facts = append(o.Facts, f)
	}
	slices.SortStableFunc(o.Facts, func(a, b Fact) int { return cmp.Compare(a.Address, b.Address) })
	return o, nil
}

func shownState(root *graph.Dict) []deployed {
	var out []deployed
	for _, res := range moduleResources(root) {
		address, ok := res.GetStr("address")
		if mode, _ := res.GetStr("mode"); !ok || mode != "managed" || res.Has("deposed_key") {
			continue
		}
		out = append(out, deployed{address, res.Get("values"), res.Get("sensitive_values")})
	}
	return out
}

func rawState(resources *graph.List) ([]deployed, error) {
	var out []deployed
	for _, res := range dicts(resources) {
		if mode, _ := res.GetStr("mode"); mode != "managed" {
			continue
		}
		typ, hasType := res.GetStr("type")
		name, hasName := res.GetStr("name")
		if !hasType || !hasName {
			return nil, errors.New("a resource has no type or name")
		}
		base := typ + "." + name
		if module, _ := res.GetStr("module"); module != "" {
			base = module + "." + base
		}
		for _, inst := range dicts(res.GetList("instances")) {
			if inst.Get("deposed") != nil {
				continue // waiting to be destroyed; another instance took its place
			}
			a, err := graph.ParseAddress(base)
			if err != nil {
				return nil, err
			}
			switch key := inst.Get("index_key").(type) {
			case graph.Int:
				a.Key = graph.InstanceKey{Kind: graph.IntKey, Int: int(key)}
			case graph.Str:
				a.Key = graph.InstanceKey{Kind: graph.StringKey, Str: string(key)}
			}
			values := inst.Get("attributes")
			out = append(out, deployed{a.String(), values, pathMask(values, inst.GetList("sensitive_attributes"))})
		}
	}
	return out, nil
}

// pathMask turns the list of sensitive paths of a state file into a mask like
// those of terraform show -json.
//
// Upstream bug, fixed: a step into a list or map is written as {"type":
// "index", "value": {"value": 0, "type": "number"}}; the reference takes the
// inner object for the key, so what such a path marks stays visible.
func pathMask(values graph.Value, paths *graph.List) *graph.Dict {
	mask := &graph.Dict{}
	if paths == nil {
		return mask
	}
	for _, p := range paths.Items {
		steps, ok := p.(*graph.List)
		if !ok {
			steps = graph.NewList(p)
		}
		var keys []string
		for _, s := range dicts(steps) {
			v := s.Get("value")
			if inner, ok := v.(*graph.Dict); ok {
				v = inner.Get("value")
			}
			switch v := v.(type) {
			case graph.Str:
				keys = append(keys, string(v))
			case graph.Int:
				keys = append(keys, strconv.Itoa(int(v)))
			}
		}
		if len(keys) == 0 {
			continue
		}
		if len(keys) != len(steps.Items) || !exists(values, keys) {
			keys = keys[:1] // not understood: hide the whole attribute
		}
		mark(mask, keys)
	}
	return mask
}

func exists(v graph.Value, keys []string) bool {
	for _, key := range keys {
		switch c := v.(type) {
		case *graph.Dict:
			if !c.Has(key) {
				return false
			}
			v = c.Get(key)
		case *graph.List:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(c.Items) {
				return false
			}
			v = c.Items[i]
		default:
			return false
		}
	}
	return true
}

func mark(mask *graph.Dict, keys []string) {
	for ; len(keys) > 1; keys = keys[1:] {
		next, ok := mask.Get(keys[0]).(*graph.Dict)
		if !ok {
			if mask.Has(keys[0]) {
				return // marked as a whole
			}
			next = &graph.Dict{}
			mask.Set(keys[0], next)
		}
		mask = next
	}
	mask.Set(keys[0], graph.Bool(true))
}
