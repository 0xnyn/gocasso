"""Random cases. Usage: gen.py azure|gcp seed cases_per_function > cases.jsonl"""

import json
import random
import sys

PROVIDER, SEED, PER = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
R = random.Random(SEED)
NAMES = ["a", "ab", "main", "web", "my-app", "fw", "nic"]
DECOR = ["", "", "", "", "[0]", "[0]~1", "[1]~2", "~1", "~2", "~10", '["az1"]~1', '["k.a"]', '["k.a"]~1']
MODULES = ["", "", "", "", "", "module.m.", 'module.m["x.y"].', "module.a.module.b."]
chance = lambda p: R.random() < p
pick = lambda *x: R.choice(x)


def junk(): return pick(None, "", True, False, [], {}, 0, 1, 2.5, "x")
def maybe(*good): return junk() if chance(.12) else R.choice(good)
def node(t): return R.choice(MODULES) + t + "." + R.choice(NAMES) + R.choice(DECOR)
def kind(x): return next((p for p in reversed(x.replace('"x.y"', "").split(".")) if p.startswith(("azure", "google_", "tv_"))), "")
def emit(kind, name, **kw): print(json.dumps({"kind": kind, "name": name, **kw}, ensure_ascii=False))


def ref(nodes, t, *attributes):
    """An expression for one of the nodes of a type, or for a made-up one."""
    known = [n for n in nodes if kind(n) == t]
    n = R.choice(known).split("~")[0] if known and chance(.8) else f"{t}.{R.choice(NAMES)}"
    if chance(.4) and "[" in n.split(".")[-1]: n = n[: n.rindex("[")]
    return "${%s.%s}" % (n, R.choice(attributes or ("id",)))


def attributes(x, nodes):
    t, a = kind(x), {}
    r = lambda *t: ref(nodes, R.choice(t))
    def put(k, f, p=.75):
        if chance(p): a[k] = f()
    put("name", lambda: maybe("vnet-prod", "nic-a", "sub-1", *NAMES, "${var.n}"), .5)
    put("count", lambda: maybe(1, 2, "3"), .2)
    if t == "azurerm_subnet": put("virtual_network_name", lambda: maybe(r("azurerm_virtual_network"), r("azurerm_virtual_network"), "vnet-prod"), .9)
    if "virtual_machine" in t:
        put("network_interface_ids", lambda: maybe([r("azurerm_network_interface") for _ in range(R.randint(1, 3))], r("azurerm_network_interface"), ["/subscriptions/1/nic-a"]), .9)
        put("zone", lambda: maybe("1", "2", '"3"', "${tostring(count.index + 1)}", "${count.index + 1}", "${(count.index % 3) + 1}", "${element(var.z, count.index)}"))
    if "scale_set" in t or "node_pool" in t: put("zones", lambda: maybe(["1", "2", "3"], ["1"], [1, 2], "['1', '2']", "('1',)", "oops("), .9)
    if t in GRANTS:
        for k in ("principal_id", "member_object_id", "principal_object_id"): put(k, lambda: maybe(r(*PRINCIPALS)), .4)
        for k in ("scope", "group_object_id", "resource_object_id", "role_id"): put(k, lambda: maybe(r(*SCOPES)), .4)
        put("role_definition_name", lambda: maybe("Reader", "AcrPull"), .4)
        put("role_definition_id", lambda: r("azurerm_role_definition"), .4)
    if t.startswith("google_"):
        put("region", lambda: maybe("us-east1", "us-east1", "europe-west1", "${var.region}"), .6)
        put("location", lambda: maybe("us-east1", "us-east1-b"), .4)
        put("zone", lambda: maybe("us-east1-b", "us-east1-b", "us-east1-c", "us-east1"), .8)
        put("target_size", lambda: maybe(1, 2, "3"), .8)
        put("base_instance_name", lambda: maybe("web", "app-1"), .6)
    return a


GRANTS = ["azurerm_role_assignment", "azuread_group_member", "azuread_app_role_assignment", "azuread_directory_role_assignment"]
PRINCIPALS = ["azurerm_user_assigned_identity", "azuread_service_principal", "azuread_user", "azurerm_kubernetes_cluster"]
SCOPES = ["azurerm_key_vault", "azurerm_storage_account", "azuread_group", "azurerm_resource_group"]


