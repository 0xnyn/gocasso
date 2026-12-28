package overlay_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
)

const (
	markedKey = "Tr0ub4dor-and-3"
	tokenKey  = "ghp_FAKEfake0123456789FAKEfake0123456789" //nolint:gosec // G101: made up
)

// stateWithKeys has secrets as keys wherever a plan, the code and the settings can
// have maps. One is marked by the plan, the other has the form of a token.
func stateWithKeys(t *testing.T) (*enrich.State, *graph.Dict) {
	t.Helper()
	maps := fmt.Sprintf(`{%q:"one",%q:"two","Team":"shop","list":[{%q:{%q:"x"}}]}`, markedKey, tokenKey, tokenKey, markedKey)
	change := fmt.Sprintf(`{"address":"aws_db_instance.a","mode":"managed","type":"aws_db_instance","name":"a","change":{"actions":["update"],
		"before":{"password":%q,"tags":{%q:"was"}},"after":{"password":%q,"tags":%s},
		"before_sensitive":{"password":true},"after_sensitive":{"password":true,"tags":{%q:false}},"after_unknown":{"tags":{"new-%s":true}}}}`,
		markedKey, markedKey, markedKey, maps, markedKey, markedKey)
	text := fmt.Sprintf(`{"tf_resources_created":[%s],"plandata":{"resource_changes":[%s],
		"output_changes":{"o":{"actions":["create"],"before":null,"after":%s,"after_unknown":false}},
		"planned_values":{"outputs":{"o":{"value":%s}},"root_module":{"resources":[{"address":"aws_db_instance.a","values":{"tags":%s}}]}},
		"variables":{"v":{"value":%s}},
		"configuration":{"root_module":{"resources":[{"expressions":{"tags":{"constant_value":%s}}}]}}},
		"all_resource":{},"original_graphdict":{"aws_db_instance.a":[]},"original_metadata":{"aws_db_instance.a":{"tags":%s,"count":1,"extra":"${merge(var.t, {%s = 1, \"%s\" = 2}, local.m[\"%s\"])}"}},
		"all_locals":{"main.tf":[{"m":%s}]},"varfile_values":{"v":%s},"variable_map":{"main":{"v":%s}},"annotations":{"update":{"aws_db_instance.a":%s}}}`,
		change, change, maps, maps, maps, maps, maps, maps, tokenKey, tokenKey, markedKey, maps, maps, maps, maps)
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromReplay(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	return st, v.(*graph.Dict)
}

func TestDumpHidesKeys(t *testing.T) {
	t.Parallel()
	st, data := stateWithKeys(t)
	encode := func(d *graph.Dict) string { return string(graph.EncodeJSON(d, graph.JSONFormat{Indent: 4})) }
	plain, dump := encode(data), encode(overlay.NewDumpRedactor(st).Redact(data))
	for _, s := range []string{markedKey, tokenKey} {
		if !strings.Contains(plain, s) {
			t.Fatalf("%s is not in the state", s)
		}
		for rest := dump; ; {
			i := strings.Index(rest, s)
			if i < 0 {
				break
			}
			t.Errorf("the dump has %s: %.300s", s, rest[max(0, i-150):])
			rest = rest[i+len(s):]
		}
	}
	// No item is lost, and what is not secret stays.
	for _, s := range []string{`"(sensitive)"`, `"(sensitive 2)"`, `"Team": "shop"`, "merge(var.t"} {
		if !strings.Contains(dump, s) {
			t.Errorf("the dump lacks %s", s)
		}
	}
	if again := encode(overlay.NewDumpRedactor(st).Redact(data)); again != dump {
		t.Error("two dumps differ")
	}
}

func TestChangesHideKeys(t *testing.T) {
	t.Parallel()
	st, _ := stateWithKeys(t)
	changes := overlay.ReadPlan(st, overlay.NewRedactor(st, false)).Changes
	if len(changes) != 1 {
		t.Fatalf("%+v", changes)
	}
	var paths []string
	for _, a := range changes[0].Attributes {
		paths = append(paths, a.Path+": "+a.Text())
	}
	got := strings.Join(paths, "\n")
	want := `tags.Team: null → "shop"
tags["(sensitive)"]: "was" → "one"
tags["(sensitive 2)"]: null → "two"
tags.list: null → [{"(sensitive)": {"(sensitive)": "x"}}]
tags["new-(sensitive)"]: null → (known after apply)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A hidden key is not compared, as its number can mean another key in the state.
func TestDriftHidesKeys(t *testing.T) {
	t.Parallel()
	st, _ := stateWithKeys(t)
	r := overlay.NewRedactor(st, false)
	state, err := overlay.ReadState("s", fmt.Appendf(nil, `{"format_version":"1.0","values":{"root_module":{"resources":[{"address":"aws_db_instance.a",
		"mode":"managed","type":"aws_db_instance","name":"a","values":{"tags":{%q:"other","Team":"else"}}}]}}}`, tokenKey), r)
	if err != nil {
		t.Fatal(err)
	}
	d, err := overlay.ReadDrift(st, state, r)
	if err != nil || len(d.Entries) != 1 {
		t.Fatalf("%+v, %v", d, err)
	}
	for _, a := range d.Entries[0].Attributes {
		if a.Path != "tags.Team" {
			t.Errorf("%s: %s", a.Path, a.Text())
		}
	}
	if text := fmt.Sprintf("%+v", d); strings.Contains(text, tokenKey) || strings.Contains(text, markedKey) || !strings.Contains(fmt.Sprint(d.Entries[0].NotCompared), "tags") {
		t.Errorf("%s", text)
	}
}

// The keys of a value and of its masks have the same numbers, whichever of them
// has which keys.
func TestMasksMatchValues(t *testing.T) {
	t.Parallel()
	key := func(i int) string { return fmt.Sprintf("Tr0ub4dor-and-%d", i) }
	tags := func(value string, keys ...int) string {
		var items []string
		for _, i := range keys {
			items = append(items, fmt.Sprintf("%q:%s", key(i), strings.ReplaceAll(value, "#", fmt.Sprint(i))))
		}
		return `{"tags":{` + strings.Join(items, ",") + `},"list":[{` + strings.Join(items, ",") + `}]}`
	}
	group := func(name string, keys ...int) string { return fmt.Sprintf(`%q:%s`, name, tags("true", keys...)) }
	change := `{"address":"aws_x.a","mode":"managed","change":{"actions":["update"],` + group("after_unknown", 5, 3) + `,` +
		group("after_sensitive", 4) + `,` + group("before_sensitive", 2) + `,"before":` + tags(`"v#"`, 1, 2, 3) + `,"after":` + tags(`"v#"`, 4, 3, 1) + `}}`
	text := `{"all_resource":{},"original_graphdict":{},"original_metadata":{},"varfile_values":{"db_password":["` +
		strings.Join([]string{key(1), key(2), key(3), key(4), key(5)}, `","`) + `"]},"tf_resources_created":[` + change + `],"plandata":{"resource_changes":[` + change + `],
		"planned_values":{"root_module":{"resources":[{"address":"aws_x.a","values":` + tags(`"v#"`, 1, 2, 3) + `,` + group("sensitive_values", 3) + `}]}}}}`
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	data := v.(*graph.Dict)
	st, err := enrich.FromReplay(data)
	if err != nil {
		t.Fatal(err)
	}
	dump := overlay.NewDumpRedactor(st).Redact(data)
	if text := string(graph.EncodeJSON(dump, graph.JSONFormat{})); strings.Contains(text, "Tr0ub4dor") {
		t.Errorf("a key is not hidden: %s", text)
	}
	keys := func(d *graph.Dict) string {
		list := d.GetList("list").Items[0].(*graph.Dict).Keys()
		if got := d.GetDict("tags").Keys(); strings.Join(got, ",") != strings.Join(list, ",") {
			t.Errorf("tags have %v, the list %v", got, list)
		}
		return strings.Join(list, ",")
	}
	number := func(numbers ...int) string {
		var names []string
		for _, n := range numbers {
			if n == 1 {
				names = append(names, "(sensitive)")
			} else {
				names = append(names, fmt.Sprintf("(sensitive %d)", n))
			}
		}
		return strings.Join(names, ",")
	}
	for _, list := range []*graph.List{dump.GetList("tf_resources_created"), dump.GetDict("plandata").GetList("resource_changes")} {
		c := list.Items[0].(*graph.Dict).GetDict("change")
		for part, want := range map[string]string{
			"before": number(1, 2, 3), "after": number(4, 3, 1), "after_unknown": number(5, 3), "before_sensitive": number(2), "after_sensitive": number(4),
		} {
			if got := keys(c.GetDict(part)); got != want {
				t.Errorf("%s has %s, want %s", part, got, want)
			}
		}
	}
	res := dump.GetDict("plandata").GetDict("planned_values").GetDict("root_module").GetList("resources").Items[0].(*graph.Dict)
	if a, b := keys(res.GetDict("values")), keys(res.GetDict("sensitive_values")); a != number(1, 2, 3) || b != number(3) {
		t.Errorf("planned values have %s, their mask %s", a, b)
	}
	// The list of changes uses the same numbers.
	for _, a := range overlay.ReadPlan(st, overlay.NewRedactor(st, false)).Changes[0].Attributes {
		if a.Path == `tags["(sensitive 5)"]` && a.Unknown {
			return
		}
	}
	t.Error("the change of the fifth key is not under its number")
}
