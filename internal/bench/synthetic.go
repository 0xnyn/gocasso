package bench

import (
	"fmt"
	"strings"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// block is a resource block of the made-up module. In its attributes, a value
// ${x.y.z} is a reference.
type block struct {
	typ, name string
	count     int // 0 without count
	attrs     [][2]string
}

// web is the module: a network in two zones with a load balancer, servers and a
// database, and some services around it. %d is the number of the module call.
func web() []block {
	const vpc, sg = "${aws_vpc.main.id}", "${aws_security_group.web.id}"
	blocks := []block{
		{"aws_vpc", "main", 0, [][2]string{{"cidr_block", "10.%d.0.0/16"}}},
		{"aws_internet_gateway", "main", 0, [][2]string{{"vpc_id", vpc}}},
		{"aws_eip", "nat", 0, [][2]string{{"domain", "vpc"}}},
		{"aws_nat_gateway", "main", 0, [][2]string{{"allocation_id", "${aws_eip.nat.id}"}, {"subnet_id", "${aws_subnet.public_a.id}"}}},
		{"aws_security_group", "web", 0, [][2]string{{"name", "web-%d"}, {"vpc_id", vpc}}},
		{"aws_security_group", "data", 0, [][2]string{{"name", "data-%d"}, {"vpc_id", vpc}, {"ingress_group", sg}}},
		{"aws_lb", "main", 0, [][2]string{
			{"name", "lb-%d"},
			{"load_balancer_type", "application"},
			{"security_groups", sg},
			{"subnets", "${aws_subnet.public_a.id} ${aws_subnet.public_b.id}"},
		}},
		{"aws_lb_target_group", "main", 0, [][2]string{{"name", "tg-%d"}, {"vpc_id", vpc}}},
		{"aws_lb_listener", "main", 0, [][2]string{
			{"load_balancer_arn", "${aws_lb.main.arn}"}, {"target_group_arn", "${aws_lb_target_group.main.arn}"},
		}},
		{"aws_iam_role", "web", 0, [][2]string{{"name", "web-%d"}}},
		{"aws_iam_instance_profile", "web", 0, [][2]string{{"role", "${aws_iam_role.web.name}"}}},
		{"aws_s3_bucket", "assets", 0, [][2]string{{"bucket", "assets-%d"}}},
		{"aws_sqs_queue", "jobs", 0, [][2]string{{"name", "jobs-%d"}}},
		{"aws_lambda_function", "worker", 0, [][2]string{
			{"function_name", "worker-%d"},
			{"role", "${aws_iam_role.web.arn}"},
			{"environment", "BUCKET=${aws_s3_bucket.assets.id} QUEUE=${aws_sqs_queue.jobs.url}"},
		}},
		{"aws_db_subnet_group", "main", 0, [][2]string{{"subnet_ids", "${aws_subnet.private_a.id} ${aws_subnet.private_b.id}"}}},
		{"aws_db_instance", "main", 0, [][2]string{
			{"engine", "postgres"},
			{"db_subnet_group_name", "${aws_db_subnet_group.main.name}"},
			{"vpc_security_group_ids", "${aws_security_group.data.id}"},
		}},
	}
	for i, zone := range []string{"a", "b"} {
		for j, side := range []string{"public", "private"} {
			subnet := side + "_" + zone
			blocks = append(blocks,
				block{"aws_subnet", subnet, 0, [][2]string{
					{"vpc_id", vpc}, {"cidr_block", fmt.Sprintf("10.%%d.%d.0/24", 10*i+j)}, {"availability_zone", "us-east-1" + zone},
				}},
				block{"aws_route_table_association", subnet, 0, [][2]string{
					{"subnet_id", "${aws_subnet." + subnet + ".id}"}, {"route_table_id", "${aws_route_table." + side + ".id}"},
				}})
		}
		blocks = append(blocks, block{"aws_instance", "web_" + zone, 2, [][2]string{
			{"instance_type", "t3.medium"},
			{"subnet_id", "${aws_subnet.private_" + zone + ".id}"},
			{"vpc_security_group_ids", sg},
			{"iam_instance_profile", "${aws_iam_instance_profile.web.name}"},
		}})
	}
	return append(blocks,
		block{"aws_route_table", "public", 0, [][2]string{{"vpc_id", vpc}, {"gateway_id", "${aws_internet_gateway.main.id}"}}},
		block{"aws_route_table", "private", 0, [][2]string{{"vpc_id", vpc}, {"nat_gateway_id", "${aws_nat_gateway.main.id}"}}})
}

func dict(pairs ...any) *graph.Dict {
	d := &graph.Dict{}
	for i := 0; i+1 < len(pairs); i += 2 {
		v, _ := pairs[i+1].(graph.Value) // nil is None
		d.Set(pairs[i].(string), v)
	}
	return d
}

// Synthetic makes the state before enrichment of a made-up project with at least
// n resource instances: calls of one module, each of which has 30 of them in a
// VPC with two zones. It is built from a plan like a real one.
func Synthetic(n int) (*enrich.State, error) {
	blocks := web()
	changes, objects, edges := graph.NewList(), graph.NewList(), graph.NewList()
	calls, sources := graph.NewList(), &graph.Dict{}
	for call := 0; len(changes.Items) < n; call++ {
		module := fmt.Sprintf("app%d", call)
		sources.Set(module, graph.Str("./modules/web"))
		calls.Append(dict(module, dict("source", graph.Str("./modules/web"), "number", graph.Str(fmt.Sprint(call)))))
		first := len(objects.Items)
		number := map[string]int{}
		for i, b := range blocks {
			name := "module." + module + "." + b.typ + "." + b.name
			number[b.typ+"."+b.name] = first + i
			objects.Append(dict("_gvid", graph.Int(first+i), "name", graph.Str(name), "label", graph.Str(b.typ+"."+b.name)))
		}
		for i, b := range blocks {
			after, unknown := &graph.Dict{}, dict("id", graph.Bool(true), "arn", graph.Bool(true))
			for _, a := range b.attrs {
				refs := graph.ExtractTerraformResource(a[1])
				if len(refs) == 0 {
					after.Set(a[0], graph.Str(numbered(a[1], call)))
					continue
				}
				unknown.Set(a[0], graph.Bool(true))
				for _, ref := range refs {
					parts := strings.SplitN(ref, ".", 3)
					if head, ok := number[parts[0]+"."+parts[1]]; ok {
						edges.Append(dict("_gvid", graph.Int(len(edges.Items)), "tail", graph.Int(first+i), "head", graph.Int(head)))
					}
				}
			}
			for k := range max(b.count, 1) {
				address := "module." + module + "." + b.typ + "." + b.name
				rc := dict("address", graph.Str(address), "module_address", graph.Str("module."+module), "mode", graph.Str("managed"),
					"type", graph.Str(b.typ), "name", graph.Str(b.name))
				if b.count > 0 {
					rc.Set("address", graph.Str(fmt.Sprintf("%s[%d]", address, k)))
					rc.Set("index", graph.Int(k))
				}
				rc.Set("change", dict("actions", graph.NewStrList("create"), "before", nil, "after", after.DeepCopy(), "after_unknown", unknown))
				changes.Append(rc)
			}
		}
	}
	resources := graph.NewList()
	for _, b := range blocks {
		attrs := &graph.Dict{}
		if b.count > 0 {
			attrs.Set("count", graph.Int(b.count))
		}
		for _, a := range b.attrs {
			attrs.Set(a[0], graph.Str(strings.ReplaceAll(a[1], "%d", "${var.number}")))
		}
		resources.Append(dict(b.typ, dict(b.name, attrs)))
	}

	st, err := build.New(build.Input{
		Plan: dict("resource_changes", changes), Graph: dict("objects", objects, "edges", edges), CodePath: graph.Str("."),
	})
	if err != nil {
		return nil, err
	}
	if err := build.MakeGraph(st); err != nil {
		return nil, err
	}
	if err := build.AddSource(st, dict(
		"module_source_dict", sources,
		"all_module", dict("./main.tf", calls),
		"all_resource", dict("./modules/web/main.tf", resources),
		"all_variable", dict("./modules/web/variables.tf", graph.NewList(dict("number", dict("type", graph.Str("${string}"))))),
		"varfile_list", graph.NewList(), "varfile_values", &graph.Dict{},
	)); err != nil {
		return nil, err
	}
	return st, st.DetectProvider()
}

func numbered(text string, n int) string { return strings.ReplaceAll(text, "%d", fmt.Sprint(n%256)) }

// Dense makes a finished graph of n servers and n queues in which every server
// uses every queue: n*n lines between 2n boxes, the hardest there is to draw for
// its size.
func Dense(n int) *enrich.State {
	g := graph.NewGraph()
	for i := range n {
		queues := make([]string, n)
		for k := range queues {
			queues[k] = fmt.Sprintf("aws_sqs_queue.q%d", k)
		}
		g.SetLinks(fmt.Sprintf("aws_instance.s%d", i), queues...)
	}
	for k := range n {
		g.SetLinks(fmt.Sprintf("aws_sqs_queue.q%d", k))
	}
	return &enrich.State{Graph: g, Meta: &graph.Dict{}, Annotations: &graph.Dict{}, Extras: &graph.Dict{}}
}
