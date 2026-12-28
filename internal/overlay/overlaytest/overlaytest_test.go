package overlaytest_test

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/overlaytest"
)

const fixtures = "../../../testdata/overlay/"

func finished(t *testing.T, golden, plan string) *enrich.State {
	t.Helper()
	st, err := overlaytest.Finished(t.Context(), golden, fixtures+"plans/"+plan)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", what, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// Each edited plan goes the whole way: base graph, all steps, then the signs on
// the nodes. Nodes that no planned resource stands behind have none.
func TestPlanOnNodes(t *testing.T) {
	t.Parallel()
	const lb = "module.gce-lb-http.google_compute_"
	for name, tt := range map[string]struct {
		golden, summary string
		marks           map[string]string // those with a sign
		notDrawn        []string
	}{
		"mixed.json": {
			golden: "aws/s3-notification-lambda", summary: "1 to create, 1 to update, 2 to replace, 1 to delete, 1 unchanged",
			marks: map[string]string{
				"aws_lambda_function.image_processor": "~", "aws_lambda_permission.allow_s3": "±", "aws_s3_bucket.uploads": "±",
				"aws_s3_bucket_notification.upload_notification": "+",
			},
			notDrawn: []string{"aws_sqs_queue.retired delete"}, // its block is gone
		},
		"destroy.json": {
			golden: "aws/s3-notification-lambda", summary: "5 to delete",
			marks: map[string]string{
				"aws_lambda_function.image_processor": "-", "aws_lambda_permission.allow_s3": "-", "aws_s3_bucket.uploads": "-",
				"aws_s3_bucket_notification.upload_notification": "-", "aws_iam_role.lambda_role": "-",
			},
		},
		"count.json": { // instances of a count; a merged node; a deposed object
			golden: "aws/eks-basic", summary: "2 to update, 2 to delete, 20 unchanged, 1 left-over object(s) to delete",
			marks: map[string]string{
				"aws_subnet.private[1]~2": "-", "aws_route_table_association.private[1]~2": "-",
				"aws_eks_node_group.main": "~", "aws_eip.elastic_ip": "~", "aws_nat_gateway.main": "~",
			},
		},
		"merged.json": { // a family in one node, redrawn as a variant and copied
			golden: "aws/waf-alb", summary: "1 to create, 2 to update, 1 to replace, 9 unchanged",
			marks: map[string]string{
				"aws_lb.elb": "~", "aws_alb.elb~1": "~", "aws_alb.elb~2": "~",
				"aws_security_group.alb_elb~1": "~", "aws_security_group.alb_elb~2": "~", "aws_wafv2_web_acl.waf": "~",
			},
		},
		"foreach.json": { // for_each keys and modules
			golden: "gcp/gcp-us10-lb-http", summary: "1 to update, 1 to replace, 1 to delete, 8 unchanged",
			marks: map[string]string{
				lb + `backend_service.default["default"]~1`: "~", lb + `health_check.default["default"]`: "-",
				lb + "global_address.default[0]~1": "±",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := finished(t, tt.golden, name)
			d := overlay.ReadPlan(st, overlay.NewRedactor(st, false))
			if d.Summary() != tt.summary {
				t.Errorf("summary: %s", d.Summary())
			}
			p := d.Place(overlay.NewPlanIndex(st, nil))
			got := map[string]string{}
			for node, m := range p.Marks() {
				if m.Text != "" {
					got[node] = m.Text
				}
			}
			if !maps.Equal(got, tt.marks) {
				t.Errorf("marks: %v", got)
			}
			var lost []string
			for _, c := range p.NotDrawn {
				lost = append(lost, c.Address+" "+c.Action.String())
			}
			equal(t, "not drawn", lost, tt.notDrawn)
		})
	}
}

// Several resources in one node: the sign says that something in it changes, the
// title what.
func TestMergedNode(t *testing.T) {
	t.Parallel()
	st := finished(t, "aws/waf-alb", "merged.json")
	p := overlay.ReadPlan(st, overlay.NewRedactor(st, false)).Place(overlay.NewPlanIndex(st, nil))
	a := p.Actions["aws_alb.elb~2"]
	if !a.Mixed || a.Action != overlay.Update || a.Mark().Title != "update: 1, replace: 1, no change: 1" {
		t.Errorf("%+v %+v", a, a.Mark())
	}
	var about []string
	for _, f := range p.Nodes["aws_alb.elb~2"] {
		about = append(about, f.Address)
	}
	equal(t, "resources", about, []string{"aws_lb.main", "aws_lb_listener.http", "aws_lb_target_group.main"})
}

func TestPlanRows(t *testing.T) {
	t.Parallel()
	st := finished(t, "aws/s3-notification-lambda", "mixed.json")
	rows := func(show bool) []string {
		var out []string
		for _, f := range overlay.ReadPlan(st, overlay.NewRedactor(st, show)).Overlay.Facts {
			for _, r := range f.Rows {
				_, name, _ := strings.Cut(f.Address, ".")
				out = append(out, name+" "+r.Label+": "+r.Text)
			}
		}
		return out
	}
	want := []string{
		"lambda_role Action: no change",
		"image_processor Action: update",
		"image_processor environment[0].variables.API_KEY: (sensitive) → (sensitive)",
		`image_processor environment[0].variables.LEVEL: "info" → "debug"`,
		`image_processor last_modified: "image_processor-last_modified" → (known after apply)`,
		"image_processor memory_size: 128 → 256",
		"allow_s3 Action: replace (create, then delete)",
		"allow_s3 Reason: replace because cannot update",
		`allow_s3 id: "allow_s3-id" → (known after apply)`,
		`allow_s3 statement_id: "OldS3Invoke" → "AllowS3Invoke" (forces replacement)`,
		"uploads Action: replace (delete, then create)",
		"uploads Reason: replace because cannot update",
		`uploads arn: "uploads-arn" → (known after apply)`,
		`uploads bucket: "old-uploads-bucket" → "image-uploads-bucket" (forces replacement)`,
		`uploads id: "uploads-id" → (known after apply)`,
		"upload_notification Action: create",
		"retired Action: delete",
		"retired Reason: delete because no resource config",
		"retired delay_seconds: 5 → null",
		`retired id: "retired-id" → null`,
		`retired name: "retired" → null`,
	}
	equal(t, "rows", rows(false), want)
	want[2] = `image_processor environment[0].variables.API_KEY: "old-key-value-1" → "new-key-value-2"`
	equal(t, "with secrets", rows(true), want)
}

// Terraform's graph is one of the code, so package build cannot place a resource
// whose block is gone. DrawableChanges takes it out.
func TestDrawableChanges(t *testing.T) {
	t.Parallel()
	c, err := overlaytest.Case("aws/s3-notification-lambda")
	if err != nil {
		t.Fatal(err)
	}
	read := func(data []byte, err error) *graph.Dict {
		if err != nil {
			t.Fatal(err)
		}
		d, err := overlaytest.Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	plan := read(os.ReadFile(fixtures + "plans/mixed.json"))
	st, err := build.New(build.Input{Plan: plan, Graph: read(c.File("tfgraph.json"))})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.MakeGraph(st); err == nil || !strings.Contains(err.Error(), "aws_sqs_queue.retired") {
		t.Fatalf("package build takes the plan as it is now (%v): DrawableChanges is no longer needed", err)
	}
	if n := len(overlay.DrawableChanges(plan).Items); n != 5 {
		t.Errorf("%d changes, want 5", n)
	}
	plan.Delete("configuration") // then the reason decides
	if n := len(overlay.DrawableChanges(plan).Items); n != 5 {
		t.Errorf("%d changes without configuration, want 5", n)
	}
}

func TestDrift(t *testing.T) {
	t.Parallel()
	st := finished(t, "aws/s3-notification-lambda", "mixed.json")
	r := overlay.NewRedactor(st, false)
	data, err := os.ReadFile(fixtures + "plans/mixed-state.json")
	if err != nil {
		t.Fatal(err)
	}
	state, err := overlay.ReadState("state", data, r)
	if err != nil {
		t.Fatal(err)
	}
	d, err := overlay.ReadDrift(st, state, r)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range d.Entries {
		line := fmt.Sprintf("%s: %s, plan: %s", e.Address, e.Kind, e.Planned)
		for _, a := range e.Attributes {
			line += "; " + a.Path + " " + a.Text()
		}
		if len(e.NotCompared) > 0 {
			line += fmt.Sprintf("; not compared %v", e.NotCompared)
		}
		got = append(got, line)
	}
	equal(t, "entries", got, []string{
		"aws_dynamodb_table.by_hand: only in state, plan: no change",
		`aws_lambda_function.image_processor: differs, plan: update; environment[0].variables.LEVEL "info" → "debug"; memory_size 512 → 256; not compared [environment]`,
		`aws_lambda_permission.allow_s3: differs, plan: replace; statement_id "OldS3Invoke" → "AllowS3Invoke"`,
		`aws_s3_bucket.uploads: differs, plan: replace; bucket "old-uploads-bucket" → "image-uploads-bucket"`,
		"aws_s3_bucket_notification.upload_notification: only in code, plan: create",
		"aws_sqs_queue.retired: only in state, plan: delete",
	})
	if want := "1 in sync, 3 differ, 2 only in the state, 1 only in the configuration, 0 changed outside Terraform"; d.Summary() != want {
		t.Errorf("summary: %s", d.Summary())
	}
	p := overlay.NewPlanIndex(st, nil).Place(d.Overlay)
	marks := map[string]string{}
	for node, m := range d.Marks(p) {
		marks[node] = m.Text
	}
	if want := map[string]string{
		"aws_lambda_function.image_processor": "≠", "aws_lambda_permission.allow_s3": "≠", "aws_s3_bucket.uploads": "≠",
		"aws_s3_bucket_notification.upload_notification": "+",
	}; !maps.Equal(marks, want) {
		t.Errorf("marks: %v", marks)
	}
	var unknown []string
	for _, f := range p.Unknown {
		unknown = append(unknown, f.Address)
	}
	equal(t, "unknown", unknown, []string{"aws_dynamodb_table.by_hand", "aws_sqs_queue.retired"})
	if text := fmt.Sprint(d); strings.Contains(text, "old-key") || strings.Contains(text, "new-key") {
		t.Error("a secret gets through")
	}
	if _, err := overlay.ReadDrift(&enrich.State{}, state, r); err == nil {
		t.Error("no error without a plan")
	}
}

// The one golden case that is deployed: real updates, and real changes outside
// Terraform. Each attribute that differs is one row, and nothing else is.
func TestRealPlan(t *testing.T) {
	t.Parallel()
	c, err := overlaytest.Case("aws/nested-modules")
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.State(paritytest.LastStep + 1)
	if err != nil {
		t.Fatal(err)
	}
	r := overlay.NewRedactor(st, false)
	d := overlay.ReadPlan(st, r)
	if d.Summary() != "6 to update, 117 unchanged" {
		t.Error(d.Summary())
	}
	for _, c := range d.Changes {
		if want := map[bool]int{true: 1}[c.Action == overlay.Update]; len(c.Attributes) != want {
			t.Errorf("%s: %v", c.Address, c.Attributes)
		}
	}
	drift, err := overlay.ReadDrift(st, overlay.Overlay{Source: "empty"}, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.Outside) != 6 || len(drift.Of(overlay.OnlyInCode)) != 123 {
		t.Error(drift.Summary())
	}
}

func TestCostsOnNodes(t *testing.T) {
	t.Parallel()
	c, err := overlaytest.Case("aws/eks-basic")
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.State(paritytest.LastStep + 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fixtures + "infracost-eks-basic.json")
	if err != nil {
		t.Fatal(err)
	}
	costs, err := overlay.ReadCosts("costs.json", data, overlay.NewRedactor(st, false))
	if err != nil {
		t.Fatal(err)
	}
	p := costs.Place(overlay.NewPlanIndex(st, nil), st.Graph, overlay.BoxesOf(st))
	marks := p.Marks()
	for node, want := range map[string]string{
		"aws_eks_node_group.main~1":           "$65+ $64.80 a month, and more that is not known",
		"aws_nat_gateway.main":                "$42 $41.85 a month",
		"aws_cloudwatch_log_group.cloudwatch": "? cost not known",
		"aws_eip.elastic_ip":                  "? cost not known",
		"aws_subnet.public[0]~1":              "$107+ $106.65 a month for all in it, and more that is not known", // a node group and the gateway
		"aws_subnet.private[0]~1":             "$65+ $64.80 a month for all in it, and more that is not known",
		// The node group is in four subnets, and counts once.
		"aws_vpc.main":                       "$107+ $106.65 a month for all in it, and more that is not known",
		"aws_account.eks_control_plane_main": "$73 $73.00 a month for all in it",
		"aws_route_table.public":             " ",
	} {
		if got := marks[node].Text + " " + marks[node].Title; got != want {
			t.Errorf("%s: %q, want %q", node, got, want)
		}
	}
	if got := p.Drawn.Monthly.FloatString(3) + " " + p.NotDrawn.Monthly.FloatString(3) + " " + costs.Total.FloatString(3); got != "179.650 7.592 187.242" {
		t.Errorf("totals: %s", got)
	}
}
