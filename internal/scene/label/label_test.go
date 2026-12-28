package label_test

import (
	"html"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene/label"
)

// TestReference compares every label mode, for every node of every case, with
// what the reference's functions return.
func TestReference(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.RecordedCases(true)
	if err != nil {
		t.Fatal(err)
	}
	want, err := enginetest.Reference()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, c := range cases {
		drawing, ok := want[c.Name]
		if !ok {
			t.Errorf("%s is not recorded", c.Name)
			continue
		}
		total += len(drawing.Labels) * 7
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			st, err := c.State()
			if err != nil {
				t.Fatal(err)
			}
			provider := st.Provider()
			if provider == "" {
				p, err := graph.ProviderOfGraph(st.Graph)
				if err != nil {
					t.Fatal(err)
				}
				provider = string(p)
			}
			p, err := rules.Lookup(provider)
			if err != nil {
				t.Fatal(err)
			}
			for i, mode := range []label.Mode{label.PrettyNames, label.AddressNames, label.ResourceNames} {
				l, err := label.New(st, rules.Common(), p, label.Options{Mode: mode, Reference: true})
				if err != nil {
					t.Fatal(err)
				}
				check := func(node, what, got string, want any) {
					t.Helper()
					if s, _ := want.(string); html.UnescapeString(s) != got {
						t.Errorf("%s, mode %d, %s: got %q, want %q", node, mode, what, got, want)
					}
				}
				for node, w := range drawing.Labels {
					if i == 0 {
						check(node, "range", l.CIDR(node), w[0])
					}
					check(node, "card", strings.Join(l.Node(node), "\n"), w[1+2*i])
					caption, _ := w[2+2*i].(string)
					check(node, "box", l.Box(node), strings.Join(strings.Fields(caption), " "))
				}
			}
		})
	}
	t.Logf("%d labels", total)
}

// TestNamesAreNoTypes is the correction of KW-123: only the type decides whether
// a node has a label.
func TestNamesAreNoTypes(t *testing.T) {
	t.Parallel()
	p, err := rules.Lookup("aws")
	if err != nil {
		t.Fatal(err)
	}
	labels := func(reference bool, node string) []string {
		t.Helper()
		st := &enrich.State{Graph: graph.NewGraph()}
		l, err := label.New(st, rules.Common(), p, label.Options{Reference: reference})
		if err != nil {
			t.Fatal(err)
		}
		texts := []string{strings.Join(l.Node(node), " "), l.Box(node)}
		if !reference {
			texts = append(texts, l.Cards([]string{node}, false)[node].Full)
		}
		return texts
	}
	for node, want := range map[string]string{
		"aws_sqs_queue.random_jobs": "SQS Queue Random Jobs", "module.empty_vpc.aws_sqs_queue.jobs": "SQS Queue Jobs",
		"aws_sqs_queue.blank": "SQS Queue Blank", "random_pet.name": "", "null_resource.wait": "", "tv_blank.empty~1": "",
		"module.a.random_id.x": "",
	} {
		for _, got := range labels(false, node) {
			if strings.TrimSpace(got) != want {
				t.Errorf("%s: %q, want %q", node, got, want)
			}
		}
		for _, got := range labels(true, node) {
			if strings.TrimSpace(got) != "" {
				t.Errorf("%s: the reference has no label, not %q", node, got)
			}
		}
	}
}

// A security group that was split has its own name in each part, not that of the
// resource in it as well.
func TestPartsOfSecurityGroups(t *testing.T) {
	t.Parallel()
	p, err := rules.Lookup("aws")
	if err != nil {
		t.Fatal(err)
	}
	st := &enrich.State{Graph: graph.NewGraph(), NodeList: graph.NewNames(
		"aws_security_group.alb", "aws_security_group.alb_internal", "module.db.aws_security_group.db[0]~1", "aws_ecs_service.this")}
	for node, want := range map[string][2]string{
		"aws_security_group.alb_this~1":         {"Security Group ALB", "Security Group ALB This"},
		"aws_security_group.alb_aws_lb_this~3":  {"Security Group ALB", "Security Group ALB LB This"},
		"aws_security_group.alb":                {"Security Group ALB", "Security Group ALB"},
		"aws_security_group.alb_internal":       {"Security Group ALB Internal", "Security Group ALB Internal"},
		"aws_security_group.alb_internal_api~2": {"Security Group ALB Internal", "Security Group ALB Internal API"},
		"aws_security_group.other_this":         {"Security Group Other This", "Security Group Other This"},
	} {
		for i, reference := range []bool{false, true} {
			l, err := label.New(st, rules.Common(), p, label.Options{Reference: reference})
			if err != nil {
				t.Fatal(err)
			}
			if got := l.Box(node); got != want[i] {
				t.Errorf("%s, reference %t: %q, want %q", node, reference, got, want[i])
			}
		}
	}
}
