package build_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/build"
)

// state reads "a: b c" lines as a graph, and annotations as YAML.
func state(t *testing.T, lines, annotations string) *enrich.State {
	t.Helper()
	g := graph.NewGraph()
	for line := range strings.Lines(lines) {
		if node, links, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			g.SetLinks(node, strings.Fields(links)...)
		}
	}
	for _, links := range g.All() {
		for _, l := range links.All() {
			if !g.Has(l) {
				g.SetLinks(l)
			}
		}
	}
	v, err := annot.DecodeYAML([]byte(annotations))
	if err != nil {
		t.Fatal(err)
	}
	notes, _ := v.(*graph.Dict)
	if notes == nil {
		notes = &graph.Dict{}
	}
	st := &enrich.State{Graph: g, Meta: &graph.Dict{}, Annotations: notes, BidirectionalEdges: graph.MutualPairs(g)}
	if _, err := annot.ApplyEdgeLabels(st, notes.Get("connect")); err != nil {
		t.Fatal(err)
	}
	return st
}

func scenes(t *testing.T, st *enrich.State, opt build.Options) (*scene.Scene, []string) {
	t.Helper()
	var warnings []string
	opt.Warn = func(m string) { warnings = append(warnings, m) }
	s, err := build.Build(st, opt)
	if err != nil {
		t.Fatal(err)
	}
	return s, warnings
}

// around returns the labels of the boxes around a node, outermost first.
func around(t *testing.T, s *scene.Scene, name string) string {
	t.Helper()
	i := slices.IndexFunc(s.Boxes, func(b scene.Box) bool { return b.Name == name })
	if i < 0 {
		t.Fatalf("%s is not drawn", name)
	}
	var labels []string
	for _, j := range s.Path(i) {
		labels = append(labels, s.Boxes[j].Label)
	}
	return strings.Join(labels, " > ")
}

func texts(items []scene.Item) string {
	var out []string
	for _, it := range items {
		if t, ok := it.(scene.Text); ok {
			out = append(out, t.S)
		}
	}
	return strings.Join(out, "|")
}

