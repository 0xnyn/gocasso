package stack_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/stack"
)

func load(t *testing.T, name string) *stack.Stack {
	t.Helper()
	var o stack.LoadOptions
	var s *stack.Stack
	var err error
	switch name {
	case "terragrunt":
		o.PlanDir = filepath.Join(fixtures, name, "plans")
		s, err = stack.LoadTree(t.Context(), filepath.Join(fixtures, name, "live"), o)
	case "aws":
		s, err = stack.LoadTree(t.Context(), filepath.Join(fixtures, name, "units"), o)
	default:
		s, err = stack.LoadManifest(t.Context(), filepath.Join(fixtures, name, "stack.yml"), o)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConnections(t *testing.T) {
	for _, name := range []string{"terragrunt", "remote-state", "aws"} {
		s := load(t, name)
		if len(s.Warnings) > 0 {
			t.Errorf("%s: %q", name, s.Warnings)
		}
		r := s.Resolve()
		if got, want := table(r), expected(t, name); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, want)
		}
		if len(r.Dropped) > 0 {
			t.Errorf("%s: %v", name, r.Dropped)
		}
	}
}

func profiles() map[string]enrich.Options {
	compat := enrich.DefaultOptions(rules.Common())
	corrected := compat
	corrected.Corrections = enrich.DefaultCorrections()
	return map[string]enrich.Options{"terravision": compat, "default": corrected}
}