def tfdata(types, size=(5, 14), broken=True):
    nodes = []
    for _ in range(R.randint(*size)):
        x = node(R.choice(types))
        if x not in nodes: nodes.append(x)
    for _ in range(pick(0, 1, 1, 2)):  # siblings, as count and for_each make them
        base = R.choice(MODULES) + R.choice(types) + "." + R.choice(NAMES)
        nodes += [base + d for d in pick(["[0]~1", "[1]~2"], ["~1", "~2", "~3"], ["", "~1", "~2"], ['["az1"]~1', '["az2"]~1']) if base + d not in nodes]
    R.shuffle(nodes)
    boxes = ("network", "subnet", "group", "tv_")
    graph = {}
    for x in nodes:
        links = [R.choice(nodes) for _ in range(pick(1, 2, 3, 4, 6) if any(b in kind(x) for b in boxes) else pick(0, 0, 1, 2, 3))]
        if chance(.85): links = [y for i, y in enumerate(links) if y != x and y not in links[:i]]
        if chance(.06): links.append(node(R.choice(types)))
        graph[x] = links
    hcl, plan, blocks = {}, {}, []
    for x in nodes:
        a = attributes(x, nodes)
        if chance(.93): hcl[x] = a
        if chance(.7): plan[x] = pick(attributes(x, nodes), dict(a), {k: True for k in a})
        name = x.split("~")[0].split(".")[-1].split("[")[0] if "k.a" not in x else x.split(".")[-2].split("[")[0]
        body = attributes(x, nodes)
        if chance(.8) and ("scale_set" in x or "node_pool" in x):
            s = ref(nodes, "azurerm_subnet")
            body.update(pick({"vnet_subnet_id": s}, {"network_interface": maybe([{"ip_configuration": maybe([{"subnet_id": s}])}])}))
        if chance(.8): blocks.append({kind(x): {name: body}})
    files = {"a.tf": blocks[::2], "b.tf": blocks[1::2]}
    d = {"provider_detection": {"primary_provider": PROVIDER, "providers": [PROVIDER]}, "graphdict": graph, "meta_data": hcl, "original_metadata": plan,
         "node_list": list(nodes), "hidden": R.sample(types, 1) if chance(.3) else [], "annotations": {}, "all_resource": files,
         "original_graphdict": {x: list(l) if chance(.7) else R.sample(nodes, min(2, len(nodes))) for x, l in graph.items()}}
    for key in ("original_metadata", "all_resource", "original_graphdict"):
        if chance(.05): del d[key]
    if broken and chance(.08): hcl[R.choice(nodes)] = junk()
    if chance(.1): d["annotations"] = {"update": {R.choice(nodes): {"label": "mine"}}}
    return d