// From the reference's test_group_nesting.py.
func TestNesting(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ graph, node, want string }{
		"network in region": {
			`
			tv_aws_region.us_east_1: aws_vpc.primary aws_s3_bucket.assets
			aws_vpc.primary: tv_aws_az.a
			tv_aws_az.a: aws_subnet.app~1
			aws_subnet.app~1: aws_instance.app~1`,
			"aws_instance.app~1", "AWS Cloud > US East 1 > VPC Primary > Availability Zone A > Subnet App > EC2 App",
		},
		"logical group adopted": {
			`
			azurerm_resource_group.app: azurerm_virtual_network.main azurerm_container_registry.images azurerm_key_vault.secrets
			azurerm_virtual_network.main: azurerm_subnet.app
			azurerm_subnet.app: azurerm_linux_virtual_machine.web
			azurerm_group.shared_services: azurerm_container_registry.images azurerm_key_vault.secrets`,
			"azurerm_key_vault.secrets", "Microsoft Azure > Resource Group App > Shared Services Group > Key Vault Secrets",
		},
		"type without icon": {
			`
			aws_vpc.main: aws_subnet.app
			aws_subnet.app: aws_made_up_service.widget`,
			"aws_made_up_service.widget", "AWS Cloud > VPC Main > Subnet App > Made Up Service Widget",
		},
		"users outside": {
			`
			tv_aws_users.users: aws_lambda_function.api
			aws_lambda_function.api: tv_aws_users.users`,
			"tv_aws_users.users", "Users",
		},
		"behind mutual links": {
			`
			tv_aws_users.users: aws_lambda_function.api
			aws_lambda_function.api: tv_aws_users.users`,
			"aws_lambda_function.api", "AWS Cloud > Lambda API",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _ := scenes(t, state(t, tt.graph, ""), build.Options{})
			if got := around(t, s, tt.node); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// From the reference's test_graph_group_links.py.
func TestPeering(t *testing.T) {
	t.Parallel()
	for _, p := range [][4]string{
		{"aws_vpc", "aws_subnet", "aws_instance", "aws_vpc_peering_connection"},
		{"azurerm_virtual_network", "azurerm_subnet", "azurerm_linux_virtual_machine", "azurerm_virtual_network_peering"},
		{"google_compute_network", "google_compute_subnetwork", "google_compute_instance", "google_compute_network_peering"},
	} {
		peered := func(remote string) *enrich.State {
			return state(t, fmt.Sprintf(`
				%[1]s.a: %[2]s.a %[4]s.link
				%[2]s.a: %[3]s.a
				%[1]s.b: %[2]s.b
				%[2]s.b: %[3]s.b
				%[4]s.link: %[5]s`, p[0], p[1], p[2], p[3], remote), "")
		}
		s, warnings := scenes(t, peered(p[0]+".b"), build.Options{})
		links := slices.DeleteFunc(slices.Clone(s.Edges), func(e scene.Edge) bool { return e.Kind != scene.GroupLink })
		if len(links) != 1 || !links[0].Both || s.Boxes[links[0].From].Name != p[0]+".a" || s.Boxes[links[0].To].Name != p[0]+".b" || len(warnings) > 0 {
			t.Errorf("%s: links %+v, warnings %q", p[3], links, warnings)
		}
		icon := func(s *scene.Scene) bool {
			return slices.ContainsFunc(s.Boxes, func(b scene.Box) bool { return b.Name == p[3]+".link" })
		}
		if icon(s) {
			t.Errorf("%s is drawn as an icon as well", p[3])
		}
		// Without a second network the icon is all there is, and where the
		// type is hidden the user hears of it.
		s, warnings = scenes(t, peered(""), build.Options{})
		if hidden := strings.HasPrefix(p[3], "azurerm"); icon(s) == hidden ||
			slices.ContainsFunc(warnings, func(w string) bool { return strings.Contains(w, "is not drawn") }) != hidden {
			t.Errorf("%s: icon %t, warnings %q", p[3], icon(s), warnings)
		}
	}
}

func TestEdges(t *testing.T) {
	t.Parallel()
	st := state(t, `
		aws_lambda_function.a: aws_sqs_queue.q aws_dynamodb_table.t aws_kms_key.k
		aws_sqs_queue.q: aws_lambda_function.a
		aws_iam_role.r: aws_kms_key.k`, "")
	s, _ := scenes(t, st, build.Options{})
	var got []string
	for _, e := range s.Edges {
		got = append(got, fmt.Sprintf("%s %s both=%t", s.Boxes[e.From].Name, s.Boxes[e.To].Name, e.Both))
	}
	slices.Sort(got)
	// Keys are a shared service: only lines from a type that always has them.
	want := []string{
		"aws_iam_role.r aws_kms_key.k both=false",
		"aws_lambda_function.a aws_dynamodb_table.t both=false",
		"aws_lambda_function.a aws_sqs_queue.q both=true",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ALWAYS_DRAW_LINE counts at both ends of an arrow (KW-56).
func TestSharedServiceArrows(t *testing.T) {
	t.Parallel()
	const g = `
		aws_acm_certificate.cert: aws_lb.web aws_lambda_function.f
		aws_kms_key.k: aws_efs_mount_target.m
		aws_lb.web: aws_eip.ip`
	for _, tt := range []struct {
		reference bool
		want      []string
	}{
		{true, []string{"aws_lb.web aws_eip.ip"}},
		{false, []string{"aws_acm_certificate.cert aws_lb.web", "aws_kms_key.k aws_efs_mount_target.m", "aws_lb.web aws_eip.ip"}},
	} {
		s, _ := scenes(t, state(t, g, ""), build.Options{Reference: tt.reference})
		var got []string
		for _, e := range s.Edges {
			got = append(got, s.Boxes[e.From].Name+" "+s.Boxes[e.To].Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("reference %t: got %q, want %q", tt.reference, got, tt.want)
		}
	}
}

// An EKS cluster has the picture of EKS, not that of its nodes.
func TestClusterIcon(t *testing.T) {
	t.Parallel()
	s, _ := scenes(t, state(t, "aws_eks_cluster.a: aws_eks_node_group.n\naws_eks_cluster_auto.b:", ""), build.Options{})
	for name, want := range map[string]string{
		"aws_eks_cluster.a": "aws/containers/elastic-kubernetes-service.png", "aws_eks_cluster_auto.b": "aws/containers/elastic-kubernetes-service.png",
		"aws_eks_node_group.n": "aws/compute/ec2-instances.png",
	} {
		i := slices.IndexFunc(s.Boxes, func(b scene.Box) bool { return b.Name == name })
		if i < 0 || s.Images[s.Boxes[i].Icon].Path != want {
			t.Errorf("%s has not the icon %s", name, want)
		}
	}
}

func TestBadge(t *testing.T) {
	t.Parallel()
	st := state(t, `
		azurerm_virtual_network.v: azurerm_subnet.s
		azurerm_subnet.s: azurerm_network_interface.nic azurerm_network_security_group.web`,
		"flows: {f: {steps: [{resource: azurerm_network_interface.nic}]}}")
	st.Badges = &graph.Dict{}
	st.Badges.Set("azurerm_network_interface.nic", graph.Str("azurerm_network_security_group.web"))
	s, _ := scenes(t, st, build.Options{})
	for _, b := range s.Boxes {
		if b.Name == "azurerm_network_security_group.web" {
			t.Error("the badge is drawn as a node too")
		}
		// Upstream loses the badge where there is a step.
		if b.Name == "azurerm_network_interface.nic" {
			if got := texts(b.Items); !strings.Contains(got, "NSG") && !strings.Contains(got, "Security Group") || !strings.Contains(got, "|1") {
				t.Errorf("texts %q", got)
			}
			if !(scene.Rect{W: b.W, H: b.H}).Contains(b.Body, 0) {
				t.Errorf("the card %v is outside the node %g x %g", b.Body, b.W, b.H)
			}
		}
	}
}

func TestFlows(t *testing.T) {
	t.Parallel()
	const g = `
		tv_gcp_users_icon.customers: google_cloud_run_v2_service.api
		google_cloud_run_v2_service.api: google_pubsub_topic.orders`
	st := state(t, g, `
title: Orders
connect: {google_cloud_run_v2_service.api: [{google_pubsub_topic.orders: Publishes}]}
flows:
  order:
    color: "#FFD600"
    steps:
      - {resource: "google_pubsub_topic.orders -> google_cloud_run_v2_service.api", xlabel: Publish, detail: "R&D <x>"}
      - {resource: google_cloud_run_v2_service.api, detail: Handles}
  other:
    color: 'red" onload="x'
    steps: [{resource: google_pubsub_topic.orders}]
`)
	s, _ := scenes(t, st, build.Options{Footer: build.Footer{Generator: "g", Timestamp: "now", Source: `C:\dev\x\y`}})
	i := slices.IndexFunc(s.Edges, func(e scene.Edge) bool { return e.Text != "" })
	if i < 0 {
		t.Fatal("no label")
	}
	// A step against the arrow is on it all the same, in its flow's colour, and
	// so is the text, on a dark ground because the colour is light.
	e := s.Edges[i]
	if len(e.Steps) != 1 || e.Steps[0].Color != "#FFD600" || e.Steps[0].Ink == "#FFFFFF" || texts(e.Label.Items) != "1|Publishes" {
		t.Errorf("edge %+v", e)
	}
	ground := slices.ContainsFunc(e.Label.Items, func(it scene.Item) bool {
		p, ok := it.(scene.Panel)
		return ok && p.Style.Fill == "#2D3436"
	})
	if !ground {
		t.Error("light text has no dark ground")
	}
	if got := texts(s.Legend.Items); got != "Flow: order|1|Publish|R&D <x>|2|Handles|Flow: other|3" {
		t.Errorf("legend %q", got)
	}
	if got := texts(s.Footer.Items); got != "g|Timestamp:|now|Source:|x/y" {
		t.Errorf("footer %q", got)
	}
	if got := texts(s.Title.Items); got != "Orders" {
		t.Errorf("title %q", got)
	}
	for _, b := range s.Boxes {
		for _, step := range b.Steps {
			if step.Number == 3 && step.Color != "#E74C3C" {
				t.Errorf("the colour %q is not one", step.Color)
			}
		}
	}
}

func TestCards(t *testing.T) {
	t.Parallel()
	s, _ := scenes(t, state(t, "google_compute_instance.web_server: google_sql_database_instance.main", ""), build.Options{})
	for _, b := range s.Boxes {
		if b.Name == "google_compute_instance.web_server" && strings.Join(b.Lines, "|") != "VM Instance|Web Server" {
			t.Errorf("lines %q", b.Lines)
		}
	}
	// Bigger text and icons make bigger nodes.
	size := func(opt build.Options) float64 {
		s, _ := scenes(t, state(t, "aws_lambda_function.a: aws_sqs_queue.q", ""), opt)
		return s.Boxes[1].W * s.Boxes[1].H
	}
	plain := size(build.Options{})
	if a, b := size(build.Options{FontSize: 56}), size(build.Options{IconSize: 300}); a <= plain || b <= plain {
		t.Errorf("sizes %g, %g, %g", plain, a, b)
	}
}

func TestBuildErrors(t *testing.T) {
	t.Parallel()
	for name, st := range map[string]*enrich.State{
		"no state":          nil,
		"no graph":          {},
		"no provider":       state(t, "x.y: z.w", ""),
		"nothing to draw":   state(t, "aws_route_table.a:", ""),
		"size is no number": state(t, "aws_instance.a:", "fontsize: large"),
		"size too large":    state(t, "aws_instance.a:", "iconsize: 100000"),
	} {
		if s, err := build.Build(st, build.Options{}); err == nil {
			t.Errorf("%s: no error, but %d boxes", name, len(s.Boxes))
		}
	}
}

// Empty frames are the one thing that is planned as upstream and then left out.
func TestEmptyFrames(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	dropped := 0
	for _, c := range cases {
		st, err := c.State()
		if err != nil {
			t.Fatal(err)
		}
		lines, _, err := build.PlanLines(st)
		if err != nil {
			t.Fatal(err)
		}
		planned := 0
		for _, l := range lines {
			if !strings.HasPrefix(l, "arrow ") {
				planned++
			}
		}
		s, _ := scenes(t, st, build.Options{})
		if n := planned - len(s.Boxes); n != 0 {
			dropped += n
			t.Logf("%s: %d empty frames left out", c.Name, n)
		}
	}
	t.Logf("%d in all", dropped)
}
