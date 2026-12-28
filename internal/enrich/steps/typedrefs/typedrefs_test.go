package typedrefs

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

func (r ref) String() string {
	s := [...]string{"", "var.", "local.", "module."}[r.kind]
	if r.data {
		s += "data."
	}
	if r.typ != "" {
		s += r.typ + "."
	}
	s += r.name + [...]string{"", r.key.String(), "[own]", "[*]", "[?]"}[r.index]
	for _, p := range r.path {
		s += "/" + p
	}
	s += [...]string{"", r.thenKey.String(), "[own]", "[*]", "[?]"}[r.then]
	if r.inIndex {
		s = "(" + s + ")"
	}
	return s
}

func texts(refs []ref) string {
	var out []string
	for _, r := range refs {
		out = append(out, r.String())
	}
	return strings.Join(out, " ")
}

func TestScan(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"aws_vpc.main":                                 "", // no expression
		"db.local.example.com":                         "",
		"$${aws_vpc.main.id}":                          "",
		"${aws_vpc.main.id}":                           "aws_vpc.main/id",
		"${aws_vpc.my-vpc.id}-x-${var.name}":           "aws_vpc.my-vpc/id var.name",
		`${aws_subnet.a["x.y"].id}`:                    `aws_subnet.a["x.y"]/id`,
		"${aws_subnet.a[count.index].id}":              "aws_subnet.a[own]/id",
		"${aws_subnet.a[*].id}":                        "aws_subnet.a[*]/id",
		"${aws_subnet.a.*.id}":                         "aws_subnet.a[*]/id",
		"${aws_subnet.a[var.n].id}":                    "(var.n) aws_subnet.a[?]/id",
		"${module.net.ids[0]}":                         "module.net/ids[0]",
		`${module.net["a"].ids[each.key]}`:             `module.net["a"]/ids[own]`,
		`${local.t["b"].arn}`:                          "local.t/b",
		"${local.list[0]}":                             "local.list[0]",
		"${var.db.name}":                               "var.db/name",
		`${join("-", [aws_a.b.id, "x${aws_c.d.id}"])}`: "aws_a.b/id aws_c.d/id",
		"${data.aws_vpc.v.id}":                         "data.aws_vpc.v/id",
		"${mydata.x.y}":                                "mydata.x/y", // of no type that exists
		"${f(aws_a.b).aws_c.d}":                        "aws_a.b",
		"${{for k, v in aws_a.b : k => v.id}}":         "aws_a.b v.id",
		"%{ if var.on }${aws_a.b.id}%{ endif }":        "var.on aws_a.b/id",
		"${aws_a.b[\"":                                 "aws_a.b[?]", // cut off
		"${":                                           "",
	} {
		if got := texts(scanTemplate(text)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", text, got, want)
		}
	}
	if refs := scanTemplate("${element(aws_a.b[*].id, count.index)}"); len(refs) != 1 || !refs[0].paired {
		t.Errorf("not paired: %+v", refs)
	}
}

func FuzzScan(f *testing.F) {
	f.Add(`${a.b["${c.d}"]}"`)
	f.Add("%{for x in y.z[*]~}")
	f.Fuzz(func(_ *testing.T, text string) {
		scanTemplate(text)
		scanExpression(text)
	})
}

// The plan lists each reference with all its prefixes.
func TestPlanned(t *testing.T) {
	t.Parallel()
	got := texts(planned(graph.NewStrList(`module.net["a.b"].id`, `module.net["a.b"]`, "module.net",
		"aws_subnet.a[0].id", "aws_subnet.a[0]", "aws_subnet.a", "aws_subnet.ab", "each.value.x", "each.value")))
	if want := `module.net["a.b"]/id aws_subnet.a[0]/id aws_subnet.ab`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func collect(t *testing.T, tfdata string, node string) ([]string, []string) {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(tfdata))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromDict(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	var warnings []string
	env := enrich.Env{Warnings: func(w enrich.Warning) { warnings = append(warnings, w.Message) }}
	st.UseCorrections(enrich.Corrections{}.With(enrich.KW197))
	if err := Collect(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range st.References()[node] {
		a := graph.Address{Module: r.Module, Type: r.Type, Name: r.Name, Key: r.Key}
		out = append(out, fmt.Sprintf("%s %s %d via %s", r.Attribute, a, r.Select, strings.Join(r.Via, ",")))
	}
	slices.Sort(out)
	return out, warnings
}

// Without the configuration of a plan the source alone has to do. The calls of
// a module with for_each each have their own arguments and instances.
func TestSourceAlone(t *testing.T) {
	t.Parallel()
	const tfdata = `{"codepath": "/s", "node_list": ["module.m[\"x\"].aws_a.n", "aws_t.x", "aws_t.y", "aws_a.loop", "aws_a.idx", "aws_a.dyn"],
	 "all_module": {"/s/main.tf": [{"m": {"source": "./m", "for_each": "${local.t}", "target": "${local.t[each.key]}", "me": "${var.me}"}}]},
	 "all_locals": {"/s/main.tf": [{"t": {"x": "${aws_t.x.arn}", "y": "${aws_t.y.arn}"}, "p": "${local.q}", "q": "${local.p}"}]},
	 "all_resource": {
	  "/s/main.tf": [{"aws_a": {"loop": {"v": "${local.p}"}, "idx": {"v": "${local.t[upper(var.k)]}"},
	    "dyn": {"dynamic": [{"b": {"for_each": "${aws_t.y[*]}", "content": [{"v": "${b.value}"}]}}], "depends_on": ["aws_t.x"]}}}],
	  "/s/m/main.tf": [{"aws_a": {"n": {"v": "${var.target}"}}}]}}`
	for node, want := range map[string]struct{ refs, warning string }{
		`module.m["x"].aws_a.n`: {"v aws_t.x 0 via module.m.var.target,local.t", ""},
		"aws_a.loop":            {"", ""},
		"aws_a.idx":             {"", "aws_a.idx uses one entry of local.t, and which one cannot be told"},
		"aws_a.dyn":             {"depends_on aws_t.x 0 via \ndynamic aws_t.y 0 via \ndynamic b.value 0 via ", ""},
	} {
		refs, warnings := collect(t, tfdata, node)
		if got := strings.Join(refs, "\n"); got != want.refs {
			t.Errorf("%s:\n got %s\nwant %s", node, got, want.refs)
		}
		if want.warning != "" && !slices.ContainsFunc(warnings, func(w string) bool { return strings.HasPrefix(w, want.warning) }) {
			t.Errorf("%s: warnings %q", node, warnings)
		}
	}
}

// Where plan and source differ, the plan is right: the source may be another
// version of the code.
func TestPlanWins(t *testing.T) {
	t.Parallel()
	refs, _ := collect(t, `{"codepath": "/s", "node_list": ["aws_a.n"],
	 "all_resource": {"/s/main.tf": [{"aws_a": {"n": {"v": "${aws_t.old[0].id}", "w": "${aws_t.x[1].id}", "z": "${aws_t.new.id}"}}}]},
	 "plandata": {"configuration": {"root_module": {"resources": [{"type": "aws_a", "name": "n", "mode": "managed",
	  "expressions": {"v": {"references": ["aws_t.new.id", "aws_t.new"]}, "w": {"references": ["aws_t.x"]}}}]}}}}`, "aws_a.n")
	want := []string{"v aws_t.new 3 via ", "w aws_t.x[1] 1 via "}
	if !slices.Equal(refs, want) {
		t.Errorf("got %q\nwant %q", refs, want)
	}
}
