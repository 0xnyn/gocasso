package stack_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/stack"
)

func file(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { //nolint:gosec // in a temporary folder
		t.Fatal(err)
	}
	return path
}

// Two units of the remote-state fixture, by absolute paths.
func manifest(t *testing.T, rest string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(fixtures, "remote-state"))
	if err != nil {
		t.Fatal(err)
	}
	return file(t, "gocasso.yml", "stack:\n  units:\n    - {id: network, plan: "+dir+"/network/plan.json, source: "+dir+"/network}\n"+
		"    - {id: app, plan: "+dir+"/app/plan.json, source: "+dir+"/app}\n"+rest)
}

// Without a mapping, the unit is found by its backend: the path in the data
// source is that of the backend block.
func TestSameBackend(t *testing.T) {
	s, err := stack.LoadManifest(t.Context(), manifest(t, ""), stack.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := s.Resolve()
	if got, want := table(r), expected(t, "remote-state"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if o := r.Connections[0].Chain[0].Origin.Source; o != "terraform_remote_state (same backend)" {
		t.Error(o)
	}
	// Without the code there is no backend to compare, and no local to follow.
	s, err = stack.LoadManifest(t.Context(), manifest(t, ""), stack.LoadOptions{SkipSource: true})
	if err != nil {
		t.Fatal(err)
	}
	if r := s.Resolve(); len(r.Dropped["app"]) != 1 {
		t.Error(r.Dropped)
	}
}

func TestManualWires(t *testing.T) {
	network, app := "", ""
	plans, err := filepath.Abs(filepath.Join(fixtures, "aws", "units"))
	if err != nil {
		t.Fatal(err)
	}
	network, app = plans+"/network", plans+"/app"
	units := "units:\n- {id: live/net.v1, plan: " + network + "/tfplan.json}\n- {id: app, plan: " + app + "/tfplan.json, depends_on: [live/net.v1]}\n"
	s, err := stack.LoadManifest(t.Context(), file(t, "s.yml", units+
		"wires:\n- {to: app.subnet_id, from: live/net.v1.public_subnet_id}\n- {to: app.security_group_id, from: live/net.v1.nothing}\n"), stack.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const want = `app: aws_instance.web -> live/net.v1: aws_subnet.public (subnet_id)
app: aws_instance.web -> live/net.v1 (vpc_security_group_ids) [resource -> unit: its plan has no output "nothing"]
`
	if got := table(s.Resolve()); got != want {
		t.Errorf("got\n%s", got)
	}
	for text, problem := range map[string]string{
		"":                                  "must have units",
		"units: []":                         "must list units",
		"units: [{plan: x}]":                "entry 1 of units has no id",
		"units: [{id: a, plna: x}]":         `has "plna"`,
		"units: [{id: a}, {id: a}]":         "two units with the id a",
		"units: {a: b}":                     "units must be a list",
		"units: [{id: 5}]":                  "id must be text",
		"stack: 5":                          "stack must be a section",
		"x: 5":                              `the file has "x"`,
		"units: [{id: a, depends_on: [b]}]": `depends on "b"`,
		units + "wires: [{to: app.a.b, from: app.x}]":   "a unit and one variable",
		units + "wires: [{to: app.a, from: gone.x}]":    `"gone.x" does not start with the id`,
		units + "remote_state: [{data: x, from: gone}]": `no unit "gone"`,
		units + "remote_state: [{data: x}]":             "has no from",
		"units: [":                                      "YAML",
	} {
		_, err := stack.LoadManifest(t.Context(), file(t, "s.yml", text), stack.LoadOptions{})
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%.60q: %v, want %s", text, err, problem)
		}
	}
}

// A unit that cannot be used does not end the run.
func TestBrokenUnits(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(filepath.Join(fixtures, "aws", "units"))); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(root, "security", "tfplan.json")); err != nil {
		t.Fatal(err)
	}
	write("database/tfplan.json", "PK\x03\x04")
	s, err := stack.LoadTree(t.Context(), root, stack.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := stack.Compile(t.Context(), s, stack.CompileOptions{Steps: profiles()["default"]})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Placeholders) != 2 || !strings.Contains(r.Placeholders["security"], "no plan") || !strings.Contains(r.Placeholders["database"], "binary") {
		t.Error(r.Placeholders)
	}
	const want = `app: aws_instance.web -> network: aws_subnet.public (subnet_id)
app: aws_instance.web -> security (vpc_security_group_ids) [resource -> unit: there is no plan for it: neither tfplan.json nor plan.json]
database -> network [unit -> unit]
security -> network [unit -> unit]
`
	if got := table(r.Resolution); got != want {
		t.Errorf("got\n%s", got)
	}
	if !r.State.Graph.Get("aws_subnet.public").Contains("aws_instance.web") {
		t.Error("the instance is not in its subnet")
	}
	st, boxes, err := r.ByUnit()
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := st.Graph.Lookup(boxes["security"]); !ok || l.Len() != 0 {
		t.Error("no empty box for a unit without a plan")
	}
}
