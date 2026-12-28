"""Hand-written cases: the reference's own tests, and single branches."""
import json, copy, random
AWS = {"provider_detection": {"primary_provider": "aws", "providers": ["aws"]}}
def out(kind, name, title, **kw): print(json.dumps({"kind": kind, "name": name, "title": title, **kw}, ensure_ascii=False, separators=(",", ":")))
def T(graph, meta=None, plan=None, **kw):
    d = {**AWS, "graphdict": graph, "meta_data": {} if meta is None else meta, "node_list": list(graph), "hidden": [], **kw}
    if plan is not None: d["original_metadata"] = plan
    return d
step = lambda n, title, d: out("step", n, title, input=d)
tr = lambda n, title, d, **p: out("transform", n, title, input=d, params=p)
val = lambda n, title, *a: out("value", n, title, args=list(a))

# ---- test_eks_patterns.py
def cluster(c): return {"plan": {"name": "c", "compute_config": c}}
for title, c in [("unknown", True), ("empty", []), ("enabled", [{"enabled": True, "node_pools": ["general-purpose", "system"]}])]: val("check_variant", "test_eks_patterns: compute_config " + title, "aws_eks_cluster.main", cluster(c))
val("check_variant", "test_eks_patterns: load balancer", "aws_lb.web", {"plan": {"load_balancer_type": "application", "internal": True}})
for title, n, m in [("quoted HCL", "aws_lb.a", {"plan": None, "hcl": {"load_balancer_type": '"Network" '}}), ("plan wins", "module.m.aws_lb.a", {"plan": {"load_balancer_type": "gateway"}, "hcl": {"load_balancer_type": "network"}}),
    ("expression means default", "aws_lb.a", {"hcl": {"load_balancer_type": "${var.t}"}}), ("unknown value", "aws_lb.a", {"load_balancer_type": "classic"}), ("only the exact type", "aws_lb_listener.a", {"load_balancer_type": "network"}),
    ("tag decides", "aws_db_instance.a", {"engine": "sqlserver", "tags": {"x": "mysql-migration"}}), ("in a module", "module.m.aws_db_instance.a", {"engine": "mysql"}), ("nested empties dropped", "aws_eks_cluster.a", {"x": [{"compute_config": []}, {"compute_config": True}], "n": {"compute_config": {}}}),
    ("zero is kept", "aws_eks_cluster.a", {"compute_config": 0}), ("a one is kept", "aws_eks_cluster.a", {"compute_config": 1}), ("no choice", "aws_ecs_service.a", {}), ("no variant type", "aws_s3_bucket.a", {"FARGATE": 1})]: val("check_variant", title, n, m)
def karp():
    c, q = "aws_eks_cluster.main", "aws_sqs_queue.karpenter_interruption"
    g = {c: [], "aws_subnet.private_1": [c], "aws_subnet.private_2": [c], "aws_iam_role.karpenter_node": ["aws_iam_instance_profile.karpenter_node"], "aws_iam_instance_profile.karpenter_node": [], q: []}
    return T(g, {k: {} for k in g}, original_graphdict={**copy.deepcopy(g), "aws_cloudwatch_event_target.spot_interruption": [q]})
step("handle_eks_cluster_grouping", "test_eks_patterns: Karpenter", karp())
d = karp(); d["graphdict"].pop("aws_sqs_queue.karpenter_interruption"); d["graphdict"].pop("aws_iam_role.karpenter_node"); d["meta_data"]["aws_subnet.private_2"]["tags"] = {"karpenter.sh/discovery": "main"}
step("handle_eks_cluster_grouping", "Karpenter by tag only", d)
d = copy.deepcopy(d); d["meta_data"]["aws_subnet.private_2"] = {}; step("handle_eks_cluster_grouping", "several subnets without any hint of Karpenter", d)
d = karp(); del d["original_graphdict"]; step("handle_eks_cluster_grouping", "no base graph", d)
d = karp(); d["original_graphdict"] = {"aws_sqs_queue.karpenter_interruption": ["aws_cloudwatch_event_target.x"]}; step("handle_eks_cluster_grouping", "queue points at event target", d)
d = karp(); d["meta_data"].pop("aws_eks_cluster.main"); step("handle_eks_cluster_grouping", "cluster without metadata", d)
d = karp(); d["graphdict"]["aws_eks_cluster.two"] = []; d["meta_data"]["aws_eks_cluster.two"] = {}; [d["graphdict"][s].append("aws_eks_cluster.two") for s in ("aws_subnet.private_1", "aws_subnet.private_2")]; step("handle_eks_cluster_grouping", "two clusters share Karpenter nodes", d)
def ng(): 
    n = "aws_eks_node_group.main"
    g = {"aws_subnet.a": [n], "aws_subnet.b": [n], "aws_eks_cluster.main": [n], "aws_iam_role.node": [n], n: ["aws_eks_cluster.main"]}
    m = {k: {} for k in g}; m["aws_subnet.a"]["id"] = "subnet-a"; m["aws_subnet.b"]["id"] = "subnet-b"; m[n]["subnet_ids"] = ["subnet-a", "subnet-b"]
    return T(g, m)
tr("expand_to_numbered_instances", "test_eks_patterns: node group", ng(), resource_pattern="aws_eks_node_group")
tr("expand_to_numbered_instances", "test_eks_patterns: visual only", ng(), resource_pattern="aws_eks_node_group", inherit_connections=False)
d = ng(); d["graphdict"]["aws_subnet.c"] = []; d["meta_data"]["aws_subnet.c"] = {"id": "subnet-c"}; d["meta_data"]["aws_eks_node_group.main"]["subnet_ids"] = ["subnet-b", "subnet-c"]
tr("expand_to_numbered_instances", "a subset of the subnets ends up misplaced (KW-23)", d, resource_pattern="aws_eks_node_group")
d = ng(); d["meta_data"]["aws_eks_node_group.main"]["subnet_ids"] = "${var.subnets}"; d["meta_data"]["aws_subnet.a"]["id"] = True; d["meta_data"]["aws_subnet.b"] = {}
tr("expand_to_numbered_instances", "unknown ids match anything (KW-24)", d, resource_pattern="aws_eks_node_group")
d = ng(); d["meta_data"]["aws_eks_node_group.main"]["subnet_ids"] = True; tr("expand_to_numbered_instances", "references known after apply", d, resource_pattern="aws_eks_node_group")
d = ng(); d["graphdict"]["aws_subnet.a"] = []; d["meta_data"]["aws_eks_node_group.main"]["subnet_ids"] = ["subnet-a"]; tr("expand_to_numbered_instances", "one subnet", d, resource_pattern="aws_eks_node_group")
def selfm(tag):
    c = "aws_eks_cluster.main"
    g = {c: [] if tag else ["aws_launch_template.node~1"], "aws_subnet.private_1": [c, "aws_autoscaling_group.node~1"], "aws_subnet.private_2": [c, "aws_autoscaling_group.node~2"], "aws_autoscaling_group.node~1": [], "aws_autoscaling_group.node~2": [], "aws_launch_template.node~1": ["aws_autoscaling_group.node~1"]}
    m = {k: {} for k in g}; m[c]["name"] = "prod"
    if tag:
        for a in ("aws_autoscaling_group.node~1", "aws_autoscaling_group.node~2"): m[a]["tag"] = [{"key": "kubernetes.io/cluster/prod"}]
    return T(g, m, original_graphdict={c: [] if tag else ["aws_launch_template.node"], "aws_launch_template.node": ["aws_autoscaling_group.node"]})
for t in (False, True): step("handle_eks_cluster_grouping", f"test_eks_patterns: self-managed, by tag {t}", selfm(t)); step("aws_handle_eks", f"self-managed, whole handler, by tag {t}", selfm(t))
for cfg in ([{"enabled": True}], [{"enabled": True, "node_pools": ["system"]}], "[{'enabled': True}]", [{"enabled": False, "node_pools": ["system"]}]):
    d = karp(); d["meta_data"]["aws_eks_cluster.main"]["compute_config"] = cfg; d["graphdict"]["aws_iam_role.c"] = ["x", "aws_eks_cluster.main", "y"]; step("aws_handle_eks", "auto mode " + str(cfg), d)