func edges(g *graph.Graph) []string {
	var out []string
	for node, links := range g.All() {
		out = append(out, node)
		for _, l := range links.All() {
			out = append(out, node+" -> "+l)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// diff returns what only one of two sorted lists has.
func diff(got, want []string) string {
	var out []string
	for _, x := range got {
		if !slices.Contains(want, x) {
			out = append(out, "+ "+x)
		}
	}
	for _, x := range want {
		if !slices.Contains(got, x) {
			out = append(out, "- "+x)
		}
	}
	return strings.Join(out, "\n")
}

// TestLikeOneRootModule draws resources that are spread over four units, and the
// same resources in one root module. The finished graphs must be equal: the
// instance of one unit in the subnet, VPC and security group of others.
func TestLikeOneRootModule(t *testing.T) {
	for profile, steps := range profiles() {
		r, err := stack.Compile(t.Context(), load(t, "aws"), stack.CompileOptions{Steps: steps})
		if err != nil {
			t.Fatal(err)
		}
		whole := filepath.Join(fixtures, "aws", "whole")
		file := filepath.Join(t.TempDir(), "stack.yml")
		dir, err := filepath.Abs(whole)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("units: [{id: whole, plan: "+dir+"/tfplan.json, source: "+dir+"}]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		one, err := stack.LoadManifest(t.Context(), file, stack.LoadOptions{})
		if err != nil {
			t.Fatal(err)
		}
		w, err := stack.Compile(t.Context(), one, stack.CompileOptions{Steps: steps})
		if err != nil {
			t.Fatal(err)
		}
		if d := diff(edges(r.State.Graph), edges(w.State.Graph)); d != "" {
			t.Errorf("%s: four units differ from one root module:\n%s", profile, d)
		}
		if len(r.Scopes)+len(r.Placeholders) > 0 {
			t.Error(r.Scopes, r.Placeholders)
		}
		t.Logf("%s:\n%s", profile, pipeline.Export(r.State))
	}
}

func compile(t *testing.T, s *stack.Stack) *stack.Result {
	t.Helper()
	r, err := stack.Compile(t.Context(), s, stack.CompileOptions{Steps: profiles()["default"]})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUnitsOf(t *testing.T) {
	r := compile(t, load(t, "aws"))
	for node, want := range map[string]string{
		"aws_instance.web": "[app]", "aws_vpc.main": "[network]", "aws_subnet.public": "[network]",
		"tv_aws_internet.internet": "[]", "aws_db_subnet_group.main": "[database]", "aws_rds_postgres.main": "[database]",
	} {
		if got := fmt.Sprint(r.UnitsOf(node)); got != want {
			t.Errorf("%s: %s, want %s", node, got, want)
		}
	}
}

func TestByUnit(t *testing.T) {
	r := compile(t, load(t, "aws"))
	before := edges(r.State.Graph)
	st, boxes, err := r.ByUnit()
	if err != nil {
		t.Fatal(err)
	}
	if d := diff(edges(r.State.Graph), before); d != "" {
		t.Error("ByUnit changed the state", d)
	}
	holder := func(node string) (found []string) { // only boxes, no arrows
		for box, links := range st.Graph.All() {
			if links.Contains(node) && slices.Contains([]string{"aws_group", "aws_vpc", "aws_az", "aws_subnet", "aws_security_group"}, graph.TypeOf(box)) {
				found = append(found, box)
			}
		}
		slices.Sort(found)
		return found
	}
	for node, want := range map[string]string{
		"aws_vpc.main": boxes["network"], "aws_s3_bucket.logs": boxes["app"], "aws_db_subnet_group.main": boxes["database"],
		// Still in the network of their own unit.
		"aws_internet_gateway.main": "aws_vpc.main", "aws_subnet.public": "aws_az.availability_zone_us_east_1a~1",
	} {
		if got := holder(node); !slices.Equal(got, []string{want}) {
			t.Errorf("%s is in %v, want %s", node, got, want)
		}
	}
	if boxes["app"] != "aws_group.unit-app" {
		t.Error(boxes)
	}
}

// TestSameModuleTwice merges two units of one module. Their addresses clash, so
// both get a scope; each keeps its own links, and redaction knows both secrets.
func TestSameModuleTwice(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join(fixtures, "aws", "whole"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "tfplan.json")) //nolint:gosec // a fixture
	if err != nil {
		t.Fatal(err)
	}
	other := file(t, "plan.json", strings.ReplaceAll(string(data), "stack-secret-password", "another-secret-word"))
	s, err := stack.LoadManifest(t.Context(), file(t, "s.yml", "units:\n- {id: live/a, plan: "+dir+"/tfplan.json, source: "+dir+"}\n- {id: live/b, plan: "+other+"}\n"), stack.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := compile(t, s)
	if r.Scopes["live/a"] != "module.live-a" || r.Scopes["live/b"] != "module.live-b" {
		t.Fatal(r.Scopes)
	}
	for node, links := range r.State.Graph.All() {
		for _, l := range links.All() {
			if strings.HasPrefix(node, "module.live-a.") && strings.HasPrefix(l, "module.live-b.") ||
				strings.HasPrefix(node, "module.live-b.") && strings.HasPrefix(l, "module.live-a.") {
				t.Errorf("%s -> %s", node, l)
			}
		}
	}
	// One was read with its code and the other from the plan alone.
	for _, unit := range []string{"a", "b"} {
		if !r.State.Graph.Get("module.live-" + unit + ".aws_security_group.web_web").Contains("module.live-" + unit + ".aws_instance.web") {
			t.Errorf("%s: the instance is not in its security group", unit)
		}
	}
	redactor := overlay.NewRedactor(r.State, false)
	for _, secret := range []string{"stack-secret-password", "another-secret-word"} {
		if text := redactor.Text("x " + secret); strings.Contains(text, secret) {
			t.Errorf("not redacted: %s", text)
		}
	}
}

// TestUnknownState reads a state that no unit is known to have: that is said, and
// the data source is not drawn, as it is no part of the architecture.
func TestUnknownState(t *testing.T) {
	example := filepath.Join("..", "..", "examples", "16-multi-unit-stack", "remote-state")
	for mapping, linked := range map[string]bool{"": false, filepath.Join(example, "state-map.yml"): true} {
		s, err := stack.LoadManifest(t.Context(), filepath.Join(example, "stack.yml"), stack.LoadOptions{Mapping: mapping})
		if err != nil {
			t.Fatal(err)
		}
		r := compile(t, s)
		if got := r.State.Graph.Get("aws_subnet.app").Contains("aws_instance.worker"); got != linked {
			t.Errorf("%q: the instance is in the subnet: %v", mapping, got)
		}
		if said := strings.Contains(strings.Join(r.Dropped["app"], ""), "data.terraform_remote_state.base is read"); said == linked {
			t.Errorf("%q: %q", mapping, r.Dropped)
		}
		if r.State.Graph.Has("terraform_remote_state.base") {
			t.Errorf("%q: the data source is a node", mapping)
		}
	}
}

// TestUnitsWithinUnits has a unit in the folder above others, and two paths that
// are alike once they are names (KW-192).
func TestUnitsWithinUnits(t *testing.T) {
	root := t.TempDir()
	for from, to := range map[string]string{"network": ".", "app": "live/app", "database": "live-app"} {
		dir := filepath.Join(root, filepath.FromSlash(to))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"main.tf", "terragrunt.hcl", "tfplan.json"} {
			data, err := os.ReadFile(filepath.Join(fixtures, "aws", "units", from, name)) //nolint:gosec // a fixture
			if err != nil {
				t.Fatal(err)
			}
			up := map[string]string{"app": "../..", "database": ".."}[from]
			text := strings.ReplaceAll(string(data), `"../network"`, `"`+up+`"`)
			text = strings.ReplaceAll(text, `"../security"`, `"../../security"`)                // is not there
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil { //nolint:gosec // a temporary folder
				t.Fatal(err)
			}
		}
	}
	s, err := stack.LoadTree(t.Context(), root, stack.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := compile(t, s)
	if len(s.Units) != 3 || len(r.Placeholders) > 0 {
		t.Fatal(s.Units, r.Placeholders)
	}
	if !r.State.Graph.Get("aws_subnet.public").Contains("aws_instance.web") {
		t.Error("the instance is not in the subnet of the unit above it")
	}
	_, boxes, err := r.ByUnit()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, box := range boxes {
		names[box] = true
	}
	if len(names) != 3 {
		t.Errorf("units share a box: %v", boxes)
	}
}
