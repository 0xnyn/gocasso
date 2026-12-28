package shaping_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The scenarios below are those of the reference's own tests; the comments name
// the Python files.

const (
	sfn      = "aws_sfn_state_machine.order_workflow"
	notify   = "aws_lambda_function.notify"
	process  = "aws_lambda_function.process"
	validate = "aws_lambda_function.validate"
)

// dict decodes a JSON object.
func dict(t *testing.T, json string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(json))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

// tfdata makes a state's dict from the JSON of its graph, metadata and
// annotations.
func tfdata(t *testing.T, provider, nodes, meta, annotations string) *graph.Dict {
	t.Helper()
	return dict(t, fmt.Sprintf(
		`{"graphdict": %s, "meta_data": %s, "annotations": %s, "provider_detection": {"primary_provider": %q}}`,
		nodes, meta, annotations, provider))
}

// run applies a step to a graph and returns the state after it.
func run(t *testing.T, step enrich.Step, provider, nodes, meta, annotations string) (*enrich.State, []string) {
	t.Helper()
	st, env, warnings := newState(t, tfdata(t, provider, nodes, meta, annotations))
	if err := step(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	return st, *warnings
}

func wantGraph(t *testing.T, st *enrich.State, want string) {
	t.Helper()
	if got, want := text(st.Graph.ToValue()), text(dict(t, want)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func wantLinks(t *testing.T, st *enrich.State, node string, want ...string) {
	t.Helper()
	links, ok := st.Graph.Lookup(node)
	if !ok || !slices.Equal(links.Slice(), want) {
		t.Errorf("%s: in graph %v, links %q, want %q", node, ok, links.Slice(), want)
	}
}

// many returns the JSON of a graph of n nodes without links, and more.
func many(kind string, n int, more string) string {
	var b strings.Builder
	b.WriteString("{")
	for i := range n {
		fmt.Fprintf(&b, "%q: [], ", fmt.Sprintf("%s%d", kind, i))
	}
	return b.String() + more + "}"
}

// graphmaker_unit_test.py
func TestConsolidateNodes(t *testing.T) {
	st, _ := run(t, shaping.ConsolidateNodes, "aws",
		`{"null_resource.test": [], "node1": []}`, `{"null_resource.test": {}, "node1": {}}`, `{}`)
	wantGraph(t, st, `{"node1": []}`)

	st, _ = run(t, shaping.ConsolidateNodes, "aws",
		`{"aws_instance.web": ["aws_lb.a[0]~1", "aws_lb_listener.l", "aws_s3_bucket.b"],
		  "aws_lb.a[0]~1": ["aws_lb_listener.l", "aws_instance.web"],
		  "aws_lb_listener.l": ["aws_s3_bucket.b"],
		  "aws_s3_bucket.b": []}`,
		`{"aws_instance.web": {"x": 1}, "aws_lb.a": {"name": "a", "count": 2},
		  "aws_lb_listener.l": {"name": "l"}, "aws_s3_bucket.b": {"x": 1}}`, `{}`)
	wantGraph(t, st, `{"aws_instance.web": ["aws_lb.elb", "aws_s3_bucket.b"], "aws_s3_bucket.b": [],
		"aws_lb.elb": ["aws_instance.web", "aws_s3_bucket.b"]}`)
	if got := graph.PyRepr(st.Meta.Get("aws_lb.elb")); got != "{'name': 'l', 'count': 2}" {
		t.Errorf("metadata of the merged node: %s", got)
	}
	if got := graph.PyRepr(st.ResourceNameMap); got != "{'aws_lb.elb': 'aws_lb_listener.l'}" {
		t.Errorf("resource_name_map: %s", got)
	}
	if got, want := graph.PyRepr(st.ConsolidatedInto), "{'aws_lb.a[0]~1': 'aws_lb.elb', "+
		"'aws_lb.a[0]': 'aws_lb.elb', 'aws_lb_listener.l': 'aws_lb.elb'}"; got != want {
		t.Errorf("consolidated_into: %s, want %s", got, want)
	}
}

// test_attribute_variants.py and test_eks_patterns.py
func TestCheckVariant(t *testing.T) {
	for _, c := range []struct{ provider, node, meta, want string }{
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": "gateway"}, "hcl": {}}`, "aws_gwlb"},
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": "network"}, "hcl": {}}`, "aws_nlb"},
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": "application"}, "hcl": {}}`, "aws_alb"},
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": "application", "subnets": ["network-a"]}, "hcl": {}}`, "aws_alb"},
		{"aws", "aws_lb.web", `{"plan": {}, "hcl": {"load_balancer_type": "${var.load_balancer_type}"}}`, "aws_alb"},
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": true}, "hcl": {}}`, "aws_alb"},
		{"aws", "aws_lb.inspection", `{"plan": null, "hcl": {"load_balancer_type": "\"gateway\" "}}`, "aws_gwlb"},
		{"aws", "aws_lb_listener.web", `{"plan": {"load_balancer_type": "gateway"}, "hcl": {}}`, ""},
		{"gcp", "google_compute_disk.data", `{"plan": {"type": "hyperdisk-balanced"}, "hcl": {}}`, "google_compute_disk_hyperdisk"},
		{"gcp", "google_compute_disk.data", `{"plan": {"type": "pd-ssd"}, "hcl": {}}`, ""},
		{"aws", "aws_eks_cluster.main", `{"plan": {"name": "c", "compute_config": true}}`, ""},
		{"aws", "aws_eks_cluster.main", `{"plan": {"name": "c", "compute_config": []}}`, ""},
		{"aws", "aws_eks_cluster.main", `{"plan": {"compute_config": [{"enabled": true, "node_pools": ["system"]}]}}`, "aws_eks_cluster_auto"},
		{"aws", "aws_lb.web", `{"plan": {"load_balancer_type": "application", "internal": true}}`, "aws_alb"},
		// Quirks: any attribute counts, and nothing in a module
		{"aws", "aws_db_instance.x", `{"engine": "sqlserver-ex", "tags": {"Name": "mysql-migration"}}`, "aws_rds_mysql"},
		{"aws", "module.m.aws_db_instance.x", `{"engine": "mysql"}`, ""},
		{"aws", "module.m.aws_lb.x", `{}`, "aws_alb"},
	} {
		_, env, _ := newState(t, tfdata(t, c.provider, `{}`, `{}`, `{}`))
		if got, _ := handlers.CheckVariant(env, c.node, dict(t, c.meta)); got != c.want {
			t.Errorf("%s with %s: %q, want %q", c.node, c.meta, got, c.want)
		}
	}
}

// test_azure_entra.py: a firewall VM becomes an appliance.
func TestHandleVariants(t *testing.T) {
	const vm = "azurerm_linux_virtual_machine.firewall"
	in := tfdata(t, "azure", `{"`+vm+`": ["azurerm_key_vault.secrets"], "azurerm_key_vault.secrets": []}`,
		`{"`+vm+`": {"plan": {"publisher": ""}}}`, `{}`)
	in.Set("original_metadata", dict(t, `{"`+vm+`": {"source_image_reference": "paloaltonetworks"}}`))
	st, env, _ := newState(t, in)
	if err := shaping.HandleVariants(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	wantGraph(t, st, `{"azurerm_key_vault.secrets": [],
		"azurerm_virtual_machine_appliance.firewall": ["azurerm_key_vault.secrets"]}`)
	if !st.Meta.Has(vm) || st.Meta.Len() != 1 {
		t.Errorf("metadata moved: %q", st.Meta.Keys())
	}
}

// The reference stops with an IndexError.
func TestHandleVariantsNodeWithoutDot(t *testing.T) {
	st, env, _ := newState(t, tfdata(t, "aws", `{"aws_instance": []}`, `{}`, `{}`))
	if err := shaping.HandleVariants(t.Context(), st, env); err == nil {
		t.Error("no error")
	}
}

// test_repeated_types.py
func TestGroupRepeatedTypes(t *testing.T) {
	st, _ := run(t, shaping.GroupRepeatedTypes, "aws", many("aws_sqs_queue.q", 10, `"aws_subnet.a": []`), `{}`, `{}`)
	if n := st.Graph.Get("aws_group.aws_sqs_queue").Len(); n != 10 || st.AutoGrouped.Len() != 10 {
		t.Errorf("%d in the box, %d recorded", n, st.AutoGrouped.Len())
	}
	// A resource pointing at its subnet is inside it: nine are left.
	nodes := strings.Replace(many("aws_instance.web", 10, `"aws_subnet.private": []`),
		`"aws_instance.web0": []`, `"aws_instance.web0": ["aws_subnet.private"]`, 1)
	st, _ = run(t, shaping.GroupRepeatedTypes, "aws", nodes, `{}`, `{}`)
	if st.Graph.Has("aws_group.aws_instance") || st.AutoGrouped != nil {
		t.Error("nine instances got a box")
	}
	// Only AWS has a minimum.
	st, _ = run(t, shaping.GroupRepeatedTypes, "gcp", many("google_pubsub_topic.t", 20, `"google_project.p": []`), `{}`, `{}`)
	if st.Graph.Len() != 21 {
		t.Error("GCP got a box")
	}
}

// test_repeated_types.py and test_annotation_groups.py
func TestAutoGroupByType(t *testing.T) {
	group := func(threshold, minimum int) enrich.Step {
		return func(_ context.Context, st *enrich.State, env enrich.Env) error {
			handlers.AutoGroupByType(st, env, []string{"aws_lambda_function"}, threshold, minimum, "aws_group")
			return nil
		}
	}
	nodes := many("aws_instance.web", 12, `"aws_subnet.private": ["aws_instance.web0", "aws_instance.web1"],
		"aws_lambda_function.door": [], "aws_vpc.main": ["aws_subnet.private", "aws_lambda_function.door"],
		"aws_lambda_function.f0": [], "aws_lambda_function.f1": [], "aws_lambda_function.f2": []`)
	st, _ := run(t, group(3, 10), "aws", nodes, `{}`, `{}`)
	if n := st.Graph.Get("aws_group.aws_instance").Len(); n != 10 {
		t.Errorf("%d instances in the box", n)
	}
	wantLinks(t, st, "aws_subnet.private", "aws_instance.web0", "aws_instance.web1")
	wantLinks(t, st, "aws_vpc.main", "aws_subnet.private", "aws_lambda_function.door")
	wantLinks(t, st, "aws_group.aws_lambda_function",
		"aws_lambda_function.f0", "aws_lambda_function.f1", "aws_lambda_function.f2")

	// Members of a user's group do not count.
	lambdas := `"` + notify + `": [], "` + process + `": [], "` + validate + `": []`
	st, _ = run(t, group(3, 0), "aws", `{"aws_group.mine": ["`+notify+`"], `+lambdas+`}`, `{}`, `{}`)
	if st.Graph.Has("aws_group.aws_lambda_function") {
		t.Error("two ungrouped functions got a box")
	}
	st, _ = run(t, group(3, 0), "aws", `{`+lambdas+`}`, `{}`, `{}`)
	wantLinks(t, st, "aws_group.aws_lambda_function", notify, process, validate)
}

// test_annotation_groups.py. Its two replays are in testdata.
func TestPlaceAnnotationGroups(t *testing.T) {
	for _, c := range []struct{ name, provider, nodes, annotations, want, warning string }{
		{
			name: "no annotations", provider: "aws",
			nodes:       `{"aws_group.shared_services": ["aws_kms_key.main"], "aws_kms_key.main": []}`,
			annotations: `{}`,
			want:        `{"aws_group.shared_services": ["aws_kms_key.main"], "aws_kms_key.main": []}`,
		},
		{
			name: "members leave automatic groups", provider: "aws",
			nodes: `{"aws_group.o": ["` + sfn + `", "` + notify + `"], "aws_group.aws_lambda_function": ["` + notify + `"],
				"aws_group.shared_services": ["aws_iam_group.of_services"], "` + notify + `": [], "` + sfn + `": []}`,
			annotations: `{"add": {"aws_group.o": {}}}`,
			want: `{"aws_group.o": ["` + sfn + `", "` + notify + `"],
				"aws_group.shared_services": ["aws_iam_group.of_services"], "` + notify + `": [], "` + sfn + `": []}`,
		},
		{
			name: "nested in the shared container", provider: "azure",
			nodes: `{"azurerm_resource_group.main": ["azurerm_container_registry.acr", "azurerm_storage_account.logs", "azurerm_virtual_network.main"],
				"azurerm_group.p": ["azurerm_container_registry.acr", "azurerm_storage_account.logs"]}`,
			annotations: `{"connect": {"azurerm_group.p": []}}`,
			want: `{"azurerm_resource_group.main": ["azurerm_virtual_network.main", "azurerm_group.p"],
				"azurerm_group.p": ["azurerm_container_registry.acr", "azurerm_storage_account.logs"]}`,
		},
		{
			name: "nested in the innermost shared container", provider: "gcp",
			nodes: `{"google_compute_network.main": ["google_sql_database_instance.main", "tv_gcp_region.central"],
				"tv_gcp_region.central": ["google_redis_instance.cache"],
				"tv_gcp_logical_group.data": ["google_sql_database_instance.main", "google_redis_instance.cache"]}`,
			annotations: `{"add": ["tv_gcp_logical_group.data"]}`,
			want: `{"google_compute_network.main": ["tv_gcp_region.central", "tv_gcp_logical_group.data"],
				"tv_gcp_region.central": ["google_redis_instance.cache"],
				"tv_gcp_logical_group.data": ["google_sql_database_instance.main"]}`,
			warning: "google_redis_instance.cache is not drawn in tv_gcp_logical_group.data: it sits in " +
				"tv_gcp_region.central, which tv_gcp_logical_group.data is not inside. " +
				"Put only resources that share a container in one group.",
		},
		{
			name: "top level", provider: "aws",
			nodes:       `{"aws_group.o": ["` + sfn + `"], "` + sfn + `": ["` + notify + `"]}`,
			annotations: `{"add": {"aws_group.o": {}}}`,
			want:        `{"aws_group.o": ["` + sfn + `"], "` + sfn + `": ["` + notify + `"]}`,
		},
		{
			name: "a group the user placed", provider: "aws",
			nodes: `{"aws_vpc.main": ["aws_subnet.private", "aws_group.app"], "aws_subnet.private": ["aws_lambda_function.api"],
				"aws_group.app": ["aws_lambda_function.worker"]}`,
			annotations: `{"add": {"aws_group.app": {}}, "connect": {"aws_vpc.main": ["aws_group.app"]}}`,
			want: `{"aws_vpc.main": ["aws_subnet.private", "aws_group.app"], "aws_subnet.private": ["aws_lambda_function.api"],
				"aws_group.app": ["aws_lambda_function.worker"]}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, warnings := run(t, shaping.PlaceAnnotationGroups, c.provider, c.nodes, `{}`, c.annotations)
			wantGraph(t, st, c.want)
			if got := strings.Join(warnings, "\n"); got != c.warning {
				t.Errorf("warnings %q, want %q", got, c.warning)
			}
		})
	}
}

// test_simplified_groups.py and test_repeated_types.py
func TestSimplify(t *testing.T) {
	for _, c := range []struct{ name, nodes, want, labels string }{
		{
			name: "a box of removed leaves does not take their links",
			nodes: `{"aws_group.iam_role_policy": ["aws_iam_role_policy.read"],
				"aws_iam_role_policy.read": ["aws_bedrockagent_knowledge_base.docs"],
				"aws_lambda_function.read": ["aws_iam_role.read"], "aws_iam_role.read": ["aws_iam_role_policy.read"],
				"aws_bedrockagent_knowledge_base.docs": []}`,
			want: `{"aws_lambda_function.read": ["aws_bedrockagent_knowledge_base.docs"],
				"aws_bedrockagent_knowledge_base.docs": [],
				"aws_iam_role.summary": ["aws_lambda_function.read", "aws_iam_policy.summary"],
				"aws_group.iam": ["aws_iam_role.summary", "aws_iam_policy.summary"], "aws_iam_policy.summary": []}`,
			labels: `{"aws_iam_role.summary": {"label": "IAM roles ×1"}, "aws_iam_policy.summary": {"label": "IAM policies ×1"}}`,
		},
		{
			name: "a box takes the contents of a removed box",
			nodes: `{"aws_autoscaling_group.web": ["aws_security_group.web"], "aws_security_group.web": ["aws_instance.web"],
				"aws_instance.web": []}`,
			want: `{"aws_autoscaling_group.web": ["aws_instance.web"], "aws_instance.web": []}`,
		},
		{
			name: "shared services of one type",
			nodes: `{"aws_group.shared_services": ["aws_ecr_repository.app[\"web\"]", "aws_ecr_repository.app[\"api\"]", "aws_ssm_parameter.config"],
				"aws_fargate.web": ["aws_ecr_repository.app[\"web\"]"], "aws_ecr_repository.app[\"web\"]": [],
				"aws_ecr_repository.app[\"api\"]": [], "aws_ssm_parameter.config": []}`,
			want: `{"aws_group.shared_services": ["aws_ssm_parameter.config", "aws_ecr_repository.summary"],
				"aws_fargate.web": ["aws_ecr_repository.summary"], "aws_ssm_parameter.config": [], "aws_ecr_repository.summary": []}`,
			labels: `{"aws_ecr_repository.summary": {"label": "ECR Repository ×2"}}`,
		},
		{
			name: "internet gateway",
			nodes: `{"aws_vpc.phone": ["aws_internet_gateway.igw", "aws_subnet.public"], "aws_subnet.public": ["aws_lambda_function.door"],
				"aws_internet_gateway.igw": ["tv_aws_internet.internet"], "aws_lambda_function.door": [],
				"aws_lambda_function.elsewhere": [], "tv_aws_internet.internet": []}`,
			want: `{"aws_internet_gateway.igw": ["tv_aws_internet.internet"], "aws_lambda_function.door": ["aws_internet_gateway.igw"],
				"aws_lambda_function.elsewhere": [], "tv_aws_internet.internet": []}`,
		},
		{
			name: "NAT gateway",
			nodes: `{"aws_vpc.main": ["aws_internet_gateway.igw", "aws_subnet.public", "aws_subnet.private"],
				"aws_subnet.public": ["aws_nat_gateway.nat[0]~1"], "aws_subnet.private": ["aws_instance.app~1", "aws_instance.app~2"],
				"aws_nat_gateway.nat[0]~1": [], "aws_internet_gateway.igw": [], "aws_instance.app~1": [], "aws_instance.app~2": []}`,
			want: `{"aws_internet_gateway.igw": [], "aws_nat_gateway.nat": [], "aws_instance.app": ["aws_nat_gateway.nat"]}`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, _ := run(t, simplify, "aws", c.nodes, `{}`, `{}`)
			wantGraph(t, st, c.want)
			if c.labels == "" {
				c.labels = "null"
			}
			if got, want := graph.PyRepr(st.Annotations.Get("update")), c.labels; want == "null" && got != "None" ||
				want != "null" && got != graph.PyRepr(dict(t, want)) {
				t.Errorf("labels %s, want %s", got, want)
			}
		})
	}
}

// The reference stops with an AttributeError.
func TestSimplifyWithoutRoomForLabels(t *testing.T) {
	st, env, _ := newState(t, tfdata(t, "aws", `{"aws_iam_role.a": []}`, `{}`, `{"update": null}`))
	if err := shaping.Simplify(st, env); err == nil {
		t.Error("no error")
	}
}

// TestLastStepsInARow also checks the exported graph.
func TestLastStepsInARow(t *testing.T) {
	paritytest.RunPipelineParity(t, "group_repeated_types", "place_annotation_groups",
		paritytest.WithStepFor(func(*paritytest.Case) enrich.Step {
			steps := []enrich.Step{shaping.GroupRepeatedTypes, shaping.PlaceAnnotationGroups}
			return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
				step := steps[0]
				steps = steps[1:]
				return step(ctx, st, env)
			}
		}))
}
