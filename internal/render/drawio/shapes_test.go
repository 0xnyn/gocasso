package drawio_test

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/render/drawio"
	"github.com/0xnyn/gocasso/internal/scene"
)

func looks(t *testing.T, provider string) (*drawio.Looks, *icons.Table) {
	t.Helper()
	l, err := drawio.NewLooks(provider)
	if err != nil {
		t.Fatal(err)
	}
	table, err := icons.For(provider)
	if err != nil {
		t.Fatal(err)
	}
	return l, table
}

// A name draw.io does not know draws nothing. The reference's tables have nine
// for AWS; seven are corrected by its overrides, two are of types drawn as boxes.
func TestTablesNameShapesThatExist(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"aws", "azure", "gcp"} {
		l, table := looks(t, p)
		for _, s := range table.DrawioIconShapes {
			if !l.Knows(s.Shape) {
				t.Errorf("%s: icon %s: there is no %s", p, s.Key, s.Shape)
			}
		}
		if p == "gcp" && len(table.DrawioShapeMap) > 0 {
			t.Error("Google Cloud has a table of types now: update the documentation")
		}
		var unknown []string
		for _, s := range table.DrawioShapeMap {
			if !l.Knows(s.Shape) && l.Of(s.Key).Source != drawio.Native {
				unknown = append(unknown, s.Key)
			}
		}
		want := map[string][]string{"aws": {"aws_security_group", "aws_subnet"}}[p]
		if !slices.Equal(unknown, want) {
			t.Errorf("%s: types without a shape: %v, want %v", p, unknown, want)
		}
	}
	if _, err := drawio.NewLooks("oracle"); err == nil {
		t.Error("an unknown provider is accepted")
	}
}

func TestSpecificShapes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ provider, resource, want string }{
		{"aws", "aws_rds_sqlserver", "shape=mxgraph.aws4.rds_sql_server_instance;"},
		{"aws", "aws_ecs_fargate", "mxgraph.aws4.fargate;"},
		{"aws", "aws_ecr_repository", "resIcon=mxgraph.aws4.ecr;"},
		{"aws", "aws_rds_postgres", "mxgraph.aws4.rds_postgresql_instance;"},
		{"aws", "aws_ec2_transit_gateway", "mxgraph.aws4.transit_gateway;"},
		{"aws", "aws_ec2_transit_gateway_vpc_attachment", "mxgraph.aws4.transit_gateway_attachment;"},
		{"aws", "aws_ec2_client_vpn_endpoint", "mxgraph.aws4.client_vpn;"},
		{"aws", "aws_dx_gateway", "mxgraph.aws4.gateway;"},
		{"azure", "azurerm_private_endpoint", "image=img/lib/azure2/networking/Private_Endpoint.svg;"},
		{"azure", "azurerm_ai_foundry", "AI_Foundry.svg;"},
		{"gcp", "google_compute_instance", "shape=mxgraph.gcp3.computeengine;"},
		{"gcp", "google_bigquery_dataset", "shape=mxgraph.gcp3.bigquery;"},
	} {
		l, _ := looks(t, tt.provider)
		if got := l.Of(tt.resource); got.Source != drawio.Native || !strings.Contains(got.Style, tt.want) {
			t.Errorf("%s is %+v, want %s", tt.resource, got, tt.want)
		}
	}
	aws, _ := looks(t, "aws")
	// Seen in draw.io itself: these had the colour or the picture of something else.
	for resource, want := range map[string][2]string{
		"aws_lambda_function": {"shape=mxgraph.aws4.lambda_function;", "fillColor=#ED7100;"},
		"aws_acm_certificate": {"shape=mxgraph.aws4.certificate_manager;", "fillColor=#DD344C;"},
		"aws_iam_role_policy": {"shape=mxgraph.aws4.permissions;", "fillColor=#DD344C;"},
		"aws_iam_policy":      {"shape=mxgraph.aws4.permissions;", "fillColor=#DD344C;"},
		"aws_iam_role":        {"shape=mxgraph.aws4.role;", "fillColor=#DD344C;"},
	} {
		if got := aws.Of(resource).Style; !strings.Contains(got, want[0]) || !strings.Contains(got, want[1]) {
			t.Errorf("%s is %s, want %v", resource, got, want)
		}
	}
	ec2 := aws.Of("aws_s3_bucket")
	for _, part := range []string{"shape=mxgraph.aws4.resourceIcon;", "strokeColor=#ffffff;", "points=[[0,0,0]", "fillColor=#7AA116;"} {
		if !strings.Contains(ec2.Style, part) {
			t.Errorf("a resource icon lacks %s: %s", part, ec2.Style)
		}
	}
	if got := aws.Of("aws_no_such_thing"); got.Source != drawio.Generic || !strings.Contains(got.Style, "fillColor=#dae8fc") {
		t.Errorf("a type without an icon is %+v, want a rectangle", got)
	}
}