def boost(name, d):
    """Adds the structure a function looks for, which chance rarely makes."""
    g, m, o = d["graphdict"], d["meta_data"], d.setdefault("original_metadata", {})
    blocks = d.setdefault("all_resource", {}).setdefault("a.tf", [])
    def add(n, links=(), meta=None):
        g.setdefault(n, [])
        g[n] += [l for l in links if l not in g[n]]
        if meta: pick(m, m, o)[n] = meta
        if n not in d["node_list"]: d["node_list"].append(n)
        return n
    if name in ("create_vm_zone_containers", "match_resources", "place_vms_in_subnets"):
        subnets = [add(f"azurerm_subnet.s{i}") for i in range(R.randint(1, 3))]
        add("azurerm_virtual_network.net", R.sample(subnets, R.randint(1, len(subnets))))
        base = pick("azurerm_linux_virtual_machine.vm", "module.m.azurerm_windows_virtual_machine.vm", "azurerm_virtual_machine.vm")
        for i in range(R.randint(1, 4)):
            nic = add(f"azurerm_network_interface.n[{i}]~{i + 1}")
            g[R.choice(subnets)].append(nic)
            vm = add(f"{base}{pick('', f'[{i}]')}~{i + 1}")
            m[vm] = {"zone": pick("1", "${count.index + 1}", "${tostring(count.index + 1)}", "${ count.index }", "${count.index // 2 + 1}", True),
                     "network_interface_ids": ["${%s.id}" % nic.split("~")[0]] + pick([], ["${azurerm_network_interface.n[0].id}"])}
            if chance(.6): g[R.choice(subnets)].append(vm)
        if chance(.4): g[subnets[0]].append(add("azurerm_network_interface.n"))
    if name in ("create_zone_containers", "match_resources"):
        t = pick("azurerm_linux_virtual_machine_scale_set", "azurerm_virtual_machine_scale_set", "azurerm_kubernetes_cluster_node_pool")
        subnet, base = add(pick("azurerm_subnet.s0", "azurerm_subnet.app[0]")), f"{t}.set"
        copies = [add(f"{base}~{i + 1}") for i in range(pick(1, 2, 3, 11))]
        g[subnet] += [c for c in copies if chance(.8)]
        if chance(.8): add(base, R.sample(d["node_list"], 2)); g[R.choice(list(g))].append(base)
        pick(m, m, o)[pick(base, base, base, copies[0])] = {"zones": pick(["1", "2", "3"], ["1", "2"], "['2', '3']", [1, True], ["1", "1"])}
        s = pick("${%s.id}" % subnet, "${azurerm_subnet.app.id}", "${module.m.subnet_id}")
        blocks.insert(0, {t: {"set": {"vnet_subnet_id": s} if "node_pool" in t and chance(.8) else {"network_interface": [{"ip_configuration": [{"subnet_id": s}]}]}}})
    if name in ("azure_handle_permission_links", "handlers"):
        for i, t in enumerate(R.sample(GRANTS, 2) if PROVIDER == "azure" else ()):
            p, s = add(f"{R.choice(PRINCIPALS)}.p{i}"), add(f"{R.choice(SCOPES)}.s{i}")
            add(f"{t}.g{i}", meta={"role_definition_name": pick("Reader", "", True)})
            blocks.append({t: {f"g{i}": {**{k: "${%s.object_id}" % p for k in ("principal_id", "member_object_id", "principal_object_id")}, **{k: "${%s.id}" % s for k in ("scope", "group_object_id", "resource_object_id", "role_id")}}}})
    if name in ("gcp_link_igms_to_subnet_zones", "handlers") and PROVIDER == "gcp":
        original = d.setdefault("original_graphdict", {})
        for i in range(R.randint(1, 3)):
            t, s = add(f"google_compute_instance_template.t{i}"), add(f"{R.choice(MODULES)}google_compute_subnetwork.s{pick(0, i)}")
            original.setdefault(s, []).append(t)
            if chance(.5): g[s].append(t)
            igm = add(f"google_compute_instance_group_manager.g{i}", [t])
            o[igm] = {"zone": pick("us-east1-b", "us-east1-b", "us-east1-c", True), "target_size": pick(1, 2, "2", True, None), **pick({}, {"base_instance_name": pick("web", f"w{i}")})}
            if chance(.3): g[s].append(add("tv_gcp_zone." + pick("us_east1_b", "us_east1_b~2", "us_east1_c")))


AZ = ["azurerm_virtual_network", "azurerm_subnet", "azurerm_subnet"]
AZVM = AZ + ["azurerm_network_interface"] * 2 + ["azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine", "azurerm_virtual_machine", "azurerm_linux_virtual_machine_scale_set", "azurerm_virtual_machine_appliance", "azurerm_network_interface_security_group_association"]
AZSS = AZ + ["azurerm_linux_virtual_machine_scale_set", "azurerm_windows_virtual_machine_scale_set", "azurerm_virtual_machine_scale_set", "azurerm_kubernetes_cluster_node_pool", "azurerm_lb"]
AZID = GRANTS + PRINCIPALS + SCOPES + ["azurerm_role_definition"]
AZALL = sorted(set(AZVM + AZSS + AZID + ["azurerm_network_security_group", "azurerm_subnet_network_security_group_association", "azurerm_lb_backend_address_pool", "azurerm_lb_probe", "azurerm_lb_rule", "azurerm_network_interface_backend_address_pool_association",
    "azurerm_application_gateway", "azurerm_virtual_network_gateway", "azurerm_virtual_network_gateway_connection", "azurerm_virtual_network_peering", "azurerm_local_network_gateway", "azurerm_route_table", "azurerm_subnet_route_table_association", "azurerm_group",
    "azurerm_monitor_action_group", "azurerm_container_registry", "azurerm_log_analytics_workspace", "azuread_application", "tv_azure_entra", "tv_azure_onprem", "tv_azurerm_zone"]))
