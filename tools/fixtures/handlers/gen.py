"""Random cases. Usage: gen.py seed per_function > cases.jsonl"""
import random, json, sys
seed, per = int(sys.argv[1]), int(sys.argv[2])
R = random.Random(seed)
P = {"provider_detection": {"primary_provider": "aws", "providers": ["aws"]}}
NAMES = ["a", "ab", "main", "private", "public", "karpenter", "my-app", "elb", "this", "db", "web"]
DECOR = ["", "", "", "", "[0]", "[0]~1", "[1]~2", "~1", "~2", "~3", '["az1"]~1', '["az2"]~1', '["k.1"]', '["pub-1"]']
MOD = ["", "", "", "", "module.m.", "module.n.", 'module.m["x.y"].', "module.a.module.b."]
def node(t): return R.choice(MOD) + t + "." + R.choice(NAMES) + R.choice(DECOR)
SUBNET = ["subnet-1", "subnet-2", "subnet-3"]
REF = lambda t: "${%s.%s%s}" % (t, R.choice(NAMES), R.choice([".id", ".name", "[*].id", ".arn"]))
def junk(): return R.choice([None, "", True, False, [], {}, 0, 1, "x"])
def maybe(*good): return junk() if R.random() < .15 else R.choice(good)
def ids():
    k = R.random()
    if k < .5: return R.sample(SUBNET, R.randint(1, 3))
    if k < .65: return REF("aws_subnet")
    if k < .8: return [REF("aws_subnet") for _ in range(R.randint(1, 2))]
    if k < .9: return R.choice(SUBNET)
    return junk()
def tags(): return maybe({"Name": R.choice(["x-pub", "Public", "db"])}, {"tier": R.choice(["pub", "pvt"])},
    {"karpenter.sh/discovery": "c"}, {"eks:nodegroup-name": R.choice(NAMES)}, {}, "eks:nodegroup-name" if R.random() < .1 else {})
