package dot_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
)

// synthetic covers the DOT language beyond what the engines write. Each entry
// is a graph that the real dot accepts.
func synthetic() []string {
	return []string{
		`digraph{}`,
		`graph{}`,
		`strict graph x {}`,
		`digraph "x\"y" { "a" + "b" -> z }`,
		"digraph { \"line\\\ncont\"; 12 -> -.5; \"a\\\\b\" [label=\"E\\nx\\l\\\"q\"]; z [label=<<b>hi</b>>]; }",
		"digraph { \"two\nlines\" -> \"tab\there\"; \"end\\\\\" -> \"sl\\s\" }",
		`digraph{ a:p1:n -> b:s -> {c d; subgraph cluster_z { e [label="E"]; f; subgraph "cluster_in" { label="in"; g } } } [style=dotted]; }`,
		"digraph{ a # b\n c}",
		`digraph{ a -> b; a -> b [key=k1]; a -> b [key=k1, color=green]; b->a; a->a}`,
		`strict digraph{ a -> b; a -> b [color=green]; b->a; a->a;a->a}`,
		`strict digraph{ a -> b [key=x]; a -> b [key=y,color=red]; a->b [key=x,color=blue]; b->a; b->a[key=x]}`,
		`strict graph{ a -- b; b -- a [color=red]; a -- a; c:n -- a:s; a:e -- c:w [w=1] }`,
		`strict digraph{ a->b; subgraph s { a->b [color=red]; a->c } a->c [color=blue] }`,
		`graph{ b -- a; a -- c; c--b; a--a; c -- a}`,
		`digraph{ m; subgraph s1 { node [label="deflt"]; m -> n; label="s1lab" }; o; s1x -> subgraph s1 {}; node [label="later"]; p; m [shape=box]; edge [w=1]; o->p; subgraph s1 { q }; subgraph s2 {label=""} {r;s} }`,
		`digraph{ color=red; a; subgraph x { a; color=blue; subgraph y { b; foo=bar }} node [zz=1]; c; graph [zed=1 bgcolor=white]; subgraph w {} ; a=b; }`,
		`digraph{ label="top"; subgraph x { subgraph y { b}} label="again"; subgraph z {} }`,
		`digraph{ a[label=""]; b [label="é\N ü&amp; <x>"] ; c [x="	tab"]}`,
		`digraph{a->b;c->d;a->e;b->a;c->a}`,
		`digraph{a->b; a->a; a->c; a->a [key=z]; b->b; a->b; c->a; b->c; c->c; c->b}`,
		`digraph{ subgraph s1 { a->b }; subgraph s2 { b->a; a->b; c }; subgraph s1 {d->a; subgraph s3 {a}}; subgraph s2 {subgraph s3 {z}} c->d; a->b}`,
		`digraph{ {a} -> {b;{c}}; subgraph{x}; subgraph {y} -> x; e->f }`,
		`digraph{a->b [key=q]; a->b [key=q]; a->c [key=q]; subgraph s { a->b [key=q,color=red]} }`,
		`digraph{ edge [color=blue, key=zz]; a->b; subgraph s { edge [color=red]; b->c; edge [style=bold] } c->a; a->b [color=""] }`,
		"/* c1\n */ digraph G { // c2\n# whole line\n a -> /* in */ b; # rest ; } \n}",
		"digraph G {\n a -> b\n# hash line \"unbalanced\n c }",
		`DiGraph G { NODE [shape=box]; Edge [style=dashed]; SubGraph cluster_a { a } "node" -> "graph" }`,
		`digraph{ a, b -> c, d [w=2]; e, f [shape=box] }`,
		`digraph{ {a b} [shape=box] ; c; {c d} -> {a b} -> e }`,
		`digraph{ a [x=1][y=2;z=3,w=4]; node []; a -> b [] }`,
		`digraph{ subgraph cluster_a { a } subgraph cluster_a { b } subgraph "cluster_b" { a c; subgraph cluster_a { d } } }`,
		`digraph { 1.5 -> 2. ; -3 -> .5; _x1 -> été }`,
		`digraph "" { a; subgraph "" { b } subgraph "" { c } }`,
		`digraph { a [key=k label=x]; b [key=k] ; graph [key=g]; }`,
		`digraph { "[root] module.a[\"k.x/y\"].aws_x.y (expand)" [label = "module.a[\"k.x/y\"].aws_x.y", shape = "box"]; "p[\"r/h/n\"].e\\u00e9" -> "[root] module.a[\"k.x/y\"].aws_x.y (expand)" }`,
		`digraph{ subgraph cluster_a { a } subgraph cluster_b { a c b} subgraph cluster_a {d} a->d; d->a; b->c; b->a; a->b; c->b}`,
		`digraph{ subgraph cluster_a { x; subgraph cluster_b { a; } a c } a->c; c->a; x->a; a->a; subgraph s {a c a->c}}`,
		`digraph{ subgraph cluster_a { subgraph s { a c } } subgraph s2 { subgraph cluster_b { a d } e} a->c; a->d; e->d; d->e}`,
		`digraph{ subgraph Cluster_a { a c } subgraph clusterb {a d; subgraph q {a->d}} subgraph z { cluster=true; d e} a->c a->d d->e}`,
		`digraph{ newrank=true; subgraph cluster_a { a } subgraph cluster_b { a c b} a->c; c->b}`,
		`graph{ subgraph cluster_a { a c b} c--a; b--a; b--c }`,
		`digraph { x [label=<a<b>c</b>&lt;>]; y [label="<b>"]; }`,
	}
}