for cfg in [None, True, [], {}, "[]", "{}", "", "[{'enabled': True}]", "[{'enabled': 1}]", "{'enabled': 1.0}", "({'enabled': True},)", "[({'enabled': True},)]", "[{'node_pools': ('system', 'x')}]", "[{'node_pools': {'system'}}]", "[{'node_pools': {'system': 1}}]", "[{'node_pools': 'my-system'}]", "[{'node_pools': 5}]", "[{'node_pools': ['general']}]", "[{'enabled': 'true'}]", "${var.x}", "[{enabled = true}]", "{1: 2, 'enabled': True}", {"enabled": True}, [{"node_pools": True}], [{"node_pools": {"system": 0}}], ["x"], 3]: val("is_eks_auto_mode", repr(cfg), {} if cfg is None else {"compute_config": cfg})

# ---- worker nodes, node groups, Fargate
def workers():
    g = {"aws_eks_cluster.a": [], "aws_eks_node_group.ng[0]~1": [], "aws_eks_node_group.other": [], "aws_autoscaling_group.x_ng01": [], "aws_autoscaling_group.t": [], "aws_instance.i": [], "aws_instance.j": []}
    m = {k: {} for k in g}; m["aws_eks_node_group.other"]["desired_size"] = 3; m["aws_instance.i"]["tags"] = {"eks:nodegroup-name": "other-1"}; m["aws_instance.j"]["tags"] = {"x": "eks:nodegroup-name"}
    return T(g, m)
step("link_node_groups_to_worker_nodes", "names and instance tags", workers())
d = workers(); d["meta_data"]["aws_autoscaling_group.t"]["tags"] = {"eks:nodegroup-name": "nothing"}; step("link_node_groups_to_worker_nodes", "any node group tag links to all", d)
d = workers(); d["meta_data"]["aws_instance.j"]["tags"] = "eks:nodegroup-name"; step("link_node_groups_to_worker_nodes", "tags as text", d)
d = workers(); d["meta_data"]["aws_eks_node_group.other"]["cluster_name"] = "${aws_eks_cluster.b.name}"; d["meta_data"]["aws_eks_node_group.ng[0]~1"]["cluster_name"] = True; step("link_eks_control_plane_to_nodes", "cluster names", d)
g = {"aws_subnet.private_a": ["aws_eks_node_group.n"], "aws_subnet.private_b": [], "aws_subnet.public": ["aws_eks_node_group.n"], "aws_eks_node_group.n": [], "aws_eks_cluster.c": ["aws_eks_node_group.n"]}
step("match_node_groups_to_subnets", "private subnets by name", T(g, {k: {} for k in g}))
g = {"aws_subnet.a": [], "aws_subnet.b": ["aws_eks_fargate_profile.f"], "aws_eks_fargate_profile.f": ["x.y"], "aws_eks_cluster.c": ["aws_eks_fargate_profile.f"], "aws_iam_role.r": ["aws_eks_fargate_profile.f", "aws_eks_fargate_profile.f"]}
step("match_fargate_profiles_to_subnets", "by subnet name", T(g, {**{k: {} for k in g}, "aws_subnet.a": {"id": "subnet-1"}, "aws_subnet.b": {"id": "subnet-2"}, "aws_eks_fargate_profile.f": {"subnet_ids": ["${aws_subnet.a.id}", "subnet-2"]}}))

# ---- Helm
def helm(chart):
    g = {"helm_release.k": [], "aws_eks_cluster.c": ["aws_eks_node_group.n", "aws_eks_node_group.o"], "aws_eks_node_group.n": [], "aws_eks_node_group.o": [], "aws_subnet.Private_a": [], "aws_subnet.private_b": [], "aws_subnet.public": [], "aws_launch_template.l": [], "aws_launch_template.m": []}
    return T(g, {**{k: {} for k in g}, "helm_release.k": {} if chart is None else {"chart": chart}})
for c in ("Karpenter", "nginx", None, True): step("helm_release_handler", f"chart {c}", helm(c))
for drop in ("aws_eks_cluster.c", "aws_eks_node_group.", "aws_launch_template.", "aws_subnet.p"):
    d = helm("karpenter"); d["graphdict"] = {k: v for k, v in d["graphdict"].items() if not k.startswith(drop)}; step("helm_release_handler", "Karpenter without " + drop, d)
d = helm("karpenter"); d["graphdict"] = {k.replace("module.x.", ""): v for k, v in d["graphdict"].items()}; d["graphdict"]["module.x.helm_release.k2"] = []; d["meta_data"]["module.x.helm_release.k2"] = {"chart": "karpenter"}; step("helm_release_handler", "two Karpenter releases", d)

# ---- test_hybrid_network.py
R, DX, ON = "aws_customer_gateway.datacentre_router", "aws_dx_connection.directconnect", "tv_aws_onprem.corporate_datacenter"
tr("move_into_group", "test_hybrid_network: out of other boxes", T({"aws_vpc.main": [R, "aws_subnet.a"], "aws_subnet.a": [], R: [DX], DX: []}), resource_pattern="aws_customer_gateway", group_name=ON)
tr("move_into_group", "detach_incoming keeps tv_ and inner arrows", T({"tv_aws_users.u": [R], DX: [R], R: ["aws_customer_gateway.b"], "aws_customer_gateway.b": [], "aws_group.g": [R]}, hidden=["aws_customer_gateway_x"]), resource_pattern=["aws_customer_gateway"], group_name=ON, detach_incoming=True, skip_hidden=True)
tr("move_into_group", "skip_hidden", T({R: [], "aws_vpc.v": [R]}, hidden=["aws_customer_gateway"]), resource_pattern="aws_customer_gateway", group_name=ON, skip_hidden=True)
tr("move_into_group", "hidden as a dict", T({R: [], "aws_vpc.v": [R]}, hidden={"aws_customer_gateway": 1}), resource_pattern="aws_customer_gateway", group_name=ON, skip_hidden=True)
tr("move_into_group", "nothing matches", T({DX: []}), resource_pattern="aws_customer_gateway", group_name=ON)
gw, vpc = "aws_vpc_endpoint.s3", "aws_vpc.main"
step("place_gateway_endpoints", "test_hybrid_network: gateway endpoint", {"graphdict": {vpc: ["aws_subnet.a"], "aws_subnet.a": [gw], gw: []}, "meta_data": {gw: {"vpc_endpoint_type": "Gateway", "vpc_id": "vpc-1"}, vpc: {"id": "vpc-1"}}, "node_list": [], **AWS})
def db(multi):
    s = ["aws_subnet.data[0]~1", "aws_subnet.data[1]~2"]
    return T({"aws_vpc.main": ["aws_az.a", "aws_az.b"], "aws_az.a": [s[0]], "aws_az.b": [s[1]], s[0]: [], s[1]: [], "aws_db_subnet_group.db": ["aws_rds_postgres.db"], "aws_ecs_fargate.app": ["aws_rds_postgres.db"], "aws_rds_postgres.db": []},
        {"aws_db_subnet_group.db": {"subnet_ids": "${aws_subnet.data[*].id}"}, "aws_rds_postgres.db": {"db_subnet_group_name": "${aws_db_subnet_group.db.name}", "multi_az": multi}}, {"aws_db_subnet_group.db": {"subnet_ids": True}})
for m in (True, False, "true", 1, "yes"): step("place_databases", f"test_hybrid_network: multi_az {m}", db(m))
d = db(True); d["graphdict"]["aws_db_subnet_group.db"] = []; step("place_databases", "group by reference", d)
d = db(False); d["graphdict"]["aws_db_subnet_group.db"] = []; d["meta_data"]["aws_rds_postgres.db"]["db_subnet_group_name"] = "grp"; d["original_metadata"]["aws_db_subnet_group.db"]["name"] = "grp"; step("place_databases", "group by name", d)
d = db(False); d["graphdict"]["aws_rds_aurora.x"] = []; d["graphdict"]["aws_db_subnet_group.db"].append("aws_rds_aurora.x"); d["graphdict"]["aws_rds_cluster_parameter_group.p"] = []; d["graphdict"]["aws_db_subnet_group.db"].append("aws_rds_cluster_parameter_group.p"); step("place_databases", "Aurora always spans zones", d)

