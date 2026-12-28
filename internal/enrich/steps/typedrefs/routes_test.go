package typedrefs

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// routesOf returns the routes of subnets that [Routes] finds, one text each:
// "a: nat by route", "a: none", or no line for a subnet whose routes are not
// known. code has the blocks of the source by type and name; instances the nodes
// of those that have a count or for_each. What the code gives by an expression is
// not known in the plan, unless values has it, as "node attribute".
func routesOf(t *testing.T, code string, instances map[string][]string, values map[string]string) string {
	t.Helper()
	return lead(stateOf(t, code, instances, values), func(r enrich.SubnetRoutes) []enrich.NATRoute { return r.Gateways })
}

// stateOf is a state for that code after [Routes].
func stateOf(t *testing.T, code string, instances map[string][]string, values map[string]string) *enrich.State {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(code))
	if err != nil {
		t.Fatal(err)
	}
	blocks, _ := v.(*graph.Dict)
	st := &enrich.State{
		Graph: graph.NewGraph(), OriginalMeta: &graph.Dict{}, NodeList: graph.NewNames(), Resources: &graph.Dict{}, Extras: &graph.Dict{},
		CodePath: graph.Str("/code"),
	}
	file := graph.NewList()
	for address := range blocks.All() {
		typ, name, _ := strings.Cut(address, ".")
		named, item := &graph.Dict{}, &graph.Dict{}
		named.Set(name, blocks.Get(address))
		item.Set(typ, named)
		file.Append(item)
		nodes := instances[address]
		if nodes == nil {
			nodes = []string{address}
		}
		for _, node := range nodes {
			st.Graph.SetLinks(node)
			st.NodeList.Append(node)
			meta := &graph.Dict{}
			meta.Set("id", graph.Bool(true))
			for key, value := range blocks.GetDict(address).All() {
				meta.Set(key, inPlan(value))
			}
			for of, value := range values {
				if n, key, _ := strings.Cut(of, " "); n == node {
					meta.Set(key, graph.Str(value))
				}
			}
			st.OriginalMeta.Set(node, meta)
		}
	}
	st.Resources.Set("/code/main.tf", file)
	st.UseCorrections(enrich.DefaultCorrections())
	for _, step := range []enrich.Step{Collect, Routes} {
		if err := step(t.Context(), st, enrich.Env{}); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func lead(st *enrich.State, of func(enrich.SubnetRoutes) []enrich.NATRoute) string {
	var lines []string
	for subnet, r := range st.SubnetRoutes() {
		var to []string
		for _, g := range of(r) {
			_, gateway, _ := strings.Cut(g.Gateway, ".")
			to = append(to, strings.TrimSpace(gateway+" "+strings.TrimPrefix(g.Route, awsRoute+".")))
		}
		if to == nil {
			to = []string{"none"}
		}
		lines = append(lines, fmt.Sprintf("%s: %s", strings.TrimPrefix(subnet, awsSubnet+"."), strings.Join(to, ", ")))
	}
	slices.Sort(lines)
	return strings.Join(lines, "; ")
}

// inPlan is a value as the plan has it.
func inPlan(v graph.Value) graph.Value {
	switch v := v.(type) {
	case graph.Str:
		if strings.Contains(string(v), "${") {
			return graph.Bool(true)
		}
	case *graph.List:
		out := graph.NewList()
		for _, item := range v.Items {
			out.Append(inPlan(item))
		}
		return out
	case *graph.Dict:
		out := &graph.Dict{}
		for key, item := range v.All() {
			out.Set(key, inPlan(item))
		}
		return out
	}
	return v
}

// network is a VPC with a public and a private subnet and a NAT gateway.
const network = `"aws_vpc.v": {}, "aws_nat_gateway.n": {"subnet_id": "${aws_subnet.pub.id}"},
	"aws_subnet.pub": {"vpc_id": "${aws_vpc.v.id}"}, "aws_subnet.app": {"vpc_id": "${aws_vpc.v.id}"}, `

// tables gives both subnets a table with separate routes.
const tables = network + `
	"aws_route_table.pub": {"vpc_id": "${aws_vpc.v.id}"}, "aws_route_table.app": {"vpc_id": "${aws_vpc.v.id}"},
	"aws_route_table_association.pub": {"subnet_id": "${aws_subnet.pub.id}", "route_table_id": "${aws_route_table.pub.id}"},
	"aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${aws_route_table.app.id}"},
	"aws_route.pub": {"route_table_id": "${aws_route_table.pub.id}", "gateway_id": "${aws_internet_gateway.i.id}"}`

func TestRoutes(t *testing.T) {
	t.Parallel()
	const toNAT = `, "aws_route.app": {"route_table_id": "${aws_route_table.app.id}", "nat_gateway_id": "${aws_nat_gateway.n.id}"}`
	zones := map[string][]string{}
	for _, r := range []string{"aws_nat_gateway.n", "aws_subnet.app", "aws_route_table.app", "aws_route.app", "aws_route_table_association.app"} {
		zones[r] = []string{r + "[0]~1", r + "[1]~2"}
	}
	keys := map[string][]string{}
	for _, r := range []string{"aws_subnet.app", "aws_route_table_association.app"} {
		keys[r] = []string{r + `["a"]`, r + `["b"]`}
	}
	perZone := func(nat, table string) string {
		return `"aws_vpc.v": {}, "aws_nat_gateway.n": {}, "aws_subnet.app": {"vpc_id": "${aws_vpc.v.id}"}, "aws_route_table.app": {},
			"aws_route_table_association.app": {"subnet_id": "${aws_subnet.app[count.index].id}", "route_table_id": "` + table + `"},
			"aws_route.app": {"route_table_id": "${aws_route_table.app[count.index].id}", "nat_gateway_id": "` + nat + `"}`
	}
	for name, c := range map[string]struct {
		code      string
		instances map[string][]string
		values    map[string]string
		want      string
	}{
		"separate routes": {code: tables + toNAT, want: "app: n app; pub: none"},
		"route blocks": {
			code: network + `
			"aws_route_table.pub": {"route": [{"gateway_id": "${aws_internet_gateway.i.id}", "nat_gateway_id": ""}]},
			"aws_route_table.app": {"route": [{"nat_gateway_id": "${aws_nat_gateway.n.id}"}]},
			"aws_route_table_association.pub": {"subnet_id": "${aws_subnet.pub.id}", "route_table_id": "${aws_route_table.pub.id}"},
			"aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${aws_route_table.app.id}"}`,
			want: "app: n; pub: none",
		},
		"known by id alone": {
			code: network + `
			"aws_route_table.app": {"route": [{"nat_gateway_id": "nat-1"}]},
			"aws_route_table_association.app": {"subnet_id": "subnet-1", "route_table_id": "rtb-1"}`,
			values: map[string]string{"aws_nat_gateway.n id": "nat-1", "aws_subnet.app id": "subnet-1", "aws_route_table.app id": "rtb-1", "aws_subnet.pub id": "subnet-2"},
			want:   "app: n; pub: none",
		},
		"a gateway outside of the plan": {
			code: network + `
			"aws_route_table.app": {"route": [{"nat_gateway_id": "nat-9"}]},
			"aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${aws_route_table.app.id}"}`,
			values: map[string]string{"aws_nat_gateway.n id": "nat-1"}, want: "app: none; pub: none",
		},
		"one for each zone": {
			code: perZone("${element(aws_nat_gateway.n[*].id, count.index)}", "${aws_route_table.app[count.index].id}"), instances: zones,
			want: "app[0]: n[0]~1 app[0]~1; app[1]: n[1]~2 app[1]~2",
		},
		"one of several gateways": {
			code: perZone("${aws_nat_gateway.n[var.i].id}", "${aws_route_table.app[count.index].id}"), instances: zones,
			want: "app[0]: n[0]~1 app[0]~1, n[1]~2 app[0]~1; app[1]: n[0]~1 app[1]~2, n[1]~2 app[1]~2",
		},
		"one of several tables": {code: perZone("${aws_nat_gateway.n[count.index].id}", "${aws_route_table.app[var.i].id}"), instances: zones, want: ""},
		"for_each over the subnets": {
			code: `"aws_vpc.v": {}, "aws_nat_gateway.n": {}, "aws_subnet.app": {}, "aws_route_table.app": {"route": [{"nat_gateway_id": "${aws_nat_gateway.n.id}"}]},
			"aws_route_table_association.app": {"for_each": "${aws_subnet.app}", "subnet_id": "${each.value.id}", "route_table_id": "${aws_route_table.app.id}"}`,
			instances: keys, want: `app["a"]: n; app["b"]: n`,
		},
		"for_each over a map": {
			code: network + `"aws_route_table.app": {"route": [{"nat_gateway_id": "${aws_nat_gateway.n.id}"}]},
			"aws_route_table_association.app": {"for_each": {"a": "${aws_subnet.app.id}", "b": "${aws_subnet.pub.id}"}, "subnet_id": "${each.value}", "route_table_id": "${aws_route_table.app.id}"}`,
			instances: map[string][]string{"aws_route_table_association.app": keys["aws_route_table_association.app"]}, want: "app: n; pub: n",
		},

		// Without an association a subnet has the main table.
		"the main table without a resource": {code: network + `"aws_route_table.other": {}`, want: "app: none; pub: none"},
		"a route in it": {
			code: network + `"aws_route.r": {"route_table_id": "${aws_vpc.v.main_route_table_id}", "nat_gateway_id": "${aws_nat_gateway.n.id}"}`,
			want: "app: n r; pub: n r",
		},
		"the default table": {
			code: network + `"aws_default_route_table.d": {"default_route_table_id": "${aws_vpc.v.default_route_table_id}", "route": [{"nat_gateway_id": "${aws_nat_gateway.n.id}"}]}`,
			want: "app: n; pub: n",
		},
		"a table that is made the main one": {
			code: network + `"aws_route_table.t": {"route": [{"nat_gateway_id": "${aws_nat_gateway.n.id}"}]},
			"aws_default_route_table.d": {"default_route_table_id": "${aws_vpc.v.default_route_table_id}", "route": []},
			"aws_main_route_table_association.m": {"vpc_id": "${aws_vpc.v.id}", "route_table_id": "${aws_route_table.t.id}"}`,
			want: "app: n; pub: n",
		},
		"a main table that was changed elsewhere": {
			code:   network + `"aws_route_table.t": {}`,
			values: map[string]string{"aws_vpc.v main_route_table_id": "rtb-9", "aws_vpc.v default_route_table_id": "rtb-1"}, want: "",
		},

		// What cannot be told is left out.
		"no route tables":         {code: strings.TrimSuffix(network, ", "), want: ""},
		"a route to who knows":    {code: tables + `, "aws_route.app": {"route_table_id": "${aws_route_table.app.id}", "nat_gateway_id": "${var.nat}"}`, want: "pub: none"},
		"a route in who knows":    {code: tables + `, "aws_route.app": {"route_table_id": "${var.table}", "nat_gateway_id": "${aws_nat_gateway.n.id}"}`, want: ""},
		"a table of who knows":    {code: tables + `, "aws_route_table_association.x": {"subnet_id": "${var.subnet}", "route_table_id": "${aws_route_table.app.id}"}, "aws_subnet.more": {"vpc_id": "${aws_vpc.v.id}"}`, want: "app: none; pub: none"},
		"a block to who knows":    {code: network + `"aws_route_table.app": {"route": [{"nat_gateway_id": "${var.nat}"}]}, "aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${aws_route_table.app.id}"}`, want: "pub: none"},
		"blocks nobody knows yet": {code: network + `"aws_route_table.app": {"route": "${var.routes}"}, "aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${aws_route_table.app.id}"}`, want: "pub: none"},
		"an unknown table":        {code: network + `"aws_route_table.t": {}, "aws_route_table_association.app": {"subnet_id": "${aws_subnet.app.id}", "route_table_id": "${var.table}"}`, want: "pub: none"},
		"a network from elsewhere": {
			code: `"aws_nat_gateway.n": {}, "aws_route_table.t": {}, "aws_subnet.app": {"vpc_id": "vpc-1"}`,
			want: "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := routesOf(t, "{"+c.code+"}", c.instances, c.values); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// Internet gateways are only told if they are certain (KW-215).
func TestInternetRoutes(t *testing.T) {
	t.Parallel()
	const public = network + `"aws_internet_gateway.i": {}, "aws_internet_gateway.j": {}, "aws_vpn_gateway.vpn": {},
		"aws_route_table_association.pub": {"subnet_id": "${aws_subnet.pub.id}", "route_table_id": "${aws_route_table.pub.id}"}, `
	block := func(gateway string) string {
		return public + `"aws_route_table.pub": {"route": [{"gateway_id": "` + gateway + `", "nat_gateway_id": ""}]}`
	}
	for name, c := range map[string]struct {
		code   string
		values map[string]string
		want   string
	}{
		"a route":               {`"aws_internet_gateway.i": {}, ` + tables, nil, "app: none; pub: i pub"},
		"a block":               {block("${aws_internet_gateway.i.id}"), nil, "app: none; pub: i"},
		"a block, by id":        {block("igw-1"), map[string]string{"aws_internet_gateway.i id": "igw-1", "aws_internet_gateway.j id": "igw-2"}, "app: none; pub: i"},
		"one of two":            {block("${var.x ? aws_internet_gateway.i.id : aws_internet_gateway.j.id}"), nil, "app: none; pub: none"},
		"somewhere else":        {block("${aws_vpn_gateway.vpn.id}"), nil, "app: none; pub: none"},
		"who knows":             {block("${var.gateway}"), nil, "app: none; pub: none"},
		"in the main table":     {network + `"aws_internet_gateway.i": {}, "aws_route.r": {"route_table_id": "${aws_vpc.v.main_route_table_id}", "gateway_id": "${aws_internet_gateway.i.id}"}`, nil, "app: i r; pub: i r"},
		"a table of who knows":  {`"aws_internet_gateway.i": {}, ` + tables + `, "aws_route.x": {"route_table_id": "${var.table}", "gateway_id": "${aws_internet_gateway.i.id}"}`, nil, "app: none; pub: i pub"},
		"besides a NAT gateway": {public + `"aws_route_table.pub": {"route": [{"gateway_id": "${aws_internet_gateway.i.id}", "nat_gateway_id": ""}, {"nat_gateway_id": "${aws_nat_gateway.n.id}"}]}`, nil, "app: none; pub: i"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := stateOf(t, "{"+c.code+"}", nil, c.values)
			if got := lead(st, func(r enrich.SubnetRoutes) []enrich.NATRoute { return r.Internet }); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// The plan marks the target of a route that it does not know yet, and leaves the
// attribute out. A table that others may add routes to is unknown as a whole.
func TestRouteBlocksOfThePlan(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change string
		block  bool
		hidden int
		whole  bool
	}{
		"to a NAT gateway":     {`{"after": {"route": [{}]}, "after_unknown": {"route": [{"nat_gateway_id": true}]}}`, true, 1, false},
		"to another gateway":   {`{"after": {"route": [{}]}, "after_unknown": {"route": [{"gateway_id": true}]}}`, true, 0, false},
		"computed, no block":   {`{"after": {"route": []}, "after_unknown": {"route": true}}`, false, 0, false},
		"unknown, with blocks": {`{"after": {"route": []}, "after_unknown": {"route": true}}`, true, 0, true},
		"none":                 {`{"after": {"route": []}, "after_unknown": {}}`, false, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v, err := graph.DecodeJSON([]byte(c.change))
			if err != nil {
				t.Fatal(err)
			}
			block := &graph.Dict{}
			if c.block {
				block.Set("dynamic", graph.NewList(dictOf("route", &graph.Dict{})))
			}
			a, err := graph.ParseAddress("aws_route_table.t")
			if err != nil {
				t.Fatal(err)
			}
			w := &wiring{
				st:      &enrich.State{},
				root:    &module{source: &folder{resources: map[string]*graph.Dict{"aws_route_table.t": block}}},
				changes: map[string]*graph.Dict{"aws_route_table.t": v.(*graph.Dict)},
			}
			if _, hidden, whole := w.blocks(resource{"aws_route_table.t", a, &graph.Dict{}}, "nat_gateway_id"); hidden != c.hidden || whole != c.whole {
				t.Errorf("%d hidden, whole %t", hidden, whole)
			}
		})
	}
}

func dictOf(key string, v graph.Value) *graph.Dict {
	d := &graph.Dict{}
	d.Set(key, v)
	return d
}
