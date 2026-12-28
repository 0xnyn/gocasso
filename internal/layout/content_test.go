package layout_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/layered"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

// zone adds a zone with a server and a database, in the order given.
func (b *builder) zone(parent int, name string, types ...string) []int {
	z := b.box(parent, scene.Container, "AvailabilityZone")
	b.Boxes[z].Label, b.Boxes[z].Type = name, "aws_az"
	out := []int{z}
	for _, t := range types {
		i := b.box(z, scene.Node, "")
		b.Boxes[i].Type, b.Boxes[i].Label = t, t+" "+name[len(name)-1:]
		out = append(out, i)
	}
	return out
}

func TestContent(t *testing.T) {
	t.Parallel()
	b := &builder{}
	vpc := b.box(-1, scene.Container, "VPCgroup")
	one, two := b.zone(vpc, "zone 1", "web", "db"), b.zone(vpc, "zone 2", "db", "web")
	other := b.zone(vpc, "zone 3", "db")
	x, kind := layout.Content(&b.Scene, one[0])
	y, same := layout.Content(&b.Scene, two[0])
	if kind != same || len(x) != 2 || x[0] != one[2] || y[0] != two[1] {
		t.Errorf("%v %q and %v %q", x, kind, y, same)
	}
	if _, k := layout.Content(&b.Scene, other[0]); k == kind {
		t.Error("another content is of the same kind")
	}
}

// Zones that hold the same things show them alike, although their lines and the
// order in the scene would have it otherwise.
func TestZonesAlike(t *testing.T) {
	t.Parallel()
	b := &builder{}
	vpc := b.box(-1, scene.Container, "VPCgroup")
	one, two := b.zone(vpc, "zone 1", "web", "db", "log"), b.zone(vpc, "zone 2", "log", "db", "web")
	user := b.box(-1, scene.Node, "")
	b.edge(scene.Flow, user, one[1])
	b.edge(scene.Flow, user, two[3])
	b.edge(scene.Flow, one[1], one[2])
	b.edge(scene.Flow, two[3], two[2])
	g := lay(t, layered.Engine{}, &b.Scene)
	if m := measure.Of(&b.Scene, g); m.ZonePairs != 1 || m.ZoneMixed != 0 {
		t.Errorf("%d of %d pairs are mixed", m.ZoneMixed, m.ZonePairs)
	}
	// The metric sees the difference: exchange two in one zone.
	g.Boxes[one[1]], g.Boxes[one[2]] = g.Boxes[one[2]], g.Boxes[one[1]]
	if m := measure.Of(&b.Scene, g); m.ZoneMixed != 1 {
		t.Error("zones that differ count as alike")
	}
}

// A gateway whose only line leads to the internet below is at the lower side of
// its network.
func TestNearWhereItLeads(t *testing.T) {
	t.Parallel()
	b := &builder{}
	vpc := b.box(-1, scene.Container, "VPCgroup")
	gateway, balancer, server := b.box(vpc, scene.Node, ""), b.box(vpc, scene.Node, ""), b.box(vpc, scene.Node, "")
	users, internet := b.box(-1, scene.Node, ""), b.box(-1, scene.Node, "")
	b.edge(scene.Flow, users, balancer)
	b.edge(scene.Flow, balancer, server)
	b.edge(scene.Flow, gateway, internet)
	g := lay(t, layered.Engine{}, &b.Scene)
	if g.Boxes[internet].Y < g.Boxes[vpc].Bottom() {
		t.Fatal("the internet is not below the network; the test is of no use")
	}
	if g.Boxes[gateway].Y <= g.Boxes[balancer].Y || measure.Of(&b.Scene, g).Upstream != 0 {
		t.Errorf("the gateway is at %v, the balancer at %v", g.Boxes[gateway], g.Boxes[balancer])
	}
}

// What has no lines goes beside a tall diagram, not on top of it.
func TestAside(t *testing.T) {
	t.Parallel()
	b := &builder{}
	cloud := b.box(-1, scene.Container, "AWSGroup")
	shared := b.box(cloud, scene.Container, "GenericGroup")
	for range 6 {
		b.box(shared, scene.Node, "")
	}
	network := b.box(cloud, scene.Container, "VPCgroup")
	last := -1
	for range 4 {
		subnet := b.box(network, scene.Container, "SubnetGroup")
		for range 3 {
			i := b.box(subnet, scene.Node, "")
			if last >= 0 {
				b.edge(scene.Flow, last, i)
			}
			last = i
		}
	}
	g := lay(t, layered.Engine{}, &b.Scene)
	if layout.Tall(&b.Scene, g) {
		w, h := layout.Page(&b.Scene, g)
		t.Errorf("the page is %.0f x %.0f", w, h)
	}
}