// TestAgainstGraphviz compares with the real dot, if there is one. The reader
// follows Graphviz 16. Others put links and subgraphs into another order, and
// number graphs without a name otherwise: 2.42 does, which Debian 13 has.
func TestAgainstGraphviz(t *testing.T) {
	bin, err := exec.LookPath("dot")
	if err != nil {
		t.Skip("Graphviz is not installed")
	}
	version, err := exec.Command(bin, "-V").CombinedOutput() //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	major := regexp.MustCompile(`version (\d+)\.`).FindSubmatch(version)
	if major == nil {
		t.Fatalf("which version is %q?", version)
	}
	if n, _ := strconv.Atoi(string(major[1])); n < 16 {
		t.Skipf("the reader follows Graphviz 16, this is %s", version)
	}
	files, err := filepath.Glob("../../../testdata/plans/*/graph.dot")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 3 {
		t.Fatalf("found only %d recorded graphs", len(files))
	}
	for _, pattern := range []string{"../../../testdata/terraform/*/recorded/*.dot", os.Getenv("GOCASSO_DOT_CORPUS")} {
		more, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, more...)
	}
	inputs := map[string][]byte{}
	for _, f := range files {
		if inputs[f], err = os.ReadFile(f); err != nil { //nolint:gosec // a test
			t.Fatal(err)
		}
	}
	for _, s := range synthetic() {
		inputs[s] = []byte(s)
	}
	same := 0
	for name, input := range inputs {
		cmd := exec.Command(bin, "-Txdot_json") //nolint:gosec // a test
		cmd.Stdin = strings.NewReader(string(input))
		out, err := cmd.Output()
		if err != nil {
			t.Errorf("dot rejects %s: %v", name, err)
			continue
		}
		want, err := graph.DecodeJSON(out)
		if err != nil {
			t.Fatal(err)
		}
		got, err := dot.Read(input)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		// As text, since the order of keys counts too.
		f := graph.JSONFormat{Compact: true}
		if g, w := string(graph.EncodeJSON(got, f)), string(graph.EncodeJSON(want, f)); g != w {
			t.Errorf("%s:\n got %.1500s\nwant %.1500s", name, g, w)
			continue
		}
		same++
	}
	t.Logf("identical to dot -Txdot_json: %d of %d graphs (%d files, %d synthetic)", same, len(inputs), len(files), len(synthetic()))
}

func TestRefuses(t *testing.T) {
	for _, s := range []string{
		``, `digraph`, `digraph {`, `digraph { a -> }`, `digraph { a -- b }`, `graph { a -> b }`,
		`digraph { a [label] }`, `digraph { "a }`, `digraph { a } digraph { b }`, `digraph { ;; }`,
		`digraph { a -> subgraph b; }`, `digraph { 12ab }`, `digraph { <x> }`, `digraph { /* }`,
		`digraph { a % b }`, `digraph { {rank=same; a} }`, `digraph { subgraph s { graph [rank=min]; a} }`, `digraph { charset="latin-1" }`, `digraph { a [_draw_="x"] }`,
		"digraph { \"\xff\" }", `{ "json": 1 }`,
	} {
		var syntax *dot.SyntaxError
		if _, err := dot.Read([]byte(s)); !errors.As(err, &syntax) {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, s := range synthetic() {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = dot.Read([]byte(s)) // must not panic or hang
	})
}