# ---- test_shared_child_expansion.py (AWS, Azure and GCP names)
for pr, pp, cp, ps, ch, ref in [("aws", "aws_subnet.", "aws_route_table.", ["aws_subnet.web", "aws_subnet.app", "aws_subnet.db"], "aws_route_table.private", "aws_route.default"),
    ("azure", "azurerm_subnet.", "azurerm_route_table.", ['azurerm_subnet.generic["apps.web"]', 'azurerm_subnet.generic["apps.db"]', 'azurerm_subnet.generic["apps.mgmt"]'], 'azurerm_route_table.generic["apps.rt_apps"]', "azurerm_route.default_to_firewall"),
    ("gcp", "google_compute_subnetwork.", "google_compute_route.", ["google_compute_subnetwork.web", "google_compute_subnetwork.app", "google_compute_subnetwork.db"], "google_compute_route.egress", "google_compute_router.nat")]:
    def sc(owners, c=ch): return T({**{p: ([c] if p in owners else []) for p in ps}, c: [], ref: [c]}, {c: {"name": "shared", "provider": pr}}, {c: {"name": "shared"}})
    for title, d in [("all share", sc(ps)), ("one owner", sc(ps[:1])), ("already numbered", sc(ps, ch + "~1"))]: tr("expand_shared_children", f"test_shared_child_expansion: {pr}, {title}", d, parent_pattern=pp, child_pattern=cp)
tr("expand_shared_children", "numbered children too", T({"aws_subnet.a": ["aws_nat_gateway.n~1"], "aws_subnet.b": ["aws_nat_gateway.n~1"], "aws_nat_gateway.n~1": ["aws_eip.e"]}), parent_pattern="aws_subnet.", child_pattern="aws_nat_gateway.", skip_if_numbered=False)

# ---- test_vpc_region_grouping.py
PROV = {"main.tf": [{"aws": {"region": "us-east-1"}}, {"aws": {"alias": "dr", "region": "eu-west-1"}}]}
def reg(vpcs, **k): return {**AWS, "graphdict": {f"aws_vpc.{n}": [] for n in vpcs}, "meta_data": {}, "node_list": [], "all_provider": PROV, "all_resource": {"main.tf": [{"aws_vpc": vpcs}]}, **k}
for title, v in [("two regions", {"primary": {}, "dr": {"provider": "${aws.dr}"}}), ("one region", {"a": {}, "b": {}}), ("unknown alias", {"primary": {}, "x": {"provider": "${aws.nope}"}})]: step("aws_handle_vpc_region_grouping", "test_vpc_region_grouping: " + title, reg(v))
step("aws_handle_vpc_region_grouping", "region box exists", (lambda d: (d["graphdict"].update({"tv_aws_region.eu-west-1": ["x.y"]}), d)[1])(reg({"primary": None, "dr": {"provider": "aws.dr"}})))
P2 = {"p.tf": [{"aws": {"region": "us-east-1"}}, {"aws": {"alias": "w", "region": "us-west-2"}}, {"aws": {"alias": "e", "region": "eu-west-1"}}, {"google": {"region": "x"}}, {"aws": {"alias": "v", "region": "${var.r}"}}]}
def s3(repl, bs={"src": {"provider": "${aws.w}"}, "dst": {"provider": "${aws.e}"}, "id_store": {}}):
    g = {f"aws_s3_bucket.{b}": [] for b in bs}; g["aws_s3_bucket_versioning.src"] = []
    return {**AWS, "graphdict": g, "meta_data": {}, "node_list": [], "all_provider": P2, "all_resource": {"m.tf": [{"aws_s3_bucket": bs}, {"aws_s3_bucket_replication_configuration": {"r": repl}}]}}
rule = lambda b: [{"destination": [{"bucket": b}]}]
for title, r in [("replication", {"bucket": "${aws_s3_bucket.src.id}", "rule": rule("${aws_s3_bucket.dst.arn}")}), ("bare references", {"bucket": "${aws_s3_bucket.id_store}", "rule": rule("${aws_s3_bucket.dst}")}), ("versioned source", {"bucket": "${aws_s3_bucket.src.bucket}", "rule": rule("${aws_s3_bucket.dst.bucket}")}),
    ("literal", {"bucket": "src", "rule": rule("arn:aws:s3:::dst")}), ("no rule", {"bucket": "${aws_s3_bucket.src.id}"}), ("rule as text", {"bucket": "${aws_s3_bucket.src.id}", "rule": "x"}), ("rule as map", {"bucket": "${aws_s3_bucket.src.id}", "rule": {"a": 1}}), ("bucket unknown", {"bucket": True, "rule": []}), ("bucket none", {"bucket": None}), ("bucket list", {"bucket": ["x"]}), ("not a map", "x")]: step("aws_handle_s3_cross_region_grouping", title, s3(r))
step("aws_handle_s3_cross_region_grouping", "one region", s3({}, {"a": {"provider": "${aws.w}"}, "b": {"provider": "aws.w"}, "c": {"provider": "aws"}}))
step("aws_handle_s3_cross_region_grouping", "no aliases", {**s3({}), "all_provider": {"p.tf": [{"aws": {"region": "a"}}]}})
step("aws_handle_s3_cross_region_grouping", "provider as a list", s3({}, {"a": {"provider": ["aws.w"]}}))

# ---- test_subnet_placement.py
SUB = ["aws_subnet.public[0]~1", "aws_subnet.public[1]~2", "aws_subnet.private[0]~1", "aws_subnet.private[1]~2", "aws_subnet.data[0]~1", "aws_subnet.data[1]~2"]
def asg(e, **more):
    g = {s: ["aws_autoscaling_group.app"] for s in SUB}; g["aws_autoscaling_group.app"] = ["aws_launch_template.app", "aws_autoscaling_policy.p"]; g["aws_launch_template.app"] = ["x.y"]; g.update(more)
    return T(g, {**{s: {"id": True} for s in SUB}, "aws_autoscaling_group.app": {"vpc_zone_identifier": e}, "aws_launch_template.app": {}}, {})
for title, e in [("splat", "${aws_subnet.private[*].id}"), ("for", "${[for s in aws_subnet.private : s.id]}"), ("list", ["${aws_subnet.private[0].id}", "${aws_subnet.private[1].id}"]), ("data source", "${data.aws_subnets.private.ids}"), ("unknown", True), ("missing", []), ("other type", "${aws_subnet_group.private.id}")]: step("expand_autoscaling_groups_to_subnets", "test_subnet_placement: " + title, asg(e))
step("expand_autoscaling_groups_to_subnets", "other users of templates; every ECS cluster goes", asg("${aws_subnet.data[*].id}", **{"aws_iam_instance_profile.a": ["aws_launch_template.app"], "aws_iam_instance_profile.b": ["aws_launch_template.app_other"], "aws_launch_template.app_other": [], "aws_ecs_cluster.c": [], "aws_ecs_service.s": ["aws_ecs_cluster.c"]}))
S2 = ["module.vpc.aws_subnet.private[0]~1", "module.vpc.aws_subnet.public[0]~1"]
val("subnets_named_by", "test_subnet_placement: module", S2, ["${module.vpc.aws_subnet.private[*].id}"]); val("subnets_named_by", "test_subnet_placement: ids", S2, ["subnet-0123456789"]); val("subnets_named_by", "hyphen (KW-11)", ["aws_subnet.my-app", "aws_subnet.my"], ["${aws_subnet.my-app.id}"]); val("subnets_named_by", "not only text", S2, [None, True, {"a": "aws_subnet.public"}])
for az in (False, True):
    g = {"aws_vpc.main": ["aws_az.availability_zone_eu_west_1a~1"], "aws_az.availability_zone_eu_west_1a~1": ["aws_subnet.data[0]~1"]} if az else {"aws_vpc.main": ["aws_subnet.data[0]~1"]}
    g.update({"aws_subnet.data[0]~1": ["aws_db_subnet_group.main"], "aws_db_subnet_group.main": ["aws_db_instance.primary"], "aws_db_instance.primary": []}); tr("move_to_vpc_parent", f"test_subnet_placement: zone box {az}", T(g), resource_pattern="aws_db_subnet_group")