// TestCoverage counts where the pictures come from and keeps the table in the
// documentation up to date. -update rewrites it.
func TestCoverage(t *testing.T) {
	t.Parallel()
	drawn := map[string]map[string]bool{"aws": {}, "azure": {}, "gcp": {}}
	for _, c := range cases(t) { // one at a time: a drawing with its icons is large
		r := draw(t, c, 0)
		for _, b := range r.Scene.Boxes {
			if b.Kind == scene.Node {
				drawn[r.Scene.Provider][b.Type] = true
			}
		}
	}
	var out strings.Builder
	out.WriteString("| | Types with an icon | native | embedded | rectangle | Types drawn in the tests | native | embedded | rectangle |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	var embedded []string
	for _, p := range []struct{ id, name string }{{"aws", "AWS"}, {"azure", "Azure"}, {"gcp", "Google Cloud"}} {
		l, table := looks(t, p.id)
		known := map[string]bool{}
		for _, i := range table.Icons {
			known[i.Type] = true
		}
		fmt.Fprintf(&out, "| %s", p.name)
		for i, types := range []map[string]bool{known, drawn[p.id]} {
			count := map[string]int{}
			for typ := range maps.Keys(types) {
				source := l.Of(typ).Source
				count[source]++
				if i == 1 && source == drawio.Embedded {
					embedded = append(embedded, "`"+typ+"`")
				}
			}
			fmt.Fprintf(&out, " | %d | %d | %d | %d", len(types), count[drawio.Native], count[drawio.Embedded], count[drawio.Generic])
			if i == 0 && float64(count[drawio.Native]) < 0.9*float64(len(types)) {
				t.Errorf("%s: only %d of %d types have a native shape", p.id, count[drawio.Native], len(types))
			}
		}
		out.WriteString(" |\n")
	}
	slices.Sort(embedded)
	// The blank line at the end keeps the marker that follows out of sight.
	fmt.Fprintf(&out, "\nEmbedded in the tests: %s.\n\n", strings.Join(embedded, ", "))

	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	const start, end = "[//]: # (draw.io coverage, written by go test ./internal/render/drawio -run Coverage -update)\n", "[//]: # (end of draw.io coverage)\n"
	file := filepath.Join(root, "project", "internals", "rendering.md")
	doc, err := os.ReadFile(file) //nolint:gosec // a fixed path
	if err != nil {
		t.Fatal(err)
	}
	before, rest, ok1 := bytes.Cut(doc, []byte(start))
	got, after, ok2 := bytes.Cut(rest, []byte(end))
	if !ok1 || !ok2 {
		t.Fatal("rendering.md has no place for the table")
	}
	if string(got) == out.String() {
		return
	}
	if !*update {
		t.Fatalf("the table in rendering.md is out of date; run with -update. Want:\n%s", out.String())
	}
	if err := os.WriteFile(file, slices.Concat(before, []byte(start+out.String()+end), after), 0o600); err != nil { //nolint:gosec // a fixed path
		t.Fatal(err)
	}
}