def attrs(t):
    a = {}
    def put(k, f, p=.7):
        if R.random() < p: a[k] = f()
    put("count", lambda: maybe(1, 2, 3, "2", "3"), .3)
    put("name", lambda: maybe(*NAMES, "${var.n}"), .5)
    put("tags", tags, .4)
    if t == "aws_subnet":
        put("id", lambda: maybe(*SUBNET)); put("vpc_id", lambda: maybe("vpc-1", "vpc-2"))
        put("availability_zone", lambda: maybe("us-east-1a", "us-east-1b")); put("availability_zone_id", lambda: maybe("use1-az1", "use1-az2"))
        put("region", lambda: maybe("us-east-1", "local")); put("map_public_ip_on_launch", lambda: R.choice([True, False, None]), .3)
        put("cidr", lambda: "10.0.0.0/8", .2)
    if t == "aws_vpc": put("id", lambda: maybe("vpc-1", "vpc-2"))
    if t in ("aws_vpc_endpoint",): put("vpc_endpoint_type", lambda: maybe("Gateway", "Gateway", "Interface")); put("vpc_id", lambda: maybe("vpc-1", "vpc-2"))
    if t in ("aws_instance", "aws_efs_mount_target"): put("subnet_id", lambda: maybe(*SUBNET, REF("aws_subnet")))
    if t in ("aws_eks_node_group", "aws_eks_fargate_profile", "aws_db_subnet_group", "aws_lambda_function", "aws_elasticache_cluster"): put("subnet_ids", ids, .8)
    if t in ("aws_lb", "aws_alb", "aws_ecs_service", "aws_fargate"): put("subnets", ids)
    if t in ("aws_ecs_service", "aws_fargate"):
        put("network_configuration", lambda: maybe([{"subnets": ids()}], "x")); put("desired_count", lambda: maybe(2), .4)
        put("load_balancer", lambda: maybe([{"target_group_arn": R.choice(["arn:tg1", "arn:tg2", True])}], ["x"]))
    if t in ("aws_lb", "aws_alb"):
        put("load_balancer_type", lambda: maybe("application", "network", "gateway", "${var.t}", '"network" ', "other"))
        put("subnet_mapping", lambda: [{"subnet_id": R.choice(SUBNET)}], .2)
    if t == "aws_lb_target_group": put("arn", lambda: maybe("arn:tg1", "arn:tg2"), .9)
    if t.startswith("aws_rds") or t == "aws_db_instance":
        put("multi_az", lambda: maybe(True, "true", False)); put("db_subnet_group_name", lambda: maybe(*NAMES, REF("aws_db_subnet_group")))
    if t == "aws_autoscaling_group": put("vpc_zone_identifier", ids, .9); put("tag", lambda: [{"key": "kubernetes.io/cluster/" + R.choice(NAMES)}], .3)
    if t == "aws_eks_cluster":
        put("compute_config", lambda: maybe([{"enabled": True}], [{"enabled": True, "node_pools": ["system"]}], "[{'enabled': True}]", "[]", "[{'node_pools': ('system',)}]",
            [{"node_pools": ["general"]}], [{"node_pools": True}], "nonsense(", {"enabled": 1}), .5)
    if t == "aws_eks_node_group": put("cluster_name", lambda: maybe(*NAMES, REF("aws_eks_cluster"))); put("desired_size", lambda: maybe(2, "3"))
    if t == "aws_nat_gateway":
        put("availability_mode", lambda: maybe("regional", "regional", "zonal"), .9)
        put("regional_nat_gateway_address", lambda: maybe([{"availability_zone_id": R.choice(["use1-az1", "use1-az2", "x"])} for _ in range(R.randint(1, 3))], ["x", {}]), .9)
    if t == "aws_route_table": put("id", lambda: maybe("rt-1", "rt-2")); put("route", lambda: maybe([{"cidr_block": R.choice(["0.0.0.0/0", ""]), "destination_cidr_block": "0.0.0.0/0", "gateway_id": maybe("igw-1", "nat-1")}], ["x"]))
    if t == "aws_route": put("route_table_id", lambda: maybe("rt-1", "rt-2")); put("destination_cidr_block", lambda: "0.0.0.0/0"); put("gateway_id", lambda: maybe("igw-1"))
    if t == "aws_route_table_association": put("route_table_id", lambda: R.choice(["rt-1", "rt-2", True])); put("subnet_id", lambda: R.choice(SUBNET + [True]))
    if t == "helm_release": put("chart", lambda: R.choice(["karpenter", "Karpenter", "nginx", "", True] if R.random() < .5 else ["karpenter"]), .9)
    if t == "aws_lambda_function": put("function_name", lambda: maybe("fn-a", "fn-b"), .9)
    if t == "aws_bedrockagentcore_gateway_target":
        put("lambda_arn", lambda: "arn:aws:lambda:eu-west-1:1:function:" + R.choice(["fn-a", "fn-b", "nope"]), .5)
        put("target_configuration", lambda: maybe([{"mcp": [{"mcp_server": [{"endpoint": R.choice(["https://Tools.Example.org:8/x", "https://a.on.aws/", "http://${var.h}/", "ftp://u@h"])}]}]}], [], {"endpoint": "no"}), .7)
    if t == "aws_bedrockagentcore_gateway": put("protocol_type", lambda: maybe("MCP", "mcp"), .9)
    if t == "aws_bedrockagentcore_agent_runtime":
        put("protocol", lambda: maybe("MCP", "A2A", "HTTP", "agui"), .4); put("mcp_tool", lambda: True, .2)
        put("protocol_configuration", lambda: maybe([{"server_protocol": R.choice(["MCP", "a2a", None])}], ["x"]), .6)
    if t in ("aws_s3_bucket_notification",):
        put("topic", lambda: maybe([{"arn": "arn:aws:sns:x"}])); put("lambda_function", lambda: maybe("arn:aws:lambda:x"))
    return a
