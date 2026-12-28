package overlay

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// Marks is what a plan says about the attributes of one resource instance: the
// shape of each value is that of the attributes, with true where it applies.
type Marks struct {
	// Sensitive marks what Terraform treats as a secret.
	Sensitive graph.Value
	// Unknown marks what is only known after apply.
	Unknown graph.Value
}

// PlanMarks returns the marks for all resources in the plan of a state, by
// Terraform address.
func PlanMarks(st *enrich.State) map[string]Marks {
	marks := map[string]Marks{}
	for _, rc := range changes(st) {
		if address, ok := rc.GetStr("address"); ok {
			c := rc.GetDict("change")
			marks[address] = Marks{Sensitive: c.Get("after_sensitive"), Unknown: c.Get("after_unknown")}
		}
	}
	return marks
}

func changes(st *enrich.State) []*graph.Dict {
	list := st.Plan.GetList("resource_changes")
	if list == nil {
		list = st.PlannedResources
	}
	return dicts(list)
}

// dicts returns the dicts in a list, which may be nil.
func dicts(l *graph.List) []*graph.Dict {
	if l == nil {
		return nil
	}
	var out []*graph.Dict
	for _, v := range l.Items {
		if d, ok := v.(*graph.Dict); ok {
			out = append(out, d)
		}
	}
	return out
}

// NewRedactor returns a redactor that knows the secrets in a state: whatever
// its plan or source marks as sensitive, and variables named like secrets. With
// show it hides nothing. For a state of strict mode it is the redactor of that,
// which hides everything that is not allowed, whatever show is.
func NewRedactor(st *enrich.State, show bool) *redact.Redactor {
	if s, _ := StrictOf(st); s != nil {
		return s.r
	}
	r := &redact.Redactor{Show: show}
	if show {
		return r
	}
	for _, rc := range changes(st) {
		c := rc.GetDict("change")
		r.Learn(c.Get("after"), c.Get("after_sensitive"))
		r.Learn(c.Get("before"), c.Get("before_sensitive"))
		r.Study("", c.Get("after"))
		r.Study("", c.Get("before"))
	}
	for _, part := range []string{"planned_values", "prior_state"} {
		values := st.Plan.GetDict(part)
		if part == "prior_state" {
			values = values.GetDict("values")
		}
		learnValues(r, values)
	}
	learnVariables(r, st)
	for _, nodes := range []*graph.Dict{st.OriginalMeta, st.Meta} {
		for _, attributes := range nodes.All() {
			r.Study("", attributes)
		}
	}
	studySource(r, st.Resources, 2)
	studySource(r, st.Data, 2)
	studySource(r, st.Modules, 1)
	studySource(r, st.Providers, 1)
	studySource(r, st.Locals, 0)
	return r
}

// studySource looks for secrets without a mark in the parsed code: files, or after
// step 2 modules, with blocks whose attributes are below so many labels.
func studySource(r *redact.Redactor, files *graph.Dict, labels int) {
	var block func(v graph.Value, labels int)
	block = func(v graph.Value, labels int) {
		d, ok := v.(*graph.Dict)
		if !ok || labels == 0 {
			r.Study("", v)
			return
		}
		for _, x := range d.All() {
			block(x, labels-1)
		}
	}
	for _, v := range files.All() {
		if l, ok := v.(*graph.List); ok {
			for _, x := range l.Items {
				block(x, labels)
			}
		} else {
			block(v, labels)
		}
	}
}

// learnValues reads a "values" part of Terraform's JSON, of a plan or a state.
func learnValues(r *redact.Redactor, values *graph.Dict) {
	learnOutputs(r, values.GetDict("outputs"))
	for _, res := range moduleResources(values.GetDict("root_module")) {
		r.Learn(res.Get("values"), res.Get("sensitive_values"))
		r.Study("", res.Get("values"))
	}
}

func learnOutputs(r *redact.Redactor, outputs *graph.Dict) {
	for name := range outputs.All() {
		if o := outputs.GetDict(name); graph.Truthy(o.Get("sensitive")) {
			r.Learn(o.Get("value"), graph.Bool(true))
		} else {
			r.Study(name, o.Get("value"))
		}
	}
}

// moduleResources returns the resources of a module and of all below it.
func moduleResources(module *graph.Dict) []*graph.Dict {
	out := dicts(module.GetList("resources"))
	for _, child := range dicts(module.GetList("child_modules")) {
		out = append(out, moduleResources(child)...)
	}
	return out
}

// learnVariables finds the values of sensitive variables: in the plan, and in
// what enrichment read from the source, where they end up in attributes that
// the plan's marks do not fit.
func learnVariables(r *redact.Redactor, st *enrich.State) {
	secret := declaredSecrets(st, func(value graph.Value) { learnSource(r, value) })
	values := st.Plan.GetDict("variables")
	for name := range values.All() {
		if secret[name] || redact.SecretName(name) {
			learnSource(r, values.GetDict(name).Get("value"))
		}
	}
	for name, v := range st.VarFileValues.All() {
		if secret[name] || redact.SecretName(name) {
			learnSource(r, v)
		}
	}
	for module := range st.VariableMap.All() {
		for name, v := range st.VariableMap.GetDict(module).All() {
			if secret[name] || redact.SecretName(name) {
				learnSource(r, v)
			}
		}
	}
}

// learnSource learns a value that may be in the form of the source, quoted.
func learnSource(r *redact.Redactor, v graph.Value) {
	s, ok := v.(graph.Str)
	if !ok {
		r.Learn(v, graph.Bool(true))
		return
	}
	text := strings.TrimSpace(string(s))
	if strings.HasPrefix(text, "${") || strings.Trim(text, `"`) == "UNKNOWN" {
		return // a reference, not a value
	}
	r.LearnText(strings.Trim(text, `"`))
}

// sensitiveVariables returns the names of variables that hold secrets.
func sensitiveVariables(st *enrich.State) map[string]bool {
	return declaredSecrets(st, func(graph.Value) {})
}

// declaredSecrets finds the declarations of variables that hold secrets, in the
// plan and in the source, and passes on their default values.
func declaredSecrets(st *enrich.State, value func(graph.Value)) map[string]bool {
	secret := map[string]bool{}
	declared := func(name string, d *graph.Dict) {
		if yes, ok := d.GetStr("sensitive"); graph.Truthy(d.Get("sensitive")) && (!ok || strings.Contains(yes, "true")) ||
			redact.SecretName(name) {
			secret[name] = true
			value(d.Get("default"))
		}
	}
	var modules func(m *graph.Dict)
	modules = func(m *graph.Dict) {
		vars := m.GetDict("variables")
		for name := range vars.All() {
			declared(name, vars.GetDict(name))
		}
		calls := m.GetDict("module_calls")
		for name := range calls.All() {
			modules(calls.GetDict(name).GetDict("module"))
		}
	}
	modules(st.Plan.GetDict("configuration").GetDict("root_module"))
	for file := range st.Variables.All() {
		for _, block := range dicts(st.Variables.GetList(file)) {
			for name := range block.All() {
				declared(name, block.GetDict(name))
			}
		}
	}
	return secret
}