tr("move_to_vpc_parent", "no VPC above: only taken out", T({"aws_subnet.a": ["aws_lambda_function.f"], "aws_lambda_function.f": []}), resource_pattern="aws_lambda_function")
tr("move_to_vpc_parent", "GCP boxes", T({"tv_gcp_region.r": ["tv_gcp_zone.z"], "tv_gcp_zone.z": ["google_compute_subnetwork.s"], "google_compute_subnetwork.s": ["google_compute_instance_template.t"], "google_compute_instance_template.t": []}), resource_pattern="google_compute_instance_template.", container_pattern="google_compute_subnetwork.", parent_pattern="tv_gcp_region.", through_pattern="tv_gcp_zone.")

# ---- test_zone_per_parent.py, test_az_naming.py
def zones(one, **k):
    g, m = {}, {}
    for v, ss in {"aws_vpc.prod": [("aws_subnet.prod_a", "x-1a"), ("aws_subnet.prod_b", "x-1b")], "aws_vpc.dev": [("aws_subnet.dev_a", "x-1a"), ("aws_subnet.dev_a2", "x-1a")]}.items():
        g[v] = [n for n, _ in ss]
        for n, z in ss: g[n] = []; m[n] = {"availability_zone": z, "count": 2, "desired_count": 1, "for_each": "x", "max_capacity": 3}
    return T(g, m, {"aws_subnet.dev_a": {"availability_zone_id": "z9", "other": 1}})
IN = dict(parent_pattern="aws_vpc", child_pattern="aws_subnet", intermediate_node_generator="generate_az_node_name")
for one in (True, False): tr("insert_intermediate_node", f"test_zone_per_parent: one_per_parent {one}", zones(one), **IN, one_per_parent=one)
tr("insert_intermediate_node", "attributes from the plan", zones(1), **IN, one_per_parent=True, plan_metadata_keys=["availability_zone", "availability_zone_id", "region"])
tr("insert_intermediate_node", "box missing", zones(1), **IN, create_if_missing=False)
tr("insert_intermediate_node", "unknown generator", zones(1), **{**IN, "intermediate_node_generator": "no_such_function"})
tr("insert_intermediate_node", "missing argument", zones(1), parent_pattern="aws_vpc", child_pattern="aws_subnet")
tr("delete_nodes", "unexpected argument", zones(1), resource_pattern="x", surprise=True)
tr("no_such_operation", "unknown operation", zones(1), resource_pattern="x")
g = {"aws_vpc.a": ["aws_subnet.x"], "aws_vpc.b": ["aws_az.availability_zone_x_1a~1", "aws_az.availability_zone_x_1a~7"], "aws_az.availability_zone_x_1a~1": [], "aws_az.availability_zone_x_1a~7": [], "aws_az.availability_zone_x_1a~b": [], "aws_subnet.x": []}
g["aws_vpc.b"].append("aws_az.availability_zone_x_1a~b"); tr("insert_intermediate_node", "number after the highest copy", T(g, {"aws_subnet.x": {"availability_zone": "x-1a"}}), **IN, one_per_parent=True)
U = {"availability_zone": True, "availability_zone_id": True}
for n, m in [("aws_subnet.a", {"availability_zone_id": "euw1-az2", "availability_zone": "eu-west-1b"}), ("aws_subnet.a~1", {"availability_zone": "eu-west-1b"}), *[(f"aws_subnet.private~{i}", {**U, "region": "eu-west-1"}) for i in (1, 2, 3, 0)], ("module.vpc.aws_subnet.public[0]", {**U, "region": "eu-west-1"}), ("aws_subnet.local", {**U, "region": "us-east-1"}), ("aws_subnet.local", {}),
    ("aws_subnet.local", {"region": "local"}), ("aws_subnet.l", {"availability_zone": "True", "region": True}), ("aws_subnet.l", {"availability_zone_id": None, "availability_zone": "", "region": ""}), ("aws_subnet.l", {"availability_zone": "eu-1É"}), ('aws_subnet.l["a"]~4', {}), ("aws_subnet.l[12]", {}), ("aws_subnet.l~\u0663", {}), ("aws_subnet.l", {"availability_zone_id": ["a-b"]}), ("aws_subnet.l", {"availability_zone": "${data.x.names[0]}"}), ("", {})]: val("generate_az_node_name", "test_az_naming", n, m)

# ---- test_repeated_types.py
g = {f"aws_instance.web{i}": [] for i in range(10)}; g.update({f"aws_ecs_task_definition.t{i}": [] for i in range(9)}); AG = dict(resource_types=["aws_lambda_function"], threshold=3, any_type_minimum=10)
tr("auto_group_by_type", "test_repeated_types: ten or more", T(g), **AG)
g = {f"aws_instance.web{i}": [] for i in range(12)}; g["aws_subnet.private"] = ["aws_instance.web0", "aws_instance.web1"]; g["aws_lambda_function.door"] = []; g["aws_vpc.main"] = ["aws_subnet.private", "aws_lambda_function.door"]; g.update({f"aws_lambda_function.f{i}": [] for i in range(3)})
tr("auto_group_by_type", "test_repeated_types: network boxes", T(g), **AG)
g = {f"aws_instance.web{i}": [] for i in range(10)}; g["aws_instance.web0"] = ["aws_subnet.private"]; g["aws_subnet.private"] = []; tr("auto_group_by_type", "test_repeated_types: pointing at its subnet", T(g), **AG)
tr("auto_group_by_type", "hidden types and existing set", T({f"aws_sqs_queue.q{i}": [] for i in range(3)} | {f"aws_eip.q{i}": [] for i in range(3)}, hidden=["aws_eip"], auto_grouped_resources={"$set": ["aws_x.y"]}), resource_types=[], any_type_minimum=2)

# ---- test_annotation_groups.py: a user's group wins
tr("group_shared_services", "user group wins", T({"aws_group.mine": ["aws_kms_key.a"], "aws_kms_key.a": [], "aws_kms_key.b": [], "aws_ecr_repository.x": [], "aws_cloudwatch_log_group.l": [], "aws_ssm_parameter.cluster": []}), service_patterns=["aws_kms_key", "aws_ecr_repository", "aws_cloudwatch_log_group", "aws_ssm_parameter"])
AC = {"aws_subnet.sandbox": ["aws_bedrockagentcore_code_interpreter.sandbox"], "aws_bedrockagentcore_code_interpreter.sandbox": [], "aws_bedrockagentcore_agent_runtime.agent": [], "aws_bedrockagentcore_memory.chat": []}
GS = dict(service_patterns=["aws_bedrockagentcore_"], group_name="aws_group.bedrock_agentcore", always_include="", skip_contained=True, minimum=2)
tr("group_shared_services", "test_agentcore: in a network box", T(AC), **GS); tr("group_shared_services", "test_agentcore: one part", T({"aws_bedrockagentcore_memory.chat": []}), **GS)
tr("group_shared_services", "nothing but the constant member", T({"aws_x.y": []}), service_patterns=["aws_kms_key"])