NET = ["aws_vpc", "aws_subnet", "aws_subnet", "aws_subnet", "aws_az"]
def tfdata(types, n=(5, 14)):
    nodes = []
    for _ in range(R.randint(*n)):
        x = node(R.choice(types))
        if x not in nodes: nodes.append(x)
    # Siblings, as count and for_each make them
    if R.random() < .6:
        t = R.choice(types); b = R.choice(MOD) + t + "." + R.choice(NAMES)
        s = R.choice([["[0]~1", "[1]~2"], ['["az1"]~1', '["az2"]~1'], ["~1", "~2", "~3"], ["_1", "_2"], ["[0]", "[1]"]])
        nodes += [b + d for d in s if b + d not in nodes]
    R.shuffle(nodes)
    g = {}
    typ = lambda x: next((p for p in reversed(x.replace('"x.y"', '').split(".")) if p.startswith(("aws_", "tv_", "helm_"))), "")
    for x in nodes:
        k = R.choice([0, 1, 1, 2, 3, 4]) if typ(x) in ("aws_vpc", "aws_subnet", "aws_az", "aws_security_group") else R.choice([0, 0, 1, 1, 2, 3])
        l = [R.choice(nodes) for _ in range(k)]
        if R.random() < .85: l = [y for i, y in enumerate(l) if y != x and y not in l[:i]]
        if R.random() < .06: l.append(node(R.choice(types)))
        g[x] = l
    hcl, plan = {}, {}
    for x in nodes:
        a = attrs(typ(x))
        if R.random() < .93: hcl[x] = a
        r = R.random()
        if r < .4: plan[x] = attrs(typ(x))
        elif r < .8: plan[x] = dict(a)
    for _ in range(R.randint(0, 2)):
        t = R.choice(types); hcl[node(t)] = attrs(t)
    d = {**P, "graphdict": g, "meta_data": hcl, "original_metadata": plan,
         "node_list": list(nodes), "hidden": R.sample(types, 1) if R.random() < .5 else [], "annotations": {},
         "original_graphdict": {x: [y for y in R.sample(nodes, min(2, len(nodes)))] for x in nodes}}
    if R.random() < .1: del d["original_metadata"]
    if R.random() < .1: d["annotations"] = {"update": {R.choice(nodes): {"label": "mine"}}}
    return d
