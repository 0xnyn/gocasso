package graph

import (
	"slices"
	"strings"
	"testing"
)

func TestReferences(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"${aws_vpc.my-vpc.id}":                                  "aws_vpc.my-vpc",
		"${aws_x.web.id} ${aws_x.web_admin.id} aws_x.web":       "aws_x.web aws_x.web_admin",
		`${module.net["a.b"].module.x.aws_subnet.s[1].id}`:      `module.net["a.b"].module.x.aws_subnet.s[1]`,
		`['${aws_subnet.this["a.x"].id}', data.aws_ami.a.id]`:   `aws_subnet.this["a.x"] data.aws_ami.a`,
		"${aws_subnet.s[count.index].id}":                       "aws_subnet.s*",
		"${aws_subnet.s[*].id} ${aws_subnet.t.*.id}":            "aws_subnet.s* aws_subnet.t*",
		"${aws_subnet.s[local.m[each.key]].id}":                 "aws_subnet.s*",
		"my_aws_vpc.x x.aws_vpc.y aws_vpc module.a.vpc_id aws_": "",
		"arn:aws:s3:::aws_x":                                    "",
		"${module.a.aws_vpc.b.id}":                              "module.a.aws_vpc.b",
		"${azurerm_subnet.ä-1.id} google_x_y.z":                 "azurerm_subnet.ä-1 google_x_y.z",
		"${aws_subnet.s[":                                       "aws_subnet.s*",
	} {
		var got []string
		for _, r := range References(text) {
			s := r.String()
			if r.Any {
				s += "*"
			}
			got = append(got, s)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("References(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestSameResource(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		link, target string
		want         bool
	}{
		{"aws_x.web", "aws_x.web", true},
		{"aws_x.web[0]~1", "aws_x.web", true},
		{"aws_x.web~3", "aws_x.web", true},
		{`aws_x.web["a.b"]`, "aws_x.web", true},
		{"aws_x.web[0]~1", "aws_x.web[0]", true},
		{"aws_x.web[1]~2", "aws_x.web[0]", false},
		{"aws_x.web~2", "aws_x.web~1", false},
		{"aws_x.web_admin", "aws_x.web", false},
		{"aws_x_y.web", "aws_x.web", false},
		{"module.a.aws_x.web", "aws_x.web", false},
		{"module.a.aws_x.web", "module.a.aws_x.web", true},
		{"module.b.aws_x.web", "module.a.aws_x.web", false},
		{"aws_x.web", "aws_x.web[0]", false},
		{"no address", "no address", true},
		{"no address 2", "no address", false},
	} {
		if got := SameResource(c.link, c.target); got != c.want {
			t.Errorf("SameResource(%q, %q) = %t", c.link, c.target, got)
		}
	}
	g := NewGraph()
	g.SetLinks("a.a", "module.m.aws_x.web~1", "aws_x.web_admin")
	g.SetLinks("b.b", "aws_x.web[2]")
	g.SetLinks("c.c", "aws_x_y.web")
	if got := Parents(g, "aws_x.web"); !slices.Equal(got, []string{"b.b"}) {
		t.Errorf("Parents = %q", got)
	}
	if got := Parents(g, "aws_x.*"); !slices.Equal(got, []string{"a.a", "b.b"}) {
		t.Errorf("Parents of a type = %q", got)
	}
}

func TestIsLike(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		node, pattern string
		want          bool
	}{
		{"aws_vpc.main", "aws_vpc", true},
		{"module.a.aws_vpc.main[0]~1", "aws_vpc.", true},
		{"aws_vpc_endpoint.s3", "aws_vpc", false},
		{"module.aws_vpc.aws_instance.a", "aws_vpc", false},
		{"aws_instance.aws_vpc", "aws_vpc", false},
		{"aws_cloudfront_distribution.cdn", "aws_cloudfront", true},
		{"aws_eks_cluster.a", "aws_eks", true},
		{"azurerm_linux_virtual_machine.vm", "_virtual_machine.", true},
		{"azurerm_linux_virtual_machine_scale_set.vm", "_virtual_machine.", false},
		{"aws_eks_node_group.g~1", "eks_node_group", true},
		{"helm_release.k", "helm_release", true},
		{"tv_gcp_region.a", "tv_gcp_region.", true},
		{"anything", "", true},
		{"aws_vpc.main~2", "aws_vpc.main", true},
	} {
		if got := IsLike(c.node, c.pattern); got != c.want {
			t.Errorf("IsLike(%q, %q) = %t", c.node, c.pattern, got)
		}
	}
}

func TestCompareNames(t *testing.T) {
	t.Parallel()
	names := []string{"x~10", "x~2", "x~1", "a[10]~11", "a[9]~10", "x", "x~02", "b"}
	slices.SortFunc(names, CompareNames)
	if got := strings.Join(names, " "); got != "a[9]~10 a[10]~11 b x x~1 x~02 x~2 x~10" {
		t.Errorf("sorted: %s", got)
	}
}

// NoModuleName finds the last two parts without splitting the name; this is the
// definition it has to agree with.
func TestNoModuleNameIsTheLastTwoParts(t *testing.T) {
	t.Parallel()
	pieces := []string{"module.", "a", ".", "[", "]", `"`, "~1", "aws_x", `["k.v"]`, "ü", "module"}
	n := len(pieces)
	for i := range n * n * n * n * n {
		var b strings.Builder
		for k := i; k > 0; k /= n {
			b.WriteString(pieces[k%n])
		}
		name, want := b.String(), b.String()
		if parts := AddressParts(name); strings.Contains(name, "module.") && len(parts) > 1 {
			want = parts[len(parts)-2] + "." + parts[len(parts)-1]
		}
		if got := NoModuleName(name); got != want {
			t.Fatalf("NoModuleName(%q) = %q, want %q", name, got, want)
		}
	}
}