# ---- test_agentcore.py: targets and labels
GT = "aws_bedrockagentcore_gateway_target."; arn = "arn:aws:lambda:eu-west-1:123456789012:function:agent-tool-orders"
A2 = lambda g, m={}: T(g, copy.deepcopy(m), copy.deepcopy(m))
step("aws_handle_agentcore_gateway_targets", "test_agentcore: linked already", A2({"aws_bedrockagentcore_gateway.tools": [GT + "search"], "aws_lambda_function.search": [GT + "search"], GT + "search": []}, {GT + "search": {"lambda_arn": arn}, "aws_lambda_function.search": {"function_name": "agent-tool-orders"}}))
step("aws_handle_agentcore_gateway_targets", "test_agentcore: literal ARN", A2({"aws_bedrockagentcore_gateway.tools": [GT + "orders"], GT + "orders": [], "aws_lambda_function.orders": []}, {GT + "orders": {"lambda_arn": arn}, "aws_lambda_function.orders": {"function_name": "agent-tool-orders"}}))
step("aws_handle_agentcore_gateway_targets", "test_agentcore: other targets", A2({GT + "w": ["aws_bedrockagentcore_gateway.tools"], "aws_bedrockagentcore_gateway.tools": []}))
for a in (arn.replace("aws:", "aws-us-gov:"), arn + ":live and " + arn[:-1], arn.replace("aws:", "AWS:")): step("aws_handle_agentcore_gateway_targets", "ARN " + a, A2({GT + "o": [], "aws_lambda_function.o": [], "aws_lambda_function.p": []}, {GT + "o": {"x": [a]}, "aws_lambda_function.o": {"function_name": "agent-tool-orders"}, "aws_lambda_function.p": {"function_name": "agent-tool-order"}}))
tc = lambda u: {"target_configuration": [{"mcp": [{"lambda": None}, {"mcp_server": [{"endpoint": u}]}]}]}
G, RT = "aws_bedrockagentcore_gateway.", "aws_bedrockagentcore_agent_runtime."
step("aws_handle_agentcore_labels", "test_agentcore: MCP parts", A2({G + "g": [], RT + "r": [], GT + "t": []}, {G + "g": {"protocol_type": "MCP"}, RT + "r": {"protocol_configuration": [{"server_protocol": "MCP"}]}, GT + "t": tc("https://tools.example.org/mcp")}))
step("aws_handle_agentcore_labels", "test_agentcore: A2A, HTTP, tool, two targets of one server", A2({RT + "helper": [], RT + "agent": [], RT + "tool": [], GT + "a": [], GT + "b": []}, {RT + "helper": {"protocol": "A2A"}, RT + "agent": {"protocol": "HTTP"}, RT + "tool": {"protocol": "mcp", "mcp_tool": True}, GT + "a": tc("https://x.io/1"), GT + "b": tc("https://X.io:9/2")}))
for title, ann in [("label kept", {"update": {G + "g": {"label": "mine"}}}), ("update is empty", {"update": None}), ("other keys", {"add": {}, "update": {G + "g": {"x": 1}}}), ("entry is text", {"update": {G + "g": "x"}})]: step("aws_handle_agentcore_labels", title, {**A2({G + "g": []}, {G + "g": {"protocol_type": "MCP"}}), "annotations": ann})
step("aws_handle_agentcore_labels", "no plan metadata", {k: v for k, v in A2({GT + "t": []}, {GT + "t": tc("https://a.b")}).items() if k != "original_metadata"})
for u in ["https://mcp.example.com/v1/mcp?token=x", "https://abc.lambda-url.eu-west-1.on.aws/", "http://user:pw@Host.io:80/x", "https://${var.h}/x", "https://a-${b}.c/", "//x.y", "x", None, 5, "1x://h.i", "ht tp://h.i", " \n https://h.i", "https://h\t.i", "://h.i", "https://[::1]:80/x", "https://[::1%Eth0]/x", "https://[1.2.3.4]/", "https://[::1/", "https://x[::1]/", "https://[v1.a:b]/", "https://[vz]/", "https:///path", "https://h.i?x#y", "https://@/", "https://A@B@C.d", "a+b-c.d://h.i", "https://h%41X.i", "https://bedrock.amazonaws.com", "x https://h.i", "https://a:b:c/"]: val("host", str(u), u)
PN = ["g", "my_gateway", "my-gateway", "agent", "AgentCore", "this", "resource", "mcp_mysql_tools", "a_very_long_name_for_a_gateway_that_wraps", "Supercalifragilisticexpialidocious_x", "bedrockagentcore", "gateway", "runtime_agent", "API_gw", "x1y2", "empty", "random_tool", "vpc", "sqs_to_lambda", "ab", "gateway_bedrockagentcore"]
for ty in (G, RT):
    for n in PN:
        for pre, post in [("", ""), ("module.agents.", ""), ("", '["orders.eu-west_1/a"]'), ("module.m[\"k.1\"].", "[0]~1"), ("module.google_x.", "~2"), ("", '["ünï çode"]')]: val("pretty_name", "", pre + ty + n + post)
val("pretty_name", "three parts in a key", "module.m." + G + 'x["a.vpc.this"]'); val("pretty_name", "zone in the path", "module.tv_aws_az." + G + "x")

# ---- test_zone_spanning.py
out("graphnone", "_spread_copies_over_keyed_subnets", "test_zone_spanning: own copies", input=T({'aws_subnet.app["az1"]~1': ["aws_security_group.app~1"], 'aws_subnet.app["az2"]~1': ["aws_security_group.app~1"], "aws_security_group.app~1": ["aws_instance.web~1"], "aws_security_group.app~2": ["aws_instance.web~2"], "aws_nat_gateway.one~1": []}))
out("graphnone", "_spread_copies_over_keyed_subnets", "test_zone_spanning: distinct numbers", input=T({'aws_subnet.app["az1"]~1': ["aws_instance.web~1"], 'aws_subnet.app["az2"]~2': ["aws_instance.web~2"], "aws_instance.web~1": [], "aws_instance.web~2": []}))

# ---- Glue (test_handler_functions_exist.py) and the entries no golden case triggers or changes, through step 10
h = lambda title, d: out("handlers", "handle_special_resources", title, input=d)
def H(g, m={}, **k): return {**T(g, {**{n: {} for n in g}, **copy.deepcopy(m)}, copy.deepcopy(m)), "original_graphdict": copy.deepcopy(g), "annotations": {}, **k}
h("glue table to bucket", H({"aws_glue_catalog_table.report": [], "aws_s3_bucket.reports": ["aws_glue_catalog_table.report"]}, {"aws_glue_catalog_table.report": {"storage_descriptor": [{"location": "s3://reports/x"}]}}))
h("customer gateway", H({"aws_customer_gateway.r": ["aws_vpn_connection.v"], "aws_vpn_connection.v": [], "aws_vpc.v": ["aws_customer_gateway.r"]}))
h("customer gateway not in the plan (KW-33)", H({"aws_customer_gateway.this": [], "aws_dx_connection.d": []}, node_list=["aws_dx_connection.d"]))
h("helm release", helm("karpenter") | {"original_graphdict": {}, "annotations": {}})
h("AppSync resolvers", H({"aws_appsync_graphql_api.a": ["aws_appsync_resolver.r"], "aws_appsync_resolver.r": ["aws_dynamodb_table.t"], "aws_dynamodb_table.t": []}))
h("CloudFront", H({"aws_cloudfront_distribution.c": [], "aws_acm_certificate.acm": [], "aws_waf_web_acl.w": ["aws_cloudfront_distribution.c"], "aws_lb.l": ["aws_waf_web_acl.w"]}, {"aws_cloudfront_distribution.c": {"viewer_certificate": [{"acm_certificate_arn": "x"}]}, "aws_lb.l": {"load_balancer_type": "network"}}))
h("API gateway", H({"aws_api_gateway_rest_api.a": ["aws_api_gateway_integration.i"], "aws_api_gateway_integration.i": ["aws_lambda_permission.p"], "aws_lambda_function.f": ["aws_lambda_permission.p"], "aws_lambda_permission.p": []}))
h("route tables", H({"aws_vpc.v": ["aws_subnet.a", "aws_subnet.b"], "aws_subnet.a": ["aws_route_table.r"], "aws_subnet.b": ["aws_route_table.r"], "aws_route_table.r": [], "aws_route.d": ["aws_route_table.r"]}, {"aws_subnet.a": {"availability_zone": "eu-west-1a"}, "aws_subnet.b": {"availability_zone": "eu-west-1b"}}))
h("SageMaker", H({"aws_sagemaker_endpoint.e": [], "aws_sagemaker_endpoint_configuration.c": ["aws_sagemaker_endpoint.e"], "aws_sagemaker_model.m": ["aws_sagemaker_endpoint_configuration.c"]}))
h("VPC regions", H({"aws_vpc.primary": [], "aws_vpc.dr": []}, all_provider=PROV, all_resource={"m.tf": [{"aws_vpc": {"primary": {}, "dr": {"provider": "${aws.dr}"}}}]}))
h("secret rotation", H({"aws_secretsmanager_secret.s": ["aws_secretsmanager_secret_rotation.r"], "aws_secretsmanager_secret_rotation.r": [], "aws_lambda_function.f": []}, {"aws_secretsmanager_secret_rotation.r": {"rotation_lambda_arn": "arn:aws:lambda:x:1:function:f"}}))
h("AgentCore", H({G + "g": [GT + "t"], GT + "t": [], RT + "r": [], "aws_lambda_function.f": [], "aws_cognito_user_pool.u": [RT + "r"], "aws_bedrockagentcore_workload_identity.w": [RT + "r"]}, {G + "g": {"protocol_type": "MCP"}, GT + "t": {"lambda_arn": arn}, "aws_lambda_function.f": {"function_name": "agent-tool-orders"}}))
h("event sources", H({"aws_lambda_event_source_mapping.m": ["aws_sqs_queue.q", "aws_lambda_function.f"], "aws_lambda_event_source_mapping.k": ["aws_lambda_function.f", "aws_kinesis_stream.k"], "aws_sqs_queue.q": ["aws_lambda_event_source_mapping.m"], "aws_lambda_function.f": []}))
h("substring trigger (KW-26)", H({"aws_lb_target_group.t": [], "aws_lb.l": ["aws_lb_target_group.t"]}, node_list=["aws_lb_target_group.t"]))
h("random strings", H({"random_string.a": [], "aws_s3_bucket.b": ["random_string.a"]}))
h("nothing in the node list", H({"aws_vpc.v": []}, node_list=[]))

