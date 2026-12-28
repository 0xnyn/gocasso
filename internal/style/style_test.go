package style_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/style"
)

func set(t *testing.T, provider string) (*style.Set, *icons.Table) {
	t.Helper()
	table, err := icons.For(provider)
	if err != nil {
		t.Fatal(err)
	}
	return style.For(table, icons.Common()), table
}

// The conventions of Appendix C, section 4.3.
func TestConventions(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		provider, typ, caption string
		onCloud                bool
		stroke, fill, ink      string
		dashed                 bool
		side                   scene.Side
		align                  scene.Align
		icon                   bool
	}{
		{"aws", "aws_vpc", "VPC", true, "#8C4FFF", "", "#2D3436", false, scene.Top, scene.Left, true},
		{"aws", "aws_subnet", "Subnet Public A", false, "#248814", "", "#2D3436", false, scene.Top, scene.Left, true},
		{"aws", "aws_subnet", "Subnet App", false, "#147EBA", "", "#2D3436", false, scene.Top, scene.Left, true},
		{"aws", "tv_aws_az", "Zone", false, "#3399FF", "", "#3399FF", true, scene.Top, scene.Center, false},
		{"aws", "aws_security_group", "SG", false, "#FF0000", "", "#FF0000", false, scene.Top, scene.Center, false},
		{"azure", "azurerm_virtual_network", "VNet", false, "#0078D4", "#E8F4FC", "#2D3436", true, scene.Bottom, scene.Right, true},
		{"azure", "azurerm_subnet", "Subnet", false, "#CCCCCC", "#FFFFFF", "#2D3436", false, scene.Bottom, scene.Left, true},
		{"azure", "tv_azurerm_zone", "Zone 1", false, "#FFB900", "#FAFAFA", "#2D3436", false, scene.Bottom, scene.Center, false},
		{"gcp", "google_compute_network", "VPC", true, "#000000", "", "#FFFFFF", false, scene.Top, scene.Left, false},
		{"gcp", "google_compute_network", "VPC", false, "#000000", "", "#202124", false, scene.Top, scene.Left, false},
		{"gcp", "google_compute_subnetwork", "Subnet", false, "#174EA6", "#E4EEFD", "#202124", true, scene.Top, scene.Left, false},
	} {
		s, _ := set(t, tt.provider)
		f, ok := s.Container(tt.typ, tt.caption, tt.onCloud)
		if !ok {
			t.Errorf("%s is not a container", tt.typ)
			continue
		}
		if f.Style.Stroke != tt.stroke || f.Style.Fill != tt.fill || f.Ink != tt.ink || f.Style.Dashed != tt.dashed ||
			f.Side != tt.side || f.Align != tt.align || (f.Icon != "") != tt.icon || f.Text != tt.caption {
			t.Errorf("%s %q: %+v", tt.typ, tt.caption, f)
		}
	}
}

func TestEveryContainerHasAFrame(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"aws", "azure", "gcp"} {
		s, table := set(t, p)
		cloud, err := s.Cloud()
		if err != nil || cloud.Text == "" && cloud.Icon == "" {
			t.Errorf("%s: cloud %+v, %v", p, cloud, err)
		}
		for _, c := range table.ContainerTypes {
			f, ok := s.Container(c.Type, "x", false)
			if !ok || f.Pad <= 0 || f.Size <= 0 || !f.Style.Visible() || f.Text != "x" && f.Icon == "" {
				t.Errorf("%s: %+v", c.Type, f)
			}
		}
		if _, ok := s.Container("no_such_type", "x", false); ok {
			t.Errorf("%s: a frame for an unknown type", p)
		}
	}
}

func TestColor(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"#abcdef": "#ABCDEF", "abcdef": "#ABCDEF", "#abc": "#AABBCC", "Red": "#FF0000", "": "-", "#12345": "-",
		`red" x="`: "-", "+12345": "-", "zzzzzz": "-",
	} {
		if got := style.Color(in, "-"); got != want {
			t.Errorf("%q is %s, want %s", in, got, want)
		}
	}
	// From the reference's test_flow_colours.py.
	for in, want := range map[string]string{"#FFD600": style.Ink, "#FFFFFF": style.Ink, "#5B9BD5": "#FFFFFF", "#E74C3C": "#FFFFFF"} {
		if got := style.Ground(in); got != want {
			t.Errorf("the ground for %s is %s, want %s", in, got, want)
		}
	}
}