GC = ["google_compute_network", "google_compute_subnetwork", "google_compute_subnetwork", "google_compute_instance"]
GCIG = GC + ["google_compute_instance_template", "google_compute_instance_template", "google_compute_instance_group_manager", "google_compute_instance_group_manager", "google_compute_region_instance_group_manager", "tv_gcp_zone", "tv_gcp_region"]
GCALL = sorted(set(GCIG + ["google_compute_route", "google_container_cluster", "google_container_node_pool", "google_project", "google_compute_global_forwarding_rule", "google_compute_target_http_proxy", "google_compute_target_https_proxy", "google_compute_url_map",
    "google_compute_backend_service", "google_compute_health_check", "google_compute_global_address", "google_compute_target_pool", "google_compute_http_health_check", "google_compute_region_backend_service", "google_project_iam_member", "google_compute_firewall",
    "google_storage_bucket", "google_sql_database_instance", "tv_gcp_load_balancer", "tv_gcp_users"]))
STEPS = {
    "azure": {"handle_special_cases": AZID, "azure_handle_vnet": AZ + ["azurerm_virtual_network_gateway", "azurerm_virtual_network_peering", "azurerm_resource_group", "azurerm_subnet_route_table_association"],
              "azure_handle_nsg": ["azurerm_subnet", "azurerm_network_security_group", "azurerm_network_security_group", "azurerm_network_interface"], "place_vms_in_subnets": AZVM, "create_vm_zone_containers": AZVM,
              "create_zone_containers": AZSS, "match_resources": AZVM + AZSS, "azure_handle_permission_links": AZID},
    "gcp": {"handle_special_cases": GCALL + ["google_project_iam_member"] * 9, "match_resources": GCALL, "gcp_link_igms_to_subnet_zones": GCIG},
}[PROVIDER]
ANY = {"azure": AZALL, "gcp": GCALL}[PROVIDER]
BOX = {"azure": ["azurerm_virtual_network", "azurerm_subnet", "azurerm_resource_group"], "gcp": ["google_compute_network", "google_compute_subnetwork", "tv_gcp_region"]}[PROVIDER]
GROUPS = {"azure": ["azurerm_group.shared_services", "tv_azure_entra.tenant", "azurerm_group.a"], "gcp": ["tv_gcp_logical_group.x", "tv_gcp_load_balancer.http_load_balancer", "tv_gcp_region.a"]}[PROVIDER]
GENERATORS = ["generate_region_node_name", "generate_zone_node_name"]


def params(op):
    p = {}
    B = lambda: chance(.5)
    def pattern():
        t = R.choice(ANY)
        return pick(t, t + ".", t[:9]) if chance(.4) else t
    def opt(k, f):
        if B(): p[k] = f()
    if op == "expand_to_numbered_instances":
        p["resource_pattern"] = pattern(); opt("subnet_key", lambda: pick("subnet_ids", "name")); opt("skip_if_numbered", B); opt("inherit_connections", B); opt("parent_pattern", lambda: R.choice(BOX))
    elif op == "expand_shared_children": p.update(parent_pattern=pick(*BOX, pattern()), child_pattern=pattern()); opt("skip_if_numbered", B)
    elif op == "create_group_node": p.update(group_name=R.choice(GROUPS), children=[node(R.choice(ANY)) for _ in range(3)])
    elif op == "move_to_parent": p.update(resource_pattern=pattern(), from_parent_pattern=pick(*BOX, pattern()), to_parent_pattern=pick(*BOX, pattern()))
    elif op == "move_into_group": p.update(resource_pattern=pick(pattern(), [pattern(), pattern()]), group_name=R.choice(GROUPS)); opt("detach_incoming", B); opt("skip_hidden", B)
    elif op == "delete_nodes": p["resource_pattern"] = pattern(); opt("remove_from_parents", B)
    elif op == "move_to_vpc_parent": p.update(resource_pattern=pattern(), container_pattern=R.choice(BOX), parent_pattern=R.choice(BOX)); opt("through_pattern", lambda: pick("", "tv_gcp_zone.", R.choice(BOX)))
    elif op == "redirect_to_security_group": p["resource_pattern"] = pattern()
    elif op == "group_shared_services": p["service_patterns"] = [pattern(), pattern()]; opt("group_name", lambda: R.choice(GROUPS)); opt("always_include", lambda: pick("", "azurerm_x.y")); opt("skip_contained", B); opt("minimum", lambda: R.randint(1, 4))
    elif op == "auto_group_by_type": p["resource_types"] = R.sample(ANY, 2); opt("threshold", lambda: R.randint(1, 3)); opt("any_type_minimum", lambda: R.randint(0, 3)); opt("group_prefix", lambda: "tv_box")
    elif op == "link_by_metadata_pattern": p.update(source_pattern=pattern(), target_resource=pick("azurerm_key_vault", GROUPS[0]), metadata_key=pick("name", "zone", "nope"), metadata_value_pattern=pick("a", "None", "1", ""))
    elif op == "create_transitive_links": p.update(source_pattern=pattern(), intermediate_pattern=pattern(), target_pattern=pick("", pattern())); opt("remove_intermediate", B)
    elif op == "link_peers_via_intermediary": p.update(intermediary_pattern=pattern(), source_pattern=pattern(), target_pattern=pattern()); opt("remove_intermediary", B)
    elif op == "insert_intermediate_node":
        p.update(parent_pattern=pick(*BOX, pattern()), child_pattern=pick(*BOX, pattern()), intermediate_node_generator=R.choice(GENERATORS)); opt("create_if_missing", lambda: chance(.8)); opt("one_per_parent", lambda: chance(.8))
        opt("plan_metadata_keys", lambda: pick(None, ["zone"], ["region", "location"]))
    else:
        p.update(source_pattern=pattern(), target_pattern=pattern())
        opt({"link_via_shared_child": "remove_intermediate", "link_via_common_connection": "remove_shared_connection", "bidirectional_link": "cleanup_reverse"}[op], B)
    return p