def boost(name, d):
    """Adds the structure a function looks for, which chance rarely makes."""
    g, m, o = d["graphdict"], d["meta_data"], d.setdefault("original_metadata", {})
    pick = lambda *x: R.choice(x)
    view = lambda: R.choice([m, m, o])
    def add(n, links=(), **meta):
        g.setdefault(n, []); g[n] += [l for l in links if l not in g[n]]
        if meta or R.random() < .9: m.setdefault(n, {}); (view() if meta else m).setdefault(n, {}).update(meta)
        if n not in d["node_list"]: d["node_list"].append(n)
        return n
    subnets = [add(s) for s in R.sample(["aws_subnet.private_a", "aws_subnet.private_b", "module.m.aws_subnet.public[0]~1", "module.m.aws_subnet.public[1]~2", 'aws_subnet.k["x"]~1', 'aws_subnet.k["y"]~1', 'aws_subnet.k["pub"]~1'], R.randint(2, 5))]
    if B():
        for i, s in enumerate(subnets): add(s, id=f"subnet-{i+1}", availability_zone_id=pick("use1-az1", "use1-az2"), vpc_id="vpc-1")
    holds = lambda n, k=2: [g[s].append(n) for s in R.sample(subnets, min(k, len(subnets))) if n not in g[s]]
    if "eks" in name or name == "helm_release_handler":
        c = add(pick("aws_eks_cluster.main", 'module.m.aws_eks_cluster.this[0]')); holds(c, R.randint(1, 4))
        if name == "expand_eks_auto_mode_clusters" or R.random() < .3: m.setdefault(c, {})["compute_config"] = pick([{"enabled": True}], "[{'node_pools': ['system']}]", "{'enabled': True}")
        for t in ("aws_eks_node_group", "aws_eks_fargate_profile", "aws_autoscaling_group"):
            if R.random() < .5: n = add(f"{t}.w", subnet_ids=pick(["subnet-1", "subnet-2"], ["${aws_subnet.private_a.id}", "${aws_subnet.k.id}"], True, ["subnet-3"]), cluster_name=pick("main", "x", True)); add(c, [n] if B() else []); holds(n)
        if B(): add("aws_account.eks_control_plane_main", [c])
        if B(): add("aws_iam_role.r", [c])
        if B(): add("aws_iam_role.karpenter", ["aws_iam_instance_profile.karpenter"]); add("aws_sqs_queue.Karpenter"); d["original_graphdict"]["aws_cloudwatch_event_target.t"] = ["aws_sqs_queue.Karpenter"]
        if name == "helm_release_handler" and B(): add("helm_release.karpenter", chart="karpenter"); m["helm_release.karpenter"] = {"chart": "karpenter"}
    if name in ("place_databases", "match_resources"):
        db = add(pick("aws_db_instance.x", "aws_rds_aurora_mysql.x", "module.m.aws_rds_postgres.x"), multi_az=pick(True, False, "true"))
        if R.random() < .7: add("aws_db_subnet_group.g", [db] if B() else [], name="grp", subnet_ids=pick(["subnet-1", "subnet-2"], ["subnet-2"], "${aws_subnet.k[*].id}", "${[aws_subnet.private_a.id, aws_subnet.private_b.id]}"))
        m.setdefault(db, {})["db_subnet_group_name"] = pick("grp", "${aws_db_subnet_group.g.name}", "${aws_db_subnet_group.h.name}", True)
        holds(db, 1); add("aws_vpc.v", [pick("aws_az.z", subnets[0])]); add("aws_az.z", subnets); add("aws_ecs_service.s", [db])
    if name in ("place_regional_nat_gateways", "match_resources"):
        n = add("aws_nat_gateway.r"); view().setdefault(n, {}).update(availability_mode="regional", regional_nat_gateway_address=[{"availability_zone_id": z} for z in R.sample(["use1-az1", "use1-az2", "use1-az3"], R.randint(1, 3))])
        if n in o and n in m: m[n].pop("availability_mode", None); m[n].update(o[n])
        add("aws_eip.e", [n]); holds(n, 1)
        if B(): add("aws_route_table.pub", id="rt-9", route=[{"cidr_block": "0.0.0.0/0", "gateway_id": "igw-1"}]); add("aws_route_table_association.a", route_table_id="rt-9", subnet_id="subnet-1")
        for s in subnets:
            if B(): add(s, map_public_ip_on_launch=True)
    if name in ("link_lb_to_ecs_services", "match_resources"):
        tg = add("aws_lb_target_group.tg", arn="arn:tg9"); s = add("aws_ecs_service.svc", load_balancer=[{"target_group_arn": "arn:tg9"}])
        for i in range(1, R.randint(1, 4)):
            for t in R.sample(["aws_alb.elb", "aws_fargate.svc", "aws_lb.elb"], 2): holds(add(f"{t}~{i}", [tg] if B() else []), 1)
    if name == "match_sg_to_subnets" or name == "_spread_copies_over_keyed_subnets" or name == "match_resources":
        for i in (1, 2, 3):
            for t in ("aws_security_group.app", "aws_instance.w"):
                if R.random() < .8: holds(add(f"{t}~{i}"), pick(1, 2, 3))
    if name == "aws_handle_autoscaling":
        s = add("aws_ecs_service.svc"); add("aws_appautoscaling_target.t", [s, "aws_appautoscaling_policy.p"]); holds(s, 2); holds("aws_appautoscaling_policy.p", 1)
        for x in subnets:
            if R.random() < .8: m.setdefault(x, {})["count"] = pick(2, "3", 2.5, True, [1])
    if name in ("link_ec2_to_iam_roles", "match_resources"): add("aws_iam_role.q", ["aws_iam_instance_profile.q"]); add("aws_iam_instance_profile.q", ["aws_instance.q"])
    if name == "place_resources_in_subnets" or name == "match_resources":
        l = add(pick("aws_lb.elb", "aws_alb.elb"), subnets=R.sample(["subnet-1", "subnet-2", "subnet-3"], 2)); add("aws_cloudfront_distribution.c", [l]); add("aws_vpc.v", id="vpc-1"); add("aws_az.z", subnets)
    if name in ("redirect_to_security_group",): add("aws_db_subnet_group.g", ["aws_db_instance.x"]); add("aws_security_group.s", ["aws_db_instance.x"]); add("aws_vpc.v", ["aws_db_subnet_group.g"])
def out(kind, name, **kw): print(json.dumps({"kind": kind, "name": name, **kw}, ensure_ascii=False, separators=(",", ":")))