# ---- Security groups
SGN = "aws_security_group."
def sg(g, m=None): return T(g, {k: {} for k in g} if m is None else m)
B0 = {"aws_vpc.v": [SGN + "s", "aws_subnet.a"], "aws_subnet.a": ["aws_instance.w"], SGN + "s": [], "aws_instance.w": [SGN + "s"]}
for n in ("aws_handle_sg", "handle_sg_relationships"):
    step(n, "empty group takes its resource", sg(copy.deepcopy(B0)))
    g = copy.deepcopy(B0); g["aws_instance.x"] = [SGN + "s"]; g["aws_subnet.a"].append("aws_instance.x"); step(n, "shared by two", sg(g))
    g = copy.deepcopy(B0); g[SGN + "s"] = ["aws_instance.w"]; g["aws_instance.w"] = [SGN + "s", SGN + "gone"]; step(n, "mutual link", sg(g))
    g = {SGN + "s": ["aws_x.y"], "aws_instance.w~1": [SGN + "s"], "aws_instance.w~2": [SGN + "s"], "aws_subnet.a~1": ["aws_instance.w~1"], "aws_subnet.a~2": ["aws_instance.w~2"]}; step(n, "numbered", sg(g))
    g = {SGN + "s": ["aws_x.y"], "aws_instance.app": [SGN + "s"], "aws_lambda_function.app": [SGN + "s"]}; step(n, "one name, two types", sg(g))
    g = {SGN + "s": ["aws_x.y"], 'aws_instance.app["a.b"]': [SGN + "s"]}; step(n, "dot in a key (KW-19)", sg(g))
g = {SGN + "a": ["aws_security_group_rule.r"], "aws_security_group_rule.r_other": ["aws_instance.no"], "aws_security_group_rule.r": ["aws_instance.i"], SGN + "b": ["aws_security_group_rule.e", "aws_security_group_rule.none"], "aws_security_group_rule.e": [], "aws_instance.i": []}
step("handle_indirect_sg_rules", "first name containing the rule", sg(g)); step("aws_handle_sg", "rules", sg(g))
step("duplicate_sg_connections", "invented names", sg({SGN + "a": ["aws_instance.w"], SGN + "b": ["aws_instance.w"], "aws_vpc.v": ["aws_instance.w"]}))
step("aws_handle_sg", "in the VPC only: gone", sg({"aws_vpc.v": [SGN + "s"], SGN + "s": ["aws_instance.w"], "aws_instance.w": []}))

# ---- Load balancers
def lb(m, g={}, more={}): return T({"aws_lb.elb": ["aws_ecs_service.s", "aws_acm_certificate.acm"], "aws_ecs_service.s": ["aws_lb.elb"], "aws_subnet.a": ["aws_lb.elb"], "aws_vpc.v": ["aws_lb.elb"], "aws_cloudfront_distribution.c": ["aws_lb.elb"], "aws_acm_certificate.acm": ["aws_lb.elb"], **g}, {"aws_lb.elb": m, "aws_ecs_service.s": {"count": 3}, "aws_subnet.a": {}, **more}, {})
for title, d in [("application", lb({"count": "2"})), ("network", lb({"load_balancer_type": "network", "count": 5})), ("not a variant", lb({"load_balancer_type": "x", "count": 1})), ("no count", lb({})), ("bad count", lb({"count": "${var.n}"})), ("no links", lb({}, {"aws_lb.elb": []})), ("in a module", lb({"count": 1}, {"module.m.aws_lb.x": ["module.m.aws_ecs_service.s"], "module.m.aws_subnet.p": ["module.m.aws_lb.x"]}, {"module.m.aws_lb.x": {"count": 1}, "module.m.aws_ecs_service.s": {"count": 4}})), ("no metadata", {**lb({}), "meta_data": {}}), ("true and float", lb({"count": True}, {}, {"aws_ecs_service.s": {"count": 2.9}})), ("underscore", lb({"count": " +1_0 "}, {}, {"aws_ecs_service.s": {"count": "11"}}))]: step("aws_handle_lb", title, d)

# ---- EFS, autoscaling, SQS
g = {"aws_efs_file_system.f": ["aws_efs_mount_target.m[0]~1", "aws_kms_key.k", "aws_gone.x"], "aws_efs_file_system.g": [], "aws_efs_mount_target.m[0]~1": [], "aws_efs_mount_target.m[1]~2": [], "aws_kms_key.k": [], "aws_ecs_service.s": ["aws_efs_file_system.f", "aws_efs_file_system.g"], "aws_lambda_function.l": ["aws_efs_file_system.f"], "aws_cloudwatch_log_group.g": ["aws_efs_file_system.f"]}
step("aws_handle_efs", "mount targets (KW-31)", T(g)); step("aws_handle_efs", "no mount target", T({k: v for k, v in g.items() if "mount" not in k}))
def aas(c, own=None): return T({"aws_appautoscaling_target.t": ["aws_ecs_service.s", "aws_appautoscaling_policy.p", "aws_x.y"], "aws_subnet.a": ["aws_ecs_service.s", "aws_appautoscaling_policy.p"], "aws_subnet.b": ["aws_ecs_service.s"], "aws_ecs_service.s": []}, {"aws_subnet.a": {} if c is None else {"count": c}, "aws_subnet.b": {"count": 9}, **({"aws_appautoscaling_target.t": {"count": own}} if own else {})})
for c in (2, "3", True, 2.5, [1], "x", None, "10000000000000000000000"): step("aws_handle_autoscaling", f"count {c!r}", aas(c))
step("aws_handle_autoscaling", "own count", aas(2, 7)); step("aws_handle_autoscaling", "no target", T({"aws_subnet.a": []}))
Q, QP = "aws_sqs_queue.", "aws_sqs_queue_policy."
g = {Q + "q": [QP + "p"], QP + "p": [], "aws_sns_topic.t": [QP + "p", Q + "z"], Q + "z": [QP + "p2"], QP + "p2": [], "aws_iam.x": [QP + "p2", QP + "none"]}
step("handle_special_cases", "queue policies", T(g)); out("graph", "link_sqs_queue_policy", "queue policies", input=T(g))
out("graph", "link_ec2_to_iam_roles", "roles", input=T({"aws_iam_role.r": ["aws_iam_instance_profile.p", "aws_instance.b"], "aws_iam_role.s": ["aws_iam_instance_profile.p"], "aws_iam_instance_profile.p": ["aws_instance.a", "aws_instance.b", "aws_eip.x"], "aws_iam_instance_profile.q": ["aws_instance.c"]}))

