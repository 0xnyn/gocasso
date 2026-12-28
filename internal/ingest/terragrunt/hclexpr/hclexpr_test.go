package hclexpr

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

// value parses an expression with the real parser, so that the texts are those
// that the package will see.
func value(t *testing.T, text string) *Expr {
	t.Helper()
	d, err := pyhcl2.Parse("x = " + text + "\n")
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	e, err := FromValue(d.Get("x"))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return e
}

func path(t *testing.T, text string) Path {
	t.Helper()
	if text == "" {
		return nil
	}
	r, ok := ParseRef("x" + text)
	if !ok {
		t.Fatalf("bad path %q", text)
	}
	return r.Path
}

func TestSelect(t *testing.T) {
	for _, c := range []struct{ expr, path, want string }{
		{`dependency.vpc.outputs.vpc_id`, "", "dependency.vpc.outputs.vpc_id"},
		{`dependency.data-stores.outputs.db-id`, "", "dependency.data-stores.outputs.db-id"},
		{`dependency.vpc.outputs["odd key"].x[0]`, "", `dependency.vpc.outputs["odd key"].x[0]`},
		{`"${dependency.a.outputs.x}-${dependency.b.outputs.y}"`, "", "dependency.a.outputs.x dependency.b.outputs.y"},
		{`"dependency.a.outputs.x"`, "", ""},
		{`"$${dependency.a.outputs.x}"`, "", ""},
		{`["dependency.a.outputs.x", f("dependency.a.outputs.x", "\"${b.c}\"")]`, "", "b.c"},
		{`{ vpc = a.vpc, sg = a.sg }`, ".vpc", "a.vpc"},
		{`{ vpc = a.vpc, sg = a.sg }`, `["sg"].id`, "a.sg.id"},
		{`{ vpc = a.vpc, sg = a.sg }`, "", "a.vpc a.sg"},
		{`{ vpc = a.vpc, sg = a.sg }`, ".other", ""},
		{`{ (k.x) = a.vpc, sg = a.sg }`, ".vpc", "k.x a.vpc"},
		{`{ "${k.x}_y" = a.vpc, sg = a.sg }`, ".vpc", "k.x a.vpc"},
		{`[a.x, a.y]`, "[1]", "a.y"},
		{`[a.x, a.y]`, "[*].id", "a.x.id a.y.id"},
		{`[a.x, a.y]`, "[7]", ""},
		{`merge(local.common, { x = a.x }, { y = a.y })`, ".x", "a.x"},
		{`merge({ x = a.x }, local.common)`, ".x", "local.common.x a.x"},
		{`merge({ x = a.x }, { x = b.x })`, ".x", "b.x"},
		{`merge({ x = a.x }, merge(local.c, { x = b.x }))`, ".x", "b.x"},
		{`merge(l.x...)`, ".x", "l.x[*].x"},
		{`try(a.b.c, null)`, ".d", "a.b.c.d"},
		{`c.on ? a.x : b.y`, ".id", "c.on a.x.id b.y.id"},
		{`jsonencode({ x = a.x, y = a.y })`, ".x", "a.x a.y"},
		{`lookup(a.m, "k", b.d)`, ".id", `a.m["k"].id b.d.id`},
		{`element(a.l, count.index)`, ".id", "a.l[*].id count.index"},
		{`concat(a.l, [b.x])`, "[0]", "a.l[*] b.x"},
		{`a.l[*].id`, "[0]", "a.l[*].id[0]"},
		{`a.l.*.id`, "", "a.l[*].id"},
		{`a.l.0.id`, "", "a.l[0].id"},
		{`a.m[each.key].id`, "", "each.key a.m[*].id"},
		{`[for s in a.subnets : s.id]`, "", "a.subnets[*].id"},
		{`[for s in a.subnets : s.id if s.public]`, "", "a.subnets[*].id a.subnets[*].public"},
		{`[for s in a.subnets : { id = s.id, x = b.x }]`, "[0].id", "a.subnets[*].id"},
		{`{ for k, s in a.subnets : k => s.id }`, `["a"]`, "a.subnets[*].id"},
		{`{ for k, s in a.subnets : k => "x" }`, "", "a.subnets"},
		{`{ for k, s in a.subnets : s.az => s.id... }`, "", "a.subnets[*].id a.subnets[*].az"},
		{`[for a in x.l : [for b in a.m : b.c]]`, "", "x.l[*].m[*].c"},
		{`[for s in a.l : s]`, "", "a.l[*]"},
		{`a.x == 1 && !b.y || c.z - 1 > -2`, "", "a.x b.y c.z"},
		{`(a.x)`, ".id", "a.x.id"},
		{`f(a.x).y[0]`, "", "a.x"},
		{`"%{ if a.b }yes ${c.d}%{ else }no%{ endif }"`, "", "a.b c.d"},
		{`"%{ for x in a.b ~}${x.y}%{ endfor }"`, "", "a.b x.y"},
		{"<<EOT\nhi ${a.b} \"${c.d}\"\nEOT", "", "a.b c.d"},
		{`provider::aws::arn_parse(a.b).c`, "", "a.b"},
		{`1.5e3`, "", ""},
		{`null`, "", ""},
	} {
		var got []string
		for _, r := range value(t, c.expr).Select(path(t, c.path), nil) {
			got = append(got, r.String())
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s at %q: %s, want %s", c.expr, c.path, s, c.want)
		}
	}
}

func TestKeys(t *testing.T) {
	keys, open := value(t, `merge(local.common, { a = 1, "b-c" = 2, (l.k) = 3 }, x.y ? { d = 1 } : {})`).Keys()
	if !slices.Equal(keys, []string{"a", "b-c", "d"}) || len(open) != 2 {
		t.Error(keys, len(open))
	}
	if keys, open = value(t, `{ a = 1 }`).Keys(); len(keys) != 1 || open != nil {
		t.Error(keys, open)
	}
	if keys, open = value(t, `f(x)`).Keys(); keys != nil || len(open) != 1 {
		t.Error(keys, open)
	}
}

// A heredoc inside another expression loses its quotes in pyhcl2's text. That
// must be an error and not a wrong reference.
func TestNotUnderstood(t *testing.T) {
	d, err := pyhcl2.Parse("x = f(<<EOT\nhi dependency.a.outputs.b ${c.d}\nEOT\n)\n")
	if err != nil {
		t.Fatal(err)
	}
	if e, err := FromValue(d.Get("x")); err == nil {
		t.Error("no error", e.Refs())
	}
	for _, text := range []string{"", "a.", "a[", "f(", "[for x : y]", "a b", "{a}", `"`, `"${a"`, strings.Repeat("(", 500), "a ? b"} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%.20q: no error", text)
		}
	}
	if _, err := FromValue(graph.Str("${" + strings.Repeat("[", 300) + strings.Repeat("]", 300) + "}")); err == nil {
		t.Error("no error for deep nesting")
	}
}
