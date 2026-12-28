package build_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/build"
	"github.com/0xnyn/gocasso/internal/scene/label"
)

// visible is what can be read on the card of a node.
func visible(x scene.Box) string { return strings.Join(x.Lines, " ") }

// twins returns pairs of nodes of one container whose labels look the same,
// although their whole labels are not.
func twins(s *scene.Scene) []string {
	var out []string
	first := map[[2]any]scene.Box{}
	for _, x := range s.Boxes {
		if x.Kind != scene.Node {
			continue
		}
		key := [2]any{x.Parent, visible(x)}
		if other, ok := first[key]; ok && other.Label != x.Label {
			out = append(out, other.Name+" and "+x.Name+": "+visible(x))
		} else if !ok {
			first[key] = x
		}
	}
	return out
}

// address is that of a resource, without the numbers of copies.
var copyNumber = regexp.MustCompile(`(\[\d+\])?(~\d+)?$`)

// doubles returns pairs of nodes anywhere in a diagram that look the same, unless
// they are copies of one resource in different containers, or the user named them.
func doubles(s *scene.Scene, named func(node string) bool) []string {
	var out []string
	first := map[string][]scene.Box{}
	for _, x := range s.Boxes {
		if x.Kind != scene.Node || strings.TrimSpace(visible(x)) == "" || named(x.Name) {
			continue
		}
		for _, o := range first[visible(x)] {
			if o.Parent == x.Parent || copyNumber.ReplaceAllString(o.Name, "") != copyNumber.ReplaceAllString(x.Name, "") {
				out = append(out, o.Name+" and "+x.Name+": "+visible(x))
			}
		}
		first[visible(x)] = append(first[visible(x)], x)
	}
	return out
}

// Within one container no two nodes have the same visible label, unless their
// whole labels are the same; and every label fits its card.
func TestLabelsAreDistinct(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []label.Mode{label.PrettyNames, label.AddressNames, label.ResourceNames} {
		nodes, cut, before := 0, 0, 0
		for _, c := range cases {
			st, err := c.State()
			if err != nil {
				t.Fatal(err)
			}
			s, _ := scenes(t, st, build.Options{Names: mode})
			if same := twins(s); len(same) > 0 {
				t.Errorf("mode %d, %s: %q", mode, c.Name, same)
			}
			if same := doubles(s, func(node string) bool { return strings.Contains(graph.PyRepr(st.Annotations.Get("update")), node) }); len(same) > 0 {
				t.Errorf("mode %d, %s: %q", mode, c.Name, same)
			}
			old, _ := scenes(t, st, build.Options{Names: mode, Reference: true})
			full := map[string]string{}
			for _, x := range s.Boxes {
				full[x.Name] = x.Label
				if x.Kind != scene.Node {
					continue
				}
				nodes++
				if os.Getenv("GOCASSO_SHOW_LABELS") == "same" && strings.HasSuffix(x.Label, ")") {
					t.Logf("SAME %d %s: %q for %s", mode, c.Name, x.Lines, x.Name)
				}
				if strings.Contains(visible(x), "…") {
					cut++
					if os.Getenv("GOCASSO_SHOW_LABELS") != "" {
						t.Logf("%d %s: %q for %q", mode, c.Name, x.Lines, x.Label)
					}
				}
				if len(x.Lines) > 3 || slices.ContainsFunc(x.Lines, func(l string) bool { return len([]rune(l)) > 40 }) {
					t.Errorf("mode %d, %s: %s has the lines %q", mode, c.Name, x.Name, x.Lines)
				}
			}
			for i := range old.Boxes {
				old.Boxes[i].Label = full[old.Boxes[i].Name]
			}
			before += len(twins(old))
		}
		t.Logf("mode %d: %d labels, %d shortened; as the reference does it, %d look like another", mode, nodes, cut, before)
	}
}

// The cases of the acceptance test.
func TestShortenedLabels(t *testing.T) {
	t.Parallel()
	s, _ := scenes(t, state(t, `
		aws_vpc.main: aws_cloudwatch_metric_alarm.cpu_utilization_high aws_cloudwatch_metric_alarm.cpu_utilization_low aws_instance.web`, ""), build.Options{})
	got := map[string]string{}
	for _, x := range s.Boxes {
		got[x.Name] = strings.Join(x.Lines, "|")
	}
	for name, want := range map[string]string{
		"aws_cloudwatch_metric_alarm.cpu_utilization_high": "CloudWatch … Alarm|Cpu Utilization|High",
		"aws_cloudwatch_metric_alarm.cpu_utilization_low":  "CloudWatch … Alarm|Cpu Utilization|Low",
		"aws_instance.web": "EC2 Web",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	s, _ = scenes(t, state(t, "azurerm_subnet.a: azurerm_linux_virtual_machine_scale_set.orders azurerm_linux_virtual_machine_scale_set.invoices", ""), build.Options{})
	for _, x := range s.Boxes {
		if _, name, _ := strings.Cut(x.Name, "scale_set."); name != "" && !strings.EqualFold(x.Lines[len(x.Lines)-1], name) {
			t.Errorf("%s: %q", x.Name, x.Lines)
		}
	}
}