# ---- Step 16
S = lambda i, **k: {"id": f"subnet-{i}", "availability_zone_id": f"az{i}", "vpc_id": "vpc-1", **k}
def place(g, m, p=None): return T({"aws_vpc.v": [], "aws_az.a": ["aws_subnet.a"], "aws_az.b": ["aws_subnet.b"], "aws_subnet.a": [], "aws_subnet.b": [], **g}, {"aws_vpc.v": {"id": "vpc-1"}, "aws_subnet.a": S(1), "aws_subnet.b": S(2), **m}, p or {})
two = ["subnet-1", "subnet-2"]
for title, d in [("instances", place({"aws_instance.i": []}, {"aws_instance.i": {"subnet_id": "subnet-2"}})), ("copies in turn (KW-20)", place({f"aws_instance.i~{n}": [] for n in range(1, 12)}, {"aws_instance.i": {"subnet_ids": two}})),
    ("load balancer copies", place({"aws_lb.l": ["aws_ecs_service.s"], "aws_route53_record.r": ["aws_lb.l"], "aws_ecs_service.s": []}, {"aws_lb.l": {"subnets": two}}, {"aws_lb.l": {"x": 1}})), ("load balancer beside its variant", place({"aws_lb.elb": ["aws_alb.elb"], "aws_alb.elb": []}, {"aws_lb.elb": {"subnets": two}, "aws_alb.elb": {"subnets": two}})),
    ("subnet_mapping is not seen", place({"aws_lb.l": []}, {"aws_lb.l": {"subnet_mapping": [{"subnet_id": "subnet-1"}]}})), ("DB subnet group by name", place({"aws_db_instance.d": []}, {"aws_db_instance.d": {"db_subnet_group_name": "g"}, "aws_db_subnet_group.g": {"name": "g", "subnet_ids": two + [True]}})),
    ("variant borrows", place({"aws_fargate.f": []}, {"aws_ecs_service.s": {"network_configuration": [{"subnets": ["subnet-2"]}]}})), ("known resource does not borrow", place({"aws_instance.i": []}, {"aws_instance.i": {}, "aws_instance.j": {"subnet_id": "subnet-1"}})), ("unknown resource borrows", place({"aws_instance.i": []}, {"aws_instance.j": {"subnet_id": "subnet-1"}})),
    ("plan first", place({"aws_instance.i": []}, {"aws_instance.i": {"subnet_id": "subnet-1"}}, {"aws_instance.i": {"subnet_id": "subnet-2"}})), ("no ids", T({"aws_subnet.a": [], "aws_instance.i": []}, {"aws_instance.i": {"subnet_id": "subnet-1"}}))]: step("place_resources_in_subnets", title, d); step("match_resources", title, d)
def nat(sub, **k): return place({"aws_nat_gateway.n": ["aws_eip.e"], "aws_eip.e": ["aws_nat_gateway.n"], "aws_nat_gateway.n~9": []}, {**k, **sub}, {"aws_nat_gateway.n": {"availability_mode": "regional", "regional_nat_gateway_address": [{"availability_zone_id": "az9"}, {"availability_zone_id": "az1"}, "x", {"availability_zone_id": "az2"}]}})
RTB = {"aws_route_table.t": {"id": "rt-1", "route": [{"cidr_block": "0.0.0.0/0", "gateway_id": "igw-1"}]}, "aws_route_table_association.t": {"route_table_id": "rt-1", "subnet_id": "subnet-1"}, "aws_route.r": {"route_table_id": "rt-2", "destination_cidr_block": "0.0.0.0/0", "gateway_id": "igw-2"}, "aws_route_table_association.u": {"route_table_id": "rt-2", "subnet_id": "subnet-2"}}
for title, sub, k in [("route tables", {}, RTB), ("public addresses", {"aws_subnet.a": S(1, map_public_ip_on_launch=True)}, {}), ("tier tag", {"aws_subnet.b": S(2, tags={"tier": "PUB"})}, {}), ("name tag", {"aws_subnet.b": S(2, tags={"Name": "x-pub-1"})}, {}), ("nothing public", {}, {}), ("tags as text", {"aws_subnet.b": S(2, tags="public")}, {})]: out("none", "place_regional_nat_gateways", title, input=nat(sub, **k))
d = nat({}); d["graphdict"]['aws_subnet.k["Pub-1"]'] = []; d["meta_data"]['aws_subnet.k["Pub-1"]'] = S(3, availability_zone_id="az1"); out("none", "place_regional_nat_gateways", "key of the subnet", input=d)
def ecs(g, m={}): return place({**g}, {"aws_lb_target_group.t": {"arn": "arn:t"}, "aws_ecs_service.s": {"load_balancer": [{"target_group_arn": "arn:t"}, {"target_group_arn": "arn:u"}, "x"]}, **m})
for title, g in [("generic", {"aws_lb.l": ["aws_lb_target_group.t"], "aws_ecs_service.s": [], "aws_ecs_cluster.c": []}), ("variant preferred", {"aws_lb.l": [], "aws_alb.elb": [], "aws_fargate.s": [], "aws_ec2ecs.x": []}), ("paired by zone", {"aws_alb.l~1": [], "aws_alb.l~2": [], "aws_fargate.s~1": [], "aws_fargate.s~2": [], "aws_subnet.a": ["aws_alb.l~1", "aws_fargate.s~2"], "aws_subnet.b": ["aws_alb.l~2", "aws_fargate.s~1"]}), ("numbered on one side", {"aws_alb.l~1": [], "aws_fargate.s": []}), ("no balancer", {"aws_ecs_service.s": []})]: out("none", "link_lb_to_ecs_services", title, input=ecs(g))
E = "aws_ecr_repository."
out("none", "_dedupe_placeholder_nodes", "real ones in modules", input=T({E + "ecr": [], "module.a." + E + "x": [], "module.b." + E + "y": ["z.z"], "aws_ecs_service.s": [E + "ecr", "module.a." + E + "x"]}, {E + "ecr": {}}))
out("none", "_dedupe_placeholder_nodes", "two at the top level", input=T({E + "a": [], E + "b": [], "aws_x.y": [E + "a"]})); out("none", "_dedupe_placeholder_nodes", "alone or with links", input=T({E + "a": ["aws_x.y"], "aws_x.y": []}))
out("graph", "match_sg_to_subnets", "copies", input=T({"aws_subnet.a[0]~1": [SGN + "s~1"], "aws_subnet.a[1]~2": [], "aws_subnet.b[1]~2": [], "aws_subnet.a": [SGN + "s"], SGN + "s~1": [], SGN + "s~2": []}))
out("graph", "_remove_consolidated_subnet_refs", "links", input=T({"aws_vpc.v": ["aws_subnet.a", "aws_subnet.b~1", "aws_subnet.c[0]", "aws_x.y"], "aws_vpc_endpoint.e": ["aws_subnet.a"], "aws_az.z": ["aws_subnet.a"]}))
out("graph", "_fill_empty_groups_with_space", "blanks", input=T({"aws_vpc.v": [], "module.m.aws_subnet.a": [], "aws_subnet.b": ["aws_x.y"], "aws_subnet.c": [], "aws_az.z": [], "tv_blank.empty~2": ["aws_x.y"]}))
out("graphnone", "_remove_redundant_blanks", "blanks", input=T({"aws_subnet.a": ["tv_blank.empty~1", "aws_x.y"], "aws_subnet.b": ["tv_blank.empty~2"], "aws_vpc.v": ["tv_blank.empty~3", "aws_x.y"], **{f"tv_blank.empty~{i}": [] for i in (1, 2, 3, 4)}}))