OPERATIONS = ["expand_to_numbered_instances", "expand_shared_children", "create_group_node", "move_to_parent", "move_into_group", "delete_nodes", "move_to_vpc_parent", "redirect_to_security_group", "group_shared_services", "auto_group_by_type", "link_via_shared_child",
              "link_via_common_connection", "link_by_metadata_pattern", "create_transitive_links", "link_peers_via_intermediary", "insert_intermediate_node", "bidirectional_link"]
for _ in range(PER):
    for name, types in STEPS.items():
        d = tfdata(types, broken=True)
        if chance(.6): boost(name, d)
        emit("step", name, input=d)
    for op in OPERATIONS:
        p = params(op)
        types = BOX + R.sample(ANY, 3)
        for v in p.values():
            for t in v if isinstance(v, list) else [v]:
                if isinstance(t, str) and t.startswith(("azure", "google_", "tv_")): types += [x for x in ANY if x.startswith(t.rstrip("."))][:2]
        emit("transform", op, params=p, input=tfdata(types))
    for _ in range(3):
        d = tfdata(BOX + R.sample(ANY, 9), (8, 20))
        if chance(.4): boost("handlers", d)
        emit("handlers", "handle_special_resources", input=d)
    if PROVIDER == "gcp":
        for name in GENERATORS: emit("value", name, args=["google_compute_instance.a", attributes("google_compute_instance.a", [])])
        continue
    d = tfdata(AZVM + AZID, broken=True)
    nodes = list(d["graphdict"])
    x, key = R.choice(nodes), pick("name", "zone", "principal_id", "scope", "network_interface_ids")
    emit("value", "_node_matches", args=[x, maybe(ref(nodes, kind(x)), "vnet-prod", ref(nodes, "azurerm_subnet"))], input=d)
    for name in ("_search_text", "_value", "_source_value", "_referenced_nodes"): emit("value", name, args=[x, key], input=d)
    emit("value", "_vnet_containing", args=[R.sample(nodes, 3)], input=d)
    bits = ["1", "2", "0", "10", "0x1f", "1_0", "+", "-", "*", "/", "//", "(", ")", " ", "+", "-", "*", "/", "\n", "\\\n", "\n", "#c", "\f", "**", "~", "1.5", "a"]
    for _ in range(12): emit("value", "_eval_zone_arithmetic", args=["".join(R.choice(bits[:19] if chance(.8) else bits) for _ in range(R.randint(1, 7)))])
    number = lambda: pick(str(R.randint(0, 9)), str(R.randint(0, 10 ** 6)), str(R.randint(10 ** 15, 10 ** 20)))
    def expression(depth):
        if depth == 0 or chance(.2): return number()
        return pick("%s%s%s", "%s %s %s", "(%s%s%s)", "-(%s%s%s)", "%s%s-%s") % (expression(depth - 1), pick("+", "-", "*", "/", "//"), expression(depth - 1))
    for _ in range(12): emit("value", "_eval_zone_arithmetic", args=[expression(R.randint(1, 3))])