SG = NET + ["aws_security_group"] * 4 + ["aws_security_group_rule", "aws_instance", "aws_instance", "aws_lambda_function"]
EKS = NET + ["aws_eks_cluster"] * 2 + ["aws_eks_node_group", "aws_eks_fargate_profile", "aws_autoscaling_group", "aws_launch_template", "aws_instance", "aws_iam_role", "aws_iam_instance_profile", "aws_sqs_queue", "aws_cloudwatch_event_target"]
KARP = NET + ["aws_eks_cluster", "aws_iam_role", "aws_iam_instance_profile", "aws_sqs_queue", "aws_cloudwatch_event_target"]
DBS = NET + ["aws_db_subnet_group", "aws_db_subnet_group", "aws_db_instance", "aws_rds_aurora", "aws_rds_postgres", "aws_rds_cluster_parameter_group", "aws_ecs_service"]
LB = ["aws_lb", "aws_lb", "aws_lb", "aws_vpc", "aws_subnet", "aws_security_group", "aws_ecs_service", "aws_fargate", "aws_lb_target_group", "aws_instance", "aws_cloudfront_distribution", "aws_acm_certificate"]
LBE = ["aws_lb", "aws_alb", "aws_subnet", "aws_subnet", "aws_subnet", "aws_ecs_service", "aws_fargate", "aws_ecs_cluster", "aws_lb_target_group", "aws_lb_target_group"]
PLACE = NET + ["aws_lb", "aws_alb", "aws_instance", "aws_ecs_service", "aws_fargate", "aws_db_subnet_group", "aws_db_instance", "aws_rds_postgres", "tv_blank", "aws_group", "aws_lambda_function"]
NAT = ["aws_vpc", "aws_subnet", "aws_subnet", "aws_subnet", "aws_nat_gateway", "aws_nat_gateway", "aws_route_table", "aws_route", "aws_route_table_association", "aws_eip"]
AC = ["aws_bedrockagentcore_gateway", "aws_bedrockagentcore_gateway_target", "aws_bedrockagentcore_gateway_target", "aws_bedrockagentcore_agent_runtime", "aws_lambda_function", "aws_vpc"]
STEPS = [("step", "handle_special_cases", ["aws_sqs_queue", "aws_sqs_queue", "aws_sqs_queue_policy", "aws_sqs_queue_policy", "aws_sns_topic", "aws_lambda_function"]),
 ("step", "aws_handle_autoscaling", NET + ["aws_appautoscaling_target"] * 2 + ["aws_appautoscaling_policy", "aws_ecs_service", "aws_fargate"]),
 ("step", "aws_handle_efs", ["aws_efs_file_system", "aws_efs_file_system", "aws_efs_mount_target", "aws_efs_mount_target", "aws_ecs_service", "aws_subnet", "aws_lb", "aws_cloudwatch_log_group"]),
 *[("step", f, SG) for f in ("handle_indirect_sg_rules", "handle_sg_relationships", "duplicate_sg_connections", "aws_handle_sg")],
 ("step", "aws_handle_lb", LB), ("step", "aws_handle_agentcore_labels", AC), ("step", "aws_handle_agentcore_gateway_targets", AC),
 ("step", "expand_autoscaling_groups_to_subnets", NET + ["aws_autoscaling_group", "aws_autoscaling_group", "aws_launch_template", "aws_autoscaling_policy", "aws_ecs_cluster", "aws_iam_instance_profile"]),
 *[("step", f, EKS) for f in ("aws_handle_eks", "expand_eks_auto_mode_clusters", "handle_eks_cluster_grouping", "link_eks_control_plane_to_nodes", "match_node_groups_to_subnets", "link_node_groups_to_worker_nodes", "match_fargate_profiles_to_subnets")],
 ("step", "handle_eks_cluster_grouping", KARP), ("step", "aws_handle_eks", KARP),
 ("step", "helm_release_handler", EKS + ["helm_release"] * 4),
 ("step", "match_resources", PLACE + ["aws_nat_gateway", "aws_security_group", "aws_vpc_endpoint", "aws_ecr_repository", "aws_iam_role", "aws_iam_instance_profile", "aws_lb_target_group"]),
 ("step", "place_databases", DBS), ("step", "place_gateway_endpoints", ["aws_vpc", "aws_vpc", "aws_subnet", "aws_vpc_endpoint", "aws_vpc_endpoint"]), ("step", "place_resources_in_subnets", PLACE),
 ("none", "place_regional_nat_gateways", NAT), ("none", "link_lb_to_ecs_services", LBE),
 ("none", "_dedupe_placeholder_nodes", ["aws_ecr_repository", "aws_ecr_repository", "aws_ecs_service", "aws_lambda_function"]),
 ("graph", "match_sg_to_subnets", ["aws_subnet", "aws_subnet", "aws_security_group"]), ("graph", "link_ec2_to_iam_roles", ["aws_iam_role", "aws_iam_instance_profile", "aws_instance", "aws_iam_role_policy"]),
 ("graph", "link_sqs_queue_policy", ["aws_sqs_queue", "aws_sqs_queue_policy", "aws_sns_topic"]),
 ("graph", "_remove_consolidated_subnet_refs", NET), ("graph", "_fill_empty_groups_with_space", NET + ["tv_blank"]),
 ("graphnone", "_remove_redundant_blanks", NET + ["tv_blank"] * 3), ("graphnone", "_spread_copies_over_keyed_subnets", ["aws_subnet"] * 3 + ["aws_instance", "aws_security_group"])]
