package build_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/build"
)

// Boxes that list each other are all drawn, the outer kind around the inner,
// whatever the order in the file.
func TestMutualContainment(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		graph string
		want  map[string]string // node to the boxes around it
	}{
		"network and subnet": {
			"aws_vpc.a: aws_subnet.b\naws_subnet.b: aws_vpc.a",
			map[string]string{"aws_subnet.b": "AWS Cloud > VPC A > Subnet B"},
		},
		"the inner one first": {
			"aws_subnet.b: aws_vpc.a\naws_vpc.a: aws_subnet.b",
			map[string]string{"aws_subnet.b": "AWS Cloud > VPC A > Subnet B"},
		},
		"in a box that lists both": {
			"tv_aws_region.r: aws_subnet.b aws_vpc.a\naws_subnet.b: aws_vpc.a aws_instance.i\naws_vpc.a: aws_subnet.b tv_aws_region.r",
			map[string]string{"aws_instance.i": "AWS Cloud > R > VPC A > Subnet B > EC2 I"},
		},
		"cluster and node pools": {
			`
			google_container_cluster.c: google_container_node_pool.p google_container_node_pool.q
			google_container_node_pool.p: google_container_cluster.c
			google_container_node_pool.q: google_container_cluster.c google_compute_instance.vm`,
			map[string]string{
				"google_container_node_pool.p": "Google Cloud > GKE Cluster C > Container Node Pool P",
				"google_compute_instance.vm":   "Google Cloud > GKE Cluster C > Container Node Pool Q > VM Instance",
			},
		},
		"a circle of three": {
			"aws_vpc.a: aws_subnet.b\naws_subnet.b: aws_security_group.c\naws_security_group.c: aws_vpc.a aws_instance.i",
			map[string]string{"aws_instance.i": "AWS Cloud > VPC A > Subnet B > Security Group C > EC2 I"},
		},
		"the same type": {
			"aws_subnet.b: aws_subnet.a\naws_subnet.a: aws_subnet.b aws_instance.i",
			map[string]string{"aws_instance.i": "AWS Cloud > Subnet B > Subnet A > EC2 I"},
		},
		"a box that lists itself": {
			"aws_vpc.a: aws_vpc.a aws_instance.i",
			map[string]string{"aws_instance.i": "AWS Cloud > VPC A > EC2 I"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := state(t, tt.graph, "")
			s, warnings := scenes(t, st, build.Options{})
			if len(warnings) > 0 {
				t.Errorf("warnings %q", warnings)
			}
			for node, want := range tt.want {
				if got := around(t, s, node); got != want {
					t.Errorf("got  %s\nwant %s", got, want)
				}
			}
			if lost := missing(st, s, warnings); len(lost) > 0 {
				t.Errorf("neither drawn nor mentioned: %q", lost)
			}
		})
	}
}

// A box with nothing in it keeps its frame, as do the boxes around it. Only a
// drawing like the reference's leaves them out, and says so.
func TestEmptyBoxesKeepTheirFrames(t *testing.T) {
	t.Parallel()
	st := state(t, "aws_vpc.a: aws_instance.i\naws_vpc.b:\ntv_aws_az.z: aws_subnet.c\naws_subnet.c:", "")
	s, warnings := scenes(t, st, build.Options{})
	if len(warnings) > 0 {
		t.Errorf("warnings %q", warnings)
	}
	for node, want := range map[string]string{"aws_vpc.b": "AWS Cloud > VPC B", "aws_subnet.c": "AWS Cloud > Availability Zone Z > Subnet C"} {
		if got := around(t, s, node); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	_, warnings = scenes(t, st, build.Options{Reference: true})
	want := "not drawn, because nothing is drawn in them: aws_vpc.b, tv_aws_az.z, aws_subnet.c"
	if !slices.Equal(warnings, []string{want}) {
		t.Errorf("warnings %q", warnings)
	}
}

// A peering between two networks with nothing in them is a line between their
// frames.
func TestPeeringOfEmptyNetworks(t *testing.T) {
	t.Parallel()
	st := state(t, "aws_vpc.a: aws_vpc_peering_connection.p\naws_vpc_peering_connection.p: aws_vpc.b\naws_vpc.b:", "")
	var omitted []string
	s, warnings := scenes(t, st, build.Options{Omitted: func(nodes []string) { omitted = nodes }})
	if len(warnings) > 0 || len(omitted) > 0 || !slices.ContainsFunc(s.Edges, func(e scene.Edge) bool { return e.Name == "aws_vpc_peering_connection.p" }) {
		t.Errorf("warnings %q, omitted %q", warnings, omitted)
	}
}

// missing lists the nodes of a graph that are neither in the scene nor named in
// a warning, except for those of types that are hidden.
func missing(st *enrich.State, s *scene.Scene, warnings []string) []string {
	provider, err := rules.Lookup(s.Provider)
	if err != nil {
		return []string{err.Error()}
	}
	there := map[string]bool{}
	for _, typ := range append(slices.Clone(st.HiddenTypes()), provider.Tables.HideNodes...) {
		there[typ] = true
	}
	var peerings, badges []string
	for _, l := range provider.Tables.GroupLinks {
		peerings = append(peerings, l.ResourceType)
	}
	for _, x := range s.Boxes {
		there[x.Name] = true
	}
	for _, e := range s.Edges {
		there[e.Name] = true
	}
	for node, badge := range st.Badges.All() {
		if name, ok := badge.(graph.Str); ok && slices.ContainsFunc(s.Boxes, func(x scene.Box) bool {
			return strings.Split(x.Name, "~")[0] == strings.Split(node, "~")[0]
		}) {
			badges = append(badges, strings.Split(string(name), "~")[0])
		}
	}
	said := strings.Join(warnings, "\n") + "\n"
	var lost []string
	for node := range st.Graph.All() {
		typ := graph.TypeOf(node)
		switch name := graph.PublicName(node); {
		case there[typ], there[node], slices.Contains(badges, strings.Split(node, "~")[0]):
		case strings.Contains(said, name+",") || strings.Contains(said, name+"\n") || strings.Contains(said, name+" "):
		case slices.Contains(peerings, typ) && slices.ContainsFunc(s.Edges, func(e scene.Edge) bool { return e.Kind == scene.GroupLink }):
			// Two peerings that join the same networks are one line.
		default:
			lost = append(lost, node)
		}
	}
	return lost
}

// Nothing vanishes without a word, in any diagram we have.
func TestNothingIsLost(t *testing.T) {
	t.Parallel()
	for kind, list := range map[string]func(bool) ([]enginetest.Case, error){
		"corrected": enginetest.Cases, "recorded": enginetest.RecordedCases,
	} {
		cases, err := list(true)
		if err != nil {
			t.Fatal(err)
		}
		if len(cases) < 252 {
			t.Fatalf("%d cases", len(cases))
		}
		drawn, warned := 0, 0
		for _, c := range cases {
			st, err := c.State()
			if err != nil {
				t.Fatal(err)
			}
			s, warnings := scenes(t, st, build.Options{})
			if lost := missing(st, s, warnings); len(lost) > 0 {
				t.Errorf("%s, %s: neither drawn nor mentioned: %q", kind, c.Name, lost)
			}
			drawn += len(s.Boxes)
			for _, w := range warnings {
				if strings.HasPrefix(w, "not drawn") {
					warned++
					t.Logf("%s, %s: %s", kind, c.Name, w)
				}
			}
		}
		t.Logf("%s: %d diagrams, %d boxes and nodes, %d diagrams with something left out", kind, len(cases), drawn, warned)
	}
}