# ---- Transformers without a test upstream
C = {"aws_a.s": ["aws_m.x"], "aws_m.x": ["aws_t.a", "aws_t.b", "aws_a.s"], "aws_t.a": [], "aws_t.b": [], "aws_a.r": ["aws_m.x"], "aws_o.o": ["aws_m.x"]}
for r in (True, False): tr("create_transitive_links", f"two targets, two sources, remove {r}", T(C), source_pattern="aws_a", intermediate_pattern="aws_m", target_pattern="aws_t", remove_intermediate=r)
tr("create_transitive_links", "defaults, no self-link", T(C), source_pattern="aws_a", intermediate_pattern="aws_m", target_pattern="aws_a")
PE = {"aws_i.m": ["aws_t.a", "aws_s.q", "aws_s.new"], "aws_s.q": ["aws_i.m"], "aws_t.a": [], "aws_i.empty": [], "aws_i.half": ["aws_s.q"]}
for r in (True, False): tr("link_peers_via_intermediary", f"remove {r}", T(PE, {"aws_i.m": {}}), intermediary_pattern="aws_i", source_pattern="aws_s", target_pattern="aws_t", remove_intermediary=r)
CC = {"aws_a.s": ["aws_x.1", "aws_x.2", "aws_x.1"], "aws_t.a": ["aws_x.1"], "aws_t.b": ["aws_x.1", "aws_x.2"], "aws_x.1": [], "aws_x.2": []}
for r in (True, False): tr("link_via_common_connection", f"remove {r}", T(CC), source_pattern="aws_a", target_pattern="aws_t", remove_shared_connection=r)
SC = {"aws_n.x": ["aws_s.c"], "aws_t.l": ["aws_n.x"], "aws_s.c": [], "aws_vpc.v": ["aws_t.l"], "aws_o.o": ["aws_t.l"]}
for r in (True, False): tr("link_via_shared_child", f"remove {r}", T(SC), source_pattern="aws_s", target_pattern="aws_t", remove_intermediate=r)
for k, p in [("a", "x"), ("b", "None"), ("c", ""), ("d", "'k': 'v'"), ("e", "True")]: tr("link_by_metadata_pattern", f"{k} {p}", T({"aws_s.a": [], "aws_s.b": ["aws_sns_topic"]}, {"aws_s.a": {"a": "xx", "b": None, "d": [{"k": "v"}], "e": True}}), source_pattern="aws_s", target_resource="aws_sns_topic", metadata_key=k, metadata_value_pattern=p)
for r in (True, False): tr("bidirectional_link", f"cleanup {r}", T({"aws_m.a": [], "aws_m.b": ["aws_f.x"], "aws_f.x": ["aws_m.a", "aws_m.a"], "aws_f.y": []}), source_pattern="aws_m", target_pattern="aws_f", cleanup_reverse=r)
tr("create_group_node", "new box", T({"aws_a.a": []}), group_name="aws_group.g", children=["aws_a.a", "aws_b.b", "aws_a.a"]); tr("create_group_node", "existing box", T({"aws_group.g": ["aws_a.a"]}), group_name="aws_group.g", children=["aws_a.a", "aws_b.b"], metadata=None)
MP = {"aws_subnet.a": ["aws_i.i"], "aws_subnet.b": ["aws_i.i"], "aws_vpc.v": [], "aws_vpc.w": [], "aws_i.i": []}
tr("move_to_parent", "two parents", T(MP), resource_pattern="aws_i", from_parent_pattern="aws_subnet", to_parent_pattern="aws_vpc"); tr("move_to_parent", "nowhere to go", T(MP), resource_pattern="aws_i", from_parent_pattern="aws_subnet", to_parent_pattern="aws_az")
DN = {"aws_i.i": ["aws_x.y"], "aws_i.ii": [], "aws_p.p": ["aws_i.i", "aws_i.i", "aws_i.ii"], "module.m.aws_p.q": ["module.m.aws_i.i"], "module.m.aws_i.i": []}
for r in (True, False): tr("delete_nodes", f"remove_from_parents {r}", T(DN, {"aws_i.i": {}}, {"aws_i.i": {}}), resource_pattern="aws_i.", remove_from_parents=r)
RS = {"aws_vpc.v": ["aws_db_subnet_group.g"], "aws_vpc.w": ["aws_db_subnet_group.g", SGN + "s"], "aws_db_subnet_group.g": ["aws_db_instance.d", "aws_db_instance.e"], SGN + "s": ["aws_db_instance.d"], SGN + "t": ["aws_db_instance.d"], "aws_db_instance.d": []}
tr("redirect_to_security_group", "groups replace the resource", T(RS), resource_pattern="aws_db_subnet_group"); tr("redirect_to_security_group", "no group", T({k: v for k, v in RS.items() if SGN not in k}), resource_pattern="aws_db_subnet_group")

val("host", "brackets in the user name", "https://[a]@h.i/"); val("generate_az_node_name", "digits of another script", "aws_subnet.l~\U0001D7DB\U0001D7D8", {})
for m in [{"subnet_id": "x", "subnets": ["subnet-1", "y", 1], "subnet_ids": ["subnet-2"], "network_configuration": [{"subnets": ["subnet-3"]}, {"subnets": "subnet-9"}, "x"], "subnet_mapping": [{"subnet_id": "subnet-4"}, {"subnet_id": "z"}, {"subnet_id": True}, {}, 1]}, {"subnet_id": True, "subnets": "subnet-1", "network_configuration": {"subnets": ["subnet-1"]}}, {}]: val("subnet_ids", "all attributes", m)
step("aws_handle_s3_cross_region_grouping", "no source", s3({"rule": rule("${aws_s3_bucket.dst.arn}")}))
for t, d in [("text for a file", {"all_provider": {"p": "x"}}), ("text for a block", {"all_provider": {"p": ["x"]}}), ("provider is text", {"all_provider": {"p": [{"aws": "x"}]}}), ("list of VPCs", {"all_resource": {"p": [{"aws_vpc": ["x"]}]}}), ("nothing parsed", {"all_provider": None, "all_resource": None})]: step("aws_handle_vpc_region_grouping", t, reg({"a": {}}, **d))
step("aws_handle_agentcore_labels", "annotations is None", {**A2({G + "g": []}, {G + "g": {"protocol_type": "MCP"}}), "annotations": None})
step("aws_handle_agentcore_labels", "metadata is text", A2({G + "g": []}, {G + "g": "protocol_type"}))

# ---- ast.literal_eval
L = ["[]", "{}", "()", "(1)", "(1,)", "1,2", "1,", "", " ", "\n1", "\n 1", " 1", "1\n", "1\n2", "[1,\n 2]", "[1, 2,]", "[,]", "[1 2]", "{1: 2, '1': 3}", "{'a': 1, 'a': 2, 'b': 3}", "{1, 2, 2}", "{1: 2, 3}", "{1, 2: 3}", "{[]: 1}", "{(1, 2): 3}", "{([],): 3}", "set()", "set( )", "set([])", "None", "True", "true", "null", "-1", "+1", "--1", "- 1", "-(1)", "-(-1)", "-True", "-'a'", "1+2", "1-2", "1_000", "1__0", "1_", "_1", "01", "00", "0_0", "0x1F", "0X_ff", "0x", "0o17", "0b101", "0b2", "1.5", "1.", ".5", ".", "1e3", "1E-3", "1e", "01.5", "01e1", "1.2.3", "1a", "99999999999999999999999", "-9223372036854775808", "9223372036854775808",
     "'a'", '"a"', "'a' 'b'", "'a' \"b\"\n", "['a'\n'b']", "'a\\n\\t\\\\\\'\\\"'", "'\\x41\\u00e9\\U0001F600\\101\\7\\0'", "'\\x4'", "'\\u12'", "'\\U00110000'", "'\\q\\-'", "'a\\\nb'", "'a\nb'", "'''a\nb'''", "''", "''''''", "'''a'b''c'''", "r'\\n\\''", "R'x'", "u'x'", "ur'x'", "f'x'", "'a", "'a\\'", "'é中😀'", "# c\n1", "1 # c", "[1, # c\n2]", "[1", "1]", "a", "a.b", "f(1)", "[x for x in y]", "${var.x}", "[{'enabled': True}]", "{'a': [1, (2, 3), {'b': None}]}", "*[1]", "[*[1]]", "{**{}}", "{'a': }", "{'a' 1}", "1 if 1 else 2", "not 1", "'a' + 'b'", "1 == 1", "(1", "\t1", "\f1", "1;", "\\\n1", "[" * 100 + "]" * 100, "[" * 250 + "]" * 250, "\r\n1", "'a\r\nb'", "'''a\r\nb'''", "x'1'", "\u00a01", "1\u00a0"]
rnd = random.Random(3); bits = ["[", "]", "{", "}", "(", ")", ",", ":", "'a'", '"b"', "1", "2.5", "-", "None", "True", " ", "\n", "'k': ", "[1]", "()", "#x\n", "\\\n", "e", "_"]
L += ["".join(rnd.choice(bits) for _ in range(rnd.randint(2, 9))) for _ in range(1500)]
def rv(n):
    k = rnd.randint(0, 9 if n else 6)
    if k == 7: return [rv(n - 1) for _ in range(rnd.randint(0, 3))]
    if k == 8: return {rnd.choice("abc'\"\\\n") * rnd.randint(0, 2): rv(n - 1) for _ in range(rnd.randint(0, 3))}
    if k == 9: return tuple(rv(n - 1) for _ in range(rnd.randint(0, 3)))
    return [None, True, rnd.randint(-10**20, 10**20), rnd.random() * 10 ** rnd.randint(-20, 20), "".join(rnd.choice("ab '\"\\\n\té\x00\x7f") for _ in range(4)), -3, ""][k]
L += [repr(rv(3)) for _ in range(300)]
seen = set()
for t in L:
    if t not in seen: seen.add(t); val("literal_eval", "", t)