def regional():
    names = R.sample(NAMES, R.randint(2, 5)); d = tfdata(["aws_vpc", "aws_s3_bucket", "aws_s3_bucket_versioning"], (3, 9))
    for n in names:
        for t in ("aws_vpc", "aws_s3_bucket", "aws_s3_bucket_versioning"):
            if R.random() < .8: d["graphdict"].setdefault(f"{t}.{n}", [])
    al = lambda: R.choice([{}, {"provider": "${aws.w}"}, {"provider": "${aws.e}"}, {"provider": "aws.e"}, {"provider": "aws"}, {"provider": "${aws.nope}"}])
    b = lambda s: R.choice(["${aws_s3_bucket.%s.%s}", "${aws_s3_bucket.%s.%s}", "%s-%s"]) % (R.choice(names), s)
    d["all_provider"] = {"p.tf": [{"aws": {"region": R.choice(["us-east-1", "${var.r}"])}}, {"aws": {"alias": "w", "region": "us-west-2"}}, {"google": {"region": "x"}}, {"aws": {"alias": "e", "region": R.choice(["eu-west-1", "us-west-2", True])}}]}
    d["all_resource"] = {"m.tf": [{t: {n: al()}} for n in names for t in ("aws_vpc", "aws_s3_bucket")] + [{"aws_s3_bucket_replication_configuration": {"r": {"bucket": b(R.choice(["id", "bucket", "arn"])), "rule": R.choice([[], [{"destination": [{"bucket": b("arn")}]}], [{"destination": [{"bucket": b("arn")}]}], [{"destination": []}], ["x"], "x"])}}}]}
    if R.random() < .1: del d["all_provider"]
    return d
ANY = ["aws_vpc", "aws_subnet", "aws_subnet", "aws_az", "aws_group", "aws_security_group", "aws_instance", "aws_lambda_function", "aws_iam_role", "aws_ecr_repository", "aws_sns_topic", "aws_eks_node_group", "tv_aws_users", "aws_cloudfront_distribution"]
B = lambda: R.random() < .5
def pat(): t = R.choice(ANY); return R.choice([t, t, t + ".", t[:7], "aws_"] if R.random() < .3 else [t])
def params(op):
    p = {}
    def opt(k, f):
        if B(): p[k] = f()
    if op == "expand_to_numbered_instances":
        p["resource_pattern"] = R.choice(["aws_eks_node_group", "aws_lambda_function"]); opt("subnet_key", lambda: "subnet_ids"); opt("skip_if_numbered", B); opt("inherit_connections", B); opt("parent_pattern", lambda: R.choice(["aws_subnet", "aws_vpc"]))
    elif op == "expand_shared_children": p.update(parent_pattern=R.choice(["aws_subnet.", "aws_vpc", pat()]), child_pattern=pat()); opt("skip_if_numbered", B)
    elif op == "create_group_node": p.update(group_name=R.choice(["aws_group.a", "aws_group.new"]), children=[node(R.choice(ANY)) for _ in range(3)]); opt("metadata", lambda: None)
    elif op == "move_to_parent": p.update(resource_pattern=pat(), from_parent_pattern=pat(), to_parent_pattern=pat())
    elif op == "move_into_group": p.update(resource_pattern=R.choice([pat(), [pat(), pat()]]), group_name=R.choice(["tv_aws_onprem.dc", "aws_group.a"])); opt("detach_incoming", B); opt("skip_hidden", B)
    elif op == "delete_nodes": p["resource_pattern"] = pat(); opt("remove_from_parents", B)
    elif op == "move_to_vpc_parent": p["resource_pattern"] = pat(); opt("container_pattern", lambda: "aws_subnet"); opt("parent_pattern", lambda: R.choice(["aws_vpc", "aws_az"])); opt("through_pattern", lambda: R.choice(["", "aws_az"]))
    elif op == "redirect_to_security_group": p["resource_pattern"] = pat()
    elif op == "group_shared_services": p["service_patterns"] = [pat(), pat()]; opt("group_name", lambda: R.choice(["aws_group.a", "aws_group.iam"])); opt("always_include", lambda: R.choice(["", "aws_x.y"])); opt("skip_contained", B); opt("minimum", lambda: R.randint(1, 4))
    elif op == "auto_group_by_type": p["resource_types"] = R.sample(ANY, 2); opt("threshold", lambda: R.randint(1, 3)); opt("any_type_minimum", lambda: R.randint(0, 3)); opt("group_prefix", lambda: "tv_box")
    elif op in ("link_via_shared_child", "link_via_common_connection", "bidirectional_link"):
        p.update(source_pattern=pat(), target_pattern=pat()); opt({"link_via_shared_child": "remove_intermediate", "link_via_common_connection": "remove_shared_connection", "bidirectional_link": "cleanup_reverse"}[op], B)
    elif op == "link_by_metadata_pattern": p.update(source_pattern=pat(), target_resource=R.choice(["aws_sns_topic", "aws_instance.a"]), metadata_key=R.choice(["name", "tags", "id", "nope"]), metadata_value_pattern=R.choice(["a", "None", "True", "", "Name"]))
    elif op == "create_transitive_links": p.update(source_pattern=pat(), intermediate_pattern=pat(), target_pattern=pat()); opt("remove_intermediate", B)
    elif op == "link_peers_via_intermediary": p.update(intermediary_pattern=pat(), source_pattern=pat(), target_pattern=pat()); opt("remove_intermediary", B)
    elif op == "insert_intermediate_node":
        p.update(parent_pattern=R.choice(["aws_vpc", pat()]), child_pattern=R.choice(["aws_subnet", pat()]), intermediate_node_generator="generate_az_node_name"); opt("create_if_missing", lambda: R.random() < .8); opt("one_per_parent", lambda: R.random() < .8)
        opt("plan_metadata_keys", lambda: R.choice([None, ["availability_zone", "availability_zone_id", "region"]]))
    return p
OPS = "expand_to_numbered_instances expand_shared_children create_group_node move_to_parent move_into_group delete_nodes move_to_vpc_parent redirect_to_security_group group_shared_services auto_group_by_type link_via_shared_child link_via_common_connection link_by_metadata_pattern create_transitive_links link_peers_via_intermediary insert_intermediate_node bidirectional_link".split()
for i in range(per):
    for kind, name, types in STEPS:
        d = tfdata(types)
        if R.random() < .7: boost(name, d)
        out(kind, name, input=d)
    for name in ("aws_handle_vpc_region_grouping", "aws_handle_s3_cross_region_grouping"): out("step", name, input=regional())
    for op in OPS:
        types = R.sample(ANY, 5) + (["aws_vpc", "aws_subnet", "aws_subnet", "aws_az"] if op in ("insert_intermediate_node", "move_to_vpc_parent", "expand_to_numbered_instances") else [])
        p = params(op)
        for k, v in p.items():
            if k.endswith("pattern") and isinstance(v, str) and v.startswith("aws_") and k != "metadata_value_pattern":
                t = v.rstrip("."); types += [x for x in ANY if x.startswith(t)][:2]
        d = tfdata(types)
        if op == "redirect_to_security_group" and B(): p["resource_pattern"] = "aws_db_subnet_group"; boost(op, d)
        out("transform", op, params=p, input=d)
    ALL = sorted(set(SG + EKS + DBS + LB + LBE + PLACE + NAT + AC + ["helm_release", "aws_efs_mount_target", "aws_efs_file_system", "random_string", "aws_customer_gateway", "aws_secretsmanager_secret", "aws_glue_catalog_table", "aws_appsync_graphql_api", "aws_appsync_resolver", "aws_lambda_event_source_mapping", "aws_sqs_queue", "aws_kinesis_stream", "aws_iam_role_policy_attachment", "aws_iam_policy", "aws_s3_bucket", "aws_s3_bucket_notification", "aws_sns_topic", "aws_elasticache_replication_group", "aws_elasticache_subnet_group", "aws_cognito_user_pool", "aws_bedrockagentcore_workload_identity", "aws_appautoscaling_target", "aws_sagemaker_endpoint", "aws_sagemaker_endpoint_configuration", "aws_api_gateway_rest_api", "aws_api_gateway_integration"]))
    out("handlers", "handle_special_resources", input=tfdata(NET + R.sample(ALL, 9), (8, 20)))
