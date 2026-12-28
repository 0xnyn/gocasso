"""Cases written by hand: the reference's own tests, and one per branch or
quirk. Usage: hand.py azure|gcp > cases.jsonl"""

import json
import sys

PROVIDER = sys.argv[1]


def out(kind, name, title, **kw):
    print(json.dumps({"kind": kind, "name": name, "title": title, **kw}, ensure_ascii=False))


def T(graph, meta=None, plan=None, source=None, **kw):
    """A state. source maps "type.name" to attributes as the HCL has them."""
    d = {"provider_detection": {"primary_provider": PROVIDER, "providers": [PROVIDER]},
         "graphdict": graph, "meta_data": {k: {} for k in graph} if meta is None else meta,
         "node_list": list(graph), "hidden": [], **kw}
    if plan is not None:
        d["original_metadata"] = plan
    if source is not None:
        d["all_resource"] = {"main.tf": [{k.split(".", 1)[0]: {k.split(".", 1)[1]: v}} for k, v in source.items()]}
    return d


def step(name, title, *a, **kw): out("step", name, title, input=T(*a, **kw))
def handlers(title, *a, **kw): out("handlers", "handle_special_resources", title, input=T(*a, **kw))
def transform(name, title, state, **params): out("transform", name, title, params=params, input=state)
def value(name, title, *args, **kw): out("value", name, title, args=list(args), **kw)


def shared_child(parent, child, parents, referrer):
    """test_shared_child_expansion.py"""
    def state(owners, child=child):
        g = {p: [child] if p in owners else [] for p in parents}
        g[child] = []
        g[referrer] = [child]
        return T(g, {child: {"name": "shared"}}, {child: {"name": "shared"}})
    for title, d in {"shared": state(parents), "one owner": state(parents[:1]), "numbered": state(parents, child + "~1")}.items():
        transform("expand_shared_children", "test_shared_child_expansion: " + title, d, parent_pattern=parent, child_pattern=child.split(".")[0] + ".")


def azure():
    VM, WIN, OLD = "azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine", "azurerm_virtual_machine"
    NIC, NSG, VNET, SUB = "azurerm_network_interface", "azurerm_network_security_group", "azurerm_virtual_network", "azurerm_subnet"
    RA, KV, UAI = "azurerm_role_assignment", "azurerm_key_vault", "azurerm_user_assigned_identity"

    # ---- test_azure_resources.py
    step("handle_special_cases", "test: role assignments", {f"{RA}.reader": ["azurerm_storage_account.s"], "azurerm_storage_account.s": []})
    step("handle_special_cases", "in a module, and as part of a name", {f"module.m.{RA}.r[0]": ["a.b"], f"a.x_{RA}": ["a.b"], "a.b": [f"{RA}.r"]})
    two = {f"{VNET}.vnet": [], f"{SUB}.subnet1": [], f"{SUB}.subnet2": []}
    named = {f"{VNET}.vnet": {}, f"{SUB}.subnet1": {"virtual_network_name": f"{VNET}.vnet"}, f"{SUB}.subnet2": {"virtual_network_name": f"{VNET}.vnet"}}
    step("azure_handle_vnet", "test: hierarchy", two, named)
    assoc = f"{SUB}_network_security_group_association.assoc"
    handlers("test: NSG association", {f"{SUB}.test": [assoc], f"{NSG}.nsg": [assoc], assoc: []}, {})
    step("place_vms_in_subnets", "test: VM through NIC",
         {f"{SUB}.web": [f"{NIC}.nic"], f"{NIC}.nic": [], f"{OLD}.vm": [f"{NIC}.nic"]},
         {f"{SUB}.web": {}, f"{NIC}.nic": {"ip_configuration": "x"}, f"{OLD}.vm": {"network_interface_ids": [f"{NIC}.nic.id"]}})
    for e in ["0 + 1", "2 * 3 - 1", "7 // 2", "-1", "2", "9 ** 9 ** 9 ** 9", '__import__("os").system("id")', "True + 1", "1 if 1 else 2",
              "count.index + 1", "-" * 100000 + "1"]:
        value("_eval_zone_arithmetic", "test_azure_resources", e)

    # ---- arithmetic: grammar and Python's numbers
    for e in ["", " ", " 1", "\t1", "1 ", "1\n", "\n1", "\n 1", "#c\n1", "1 #c", "1\n#c", "1\n2", "1\\\n+2", "1\\", "1\\\n", "\\\n1", " \\\n1", "\f1", " \f1", "1\n ", "1\r\n",
              "\r1", "1+\n2", "(1+\n2)", "(\n#c\n1)", "( 1 )", "()", "(1,)", "1,", "(1)(2)", "((((1))))", "(1", "1)", "1//0", "1/0", "1/2", "4/2", "1/3", "-7//2", "7//-2", "-7/2",
              "7.0", "1.", ".5", "1e3", "1j", "0x1F", "0X_f", "0xg", "0b101", "0b2", "0o17", "0o8", "017", "00", "0_0", "0_", "1_000", "1__0", "_1", "1_", "12a", "1if 1else 2",
              "~1", "not 1", "1 and 2", "1 or 2", "1%2", "1<<2", "1|2", "1@2", "2**3", "2* *3", "2 * -3", "2--3", "2-+-3", "+-+2", "- 2", "1///2", "1/ /2", "1//2//3", "8/4/2", "2-3-4", "2+3*4",
              "(2+3)*4", "-(2+3)", "1/2//0.5", "1/2//(1/3)", "-1/2//(1/3)", "0/1", "-0", "-(0/1)", "0/-1", "0/1//-1", "1//(0/1)", "1/2+1", "1/2-1/2", "3*(1/3)", "9"*100, "9"*101, "9"*50+"*"+"9"*49,
              "9"*49+"/"+"7"*50, "9"*49+"//"+"7"*30, "9"*60+"+1/3", "1/"+"9"*98, "10000000000000000/1", "123456789012345678901/1", "1/100000", "1/10000", "\ufeff1", "\u0661", "1\u00a0", "\u00a01", "1\x00",
              "1;", "1=1", "1==1", "x:=1", "lambda:1", "yield 1", "'1'", "b'1'", "None", "...", "[1]", "{1}", "\u00e9" * 100, "\u00e9" * 101, " " * 99 + "1", "1" + " " * 99, "(" * 50 + "1" + ")" * 49, "-" * 99 + "1"]:
        value("_eval_zone_arithmetic", "grammar", e)

    # ---- vnet
    def vnet(title, ref, name="main", plan=None, extra=None, sub=f"{SUB}.a"):
        g = {f"{VNET}.{name}": [], sub: [], "azurerm_resource_group.rg": [sub, f"{SUB}.a2"], **(extra or {})}
        step("azure_handle_vnet", title, g, {f"{VNET}.{name}": {"name": "vnet-prod"}, sub: {"virtual_network_name": ref}}, plan)
    vnet("an expression", "${azurerm_virtual_network.main.name}")
    vnet("the deployed name", "vnet-prod")
    vnet("the name of the plan first", "vnet-prod", plan={f"{VNET}.main": {"name": "vnet-other"}})
    vnet("unknown", True)
    vnet("unset", None)
    vnet("another one", "vnet-dev")
    vnet("a name inside another", "domain-vnet")
    vnet("counted", "${azurerm_virtual_network.main[0].name}", name="main[0]~1")
    vnet("gateways and peerings count too", "${azurerm_virtual_network.main.name}", extra={f"{VNET}_gateway.main": [f"{SUB}.a"], f"{VNET}_peering.x": [f"{SUB}.a"], f"{VNET}.old": [f"{SUB}.a"], f"module.m.{VNET}.old": [f"{SUB}.a"]})
    vnet("an association is no subnet", "${azurerm_virtual_network.main.name}", sub=f"{SUB}_route_table_association.a")
    vnet("parents of similar subnets keep them", "vnet-prod", extra={"module.m.azurerm_x.y": [f"module.m.{SUB}.a"], "azurerm_x.y": [f"{SUB}.a", f"{SUB}.a"]})
    step("azure_handle_vnet", "no networks", {f"{SUB}.a": []})
    step("azure_handle_vnet", "no metadata", two, {})
    step("azure_handle_vnet", "metadata that is no dict", two, {f"{SUB}.subnet1": "x"})
    step("azure_handle_vnet", "metadata by name only", {f"{VNET}.v": [], f"{SUB}.a": []}, {"azurerm_other.v": {"name": "net"}, f"{SUB}.a": {"virtual_network_name": "net"}})

    # ---- nsg
    step("azure_handle_nsg", "badges, the last counts", {f"{SUB}.a": [f"{NSG}.x", f"module.m.{NSG}.y[0]"], f"{NSG}.x": [f"{NIC}.n", f"{NIC}.n2"], f"{NSG}.z": [f"{NIC}.n"], f"{SUB}.b": [f"{NIC}.n"], f"{VM}.v": [f"{NSG}.x"]})
    step("azure_handle_nsg", "adds to badges", {f"{SUB}.a": [f"{NSG}.x"]}, badges={"q.r": "s.t", f"{SUB}.a": "u.v"})
    step("azure_handle_nsg", "nothing", {f"{SUB}.a": []})
    step("azure_handle_nsg", "an empty link", {f"{SUB}.a": [""]})
    nassoc = f"{NIC}_security_group_association.a"
    handlers("NSG on a NIC", {f"{NSG}.x": [nassoc], f"{NIC}.n": [nassoc], nassoc: [], f"{SUB}.s": [f"{NIC}.n"]})

    # ---- machines into subnets
    ids = lambda *n: {"network_interface_ids": ["${%s.%s.id}" % (NIC, x) for x in n]}
    many = {f"{VNET}.v": [f"{SUB}.a", f"{SUB}.b"], f"{SUB}.a": [f"{NIC}.one"], f"{SUB}.b": [f"{NIC}.two"], f"{NIC}.one": [], f"{NIC}.two": [], f"{VM}.fw": []}
    step("place_vms_in_subnets", "two homes: into the network", many, {f"{VM}.fw": ids("one", "two")})
    step("place_vms_in_subnets", "the network with most of them", {f"{VNET}.other": [f"{SUB}.a"], f"{VNET}_peering.p": [f"{SUB}.a", f"{SUB}.b"], f"{VNET}.gateway": [f"{SUB}.a", f"{SUB}.b"], **many}, {f"{VM}.fw": ids("one", "two")})
    step("place_vms_in_subnets", "two homes, no network", {k: v for k, v in many.items() if VNET not in k}, {f"{VM}.fw": ids("one", "two")})
    step("place_vms_in_subnets", "already there", {f"{SUB}.a": [f"{NIC}.one", f"{VM}.fw"], f"{VM}.fw": []}, {f"{VM}.fw": ids("one")})
    step("place_vms_in_subnets", "source and plan both count", many, {f"{VM}.fw": ids("one")}, {f"{VM}.fw": {"network_interface_ids": ["/x/nic-two"]}, f"{NIC}.two": {"name": "nic-two"}})
    step("place_vms_in_subnets", "unknown ids", many, {f"{VM}.fw": {"network_interface_ids": True}})
    step("place_vms_in_subnets", "a renamed appliance", {f"{SUB}.a": [f"{NIC}.one"], f"{OLD}_appliance.fw": []}, {f"{VM}.fw": ids("one")})
    step("place_vms_in_subnets", "scale sets and extensions too", {f"{SUB}.a": [f"{NIC}.one"], f"{VM}_scale_set.s": [], f"{OLD}_extension.e": [], f"{WIN}.w": []}, {n: ids("one") for n in (f"{VM}_scale_set.s", f"{OLD}_extension.e", f"{WIN}.w")})
    step("place_vms_in_subnets", "an association in the subnet", {f"{SUB}.a": [f"{NIC}_security_group_association.one"], f"{VM}.v": []}, {f"{VM}.v": ids("one")})
    step("place_vms_in_subnets", "a prefix of the name", {f"{SUB}.a": [f"{NIC}.n"], f"{SUB}.b": [f"{NIC}.n2"], f"{VM}.v": []}, {f"{VM}.v": ids("n2")})
    step("place_vms_in_subnets", "counted NICs", {f"{SUB}.a": [f"{NIC}.n[0]~1", f"{NIC}.n[1]~2", f"{NIC}.n"], f"{NIC}.n[0]~1": [], f"{NIC}.n[1]~2": [], f"{VM}.v[0]~1": [], f"{VM}.v[1]~2": []}, {f"{VM}.v[0]~1": ids("n[0]"), f"{VM}.v[1]~2": ids("n[1]")})
    step("place_vms_in_subnets", "originals of copies leave", {f"{SUB}.a": [f"{NIC}.n", f"{NIC}.k[\"a.b\"]", f"{NIC}.other", f"{NIC}_x_association.n", NIC, f"{NIC}.n"], f"{NIC}.nn~1": [], f"module.m.{NIC}.k[\"z.b\"]~1": []})
    step("place_vms_in_subnets", "copies of other types do not count", {f"{SUB}.a": [f"{NIC}.n"], f"{VM}.n~1": []})
    step("place_vms_in_subnets", "metadata that is no dict", many, {f"{VM}.fw": None})

    # ---- machines into zones
    def zoned(title, zone, vms=("web~1", "web~2"), kind=VM, fn="create_vm_zone_containers", **kw):
        names = [f"{kind}.{v}" for v in vms]
        step(fn, title, {f"{SUB}.app": list(names), **{n: [] for n in names}}, {f"{SUB}.app": {}, **{n: {"zone": zone} for n in names}}, **kw)
    zoned("test: count.index", "${tostring(count.index + 1)}")
    zoned("test: hostile", "${tostring(count.index + 9 ** 9 ** 9 ** 9)}")
    for z in ["1", 1, True, "", None, '"2"', "'3'", "\"'4'\"", '""', "${count.index}", "${ count.index + 1 }", "${(count.index % 3) + 1}", "${element(var.zones, count.index)}", "${count.index / 2}", "${count.index // 0}",
              "${tostring((count.index + 1))}", "${var.zone}", ["1"], "count.index + 1 + count.index"]:
        zoned(f"zone {z!r}", z)
    zoned("copy numbers", "${count.index + 1}", ["a~0", "a~x", 'k["a~b"]~1', "a~10~2", "a~", "a~ 3", "a~\u0664", "a~1_0", "a~99999999999999999999"])
    zoned("a scale set is not a machine", "1", kind=VM + "_scale_set")
    zoned("windows", "1", kind=WIN)
    zoned("old", "1", kind=OLD)
    zoned("not numbered", "1", ["a", "b"])
    step("create_vm_zone_containers", "a box for two subnets", {f"{SUB}.a": [f"{VM}.x~1", f"{VM}.x~2"], f"{SUB}.b": [f"{VM}.x~1", f"{VM}.y~1"], f"{VM}.x~1": [], f"{VM}.x~2": [], f"{VM}.y~1": [], f"{VM}.lost~1": []}, {n: {"zone": "1"} for n in (f"{VM}.x~1", f"{VM}.x~2", f"{VM}.y~1", f"{VM}.lost~1")})
    step("create_vm_zone_containers", "a box that exists", {"tv_azurerm_zone.zone1": [f"{VM}.x~1"], f"{SUB}.a": [f"{VM}.x~1", "tv_azurerm_zone.zone1"], f"{VM}.x~1": []}, {f"{VM}.x~1": {"zone": "1"}})
    step("create_vm_zone_containers", "some without zones", {f"{SUB}.a": [f"{VM}.x~1", f"{VM}.x~2"], f"{VM}.x~1": [], f"{VM}.x~2": []}, {f"{VM}.x~2": {"zone": "1"}})
    step("create_vm_zone_containers", "metadata that is no dict", {f"{SUB}.a": [f"{VM}.x~1"], f"{VM}.x~1": []}, {f"{VM}.x~1": None})

    # ---- scale sets into zones
    VMSS, POOL = VM + "_scale_set", "azurerm_kubernetes_cluster_node_pool"
    body = lambda ref: {"network_interface": [{"ip_configuration": [{"subnet_id": ref}]}]}
    def scale(title, zones, source="${azurerm_subnet.app.id}", base=f"{VMSS}.s", n=3, links=("azurerm_lb.l",), where="meta", graph=None, blocks=None, inside=True):
        copies = [f"{base}~{i + 1}" for i in range(n)]
        g = {f"{SUB}.app": [base, *copies] if inside else [], base: list(links), **{c: ["azurerm_lb.l"] if c == copies[0] else [] for c in copies}, "azurerm_lb.l": [base], **(graph or {})}
        meta, plan = {}, {}
        ({"meta": meta, "plan": plan}.get(where) if where != "copy" else meta)[base if where != "copy" else copies[0]] = {"zones": zones}
        kind, name = (base.split(".") + [""])[:2]
        step("create_zone_containers", title, g, meta, plan, all_resource={"main.tf": [{kind: {name: body(source)}}]} if blocks is None else blocks)
    scale("scale set", ["1", "2", "3"])
    scale("fewer zones", ["1", "2"])
    scale("numbers", [1, 2, 3])
    scale("zones as text", "['1', '2']")
    for z in ["('1', '2')", "nonsense(", "", "'1'", "{'1': 2}", True, None, [], {"a": 1}, "1", 5]:
        scale(f"zones {z!r}", z)
    scale("zones of the plan", ["1"], where="plan")
    scale("zones of the first copy", ["1"], where="copy")
    scale("ten copies sort as text", ["1", "2", "3"], n=11)
    scale("no such subnet: that of a copy", ["1"], source="${azurerm_subnet.nope.id}")
    scale("a subnet of a module", ["1"], source="${module.net.azurerm_subnet.app.id}")
    scale("a subnet with an index", ["1"], source="${azurerm_subnet.app[0].id}", graph={f"{SUB}.app[0]": []})
    scale("in no subnet", ["1"], source="${azurerm_subnet.nope.id}", inside=False)
    scale("reference without a dot", ["1"], source="var")
    scale("unknown reference", ["1"], source=True)
    scale("in a module", ["1"], base=f"module.m.{VMSS}.s")
    scale("with an index", ["1"], base=f"{VMSS}.s[0]")
    scale("no name", ["1"], base=f"{VMSS}")
    scale("an empty name", ["1"], base=f"{VMSS}.")
    scale("no links to pass on", ["1"], links=())
    scale("a link to itself", ["1"], links=(f"{VMSS}.s", "azurerm_lb.l"))
    scale("node pool", ["1", "2"], base=f"{POOL}.p", blocks={"a.tf": [{POOL: {"p": {"vnet_subnet_id": "${azurerm_subnet.app.id}"}}}]})
    scale("node pool, interface instead", ["1"], base=f"{POOL}.p")
    scale("windows and old", ["1"], base=f"{WIN}_scale_set.s")
    scale("old", ["1"], base=f"{OLD}_scale_set.s")
    scale("a box that exists", ["1"], graph={"tv_azurerm_zone.zone_1": [f"{VMSS}.s~1"]})
    B = lambda x: {VMSS: {"s": x}}
    good = B(body("${azurerm_subnet.app.id}"))
    for title, blocks in {
        "no blocks": {}, "not a list": {"a": {VMSS: 1}, "b": [good]}, "None for blocks": {"a": None, "b": [good]}, "other blocks": {"a": [{"x": {}}, {VMSS: {"t": {}}}, good]},
        "the first match ends the file": {"a": [B({}), good], "b": []}, "but not the search": {"a": [B({})], "b": [good]}, "texts for blocks": {"a": ["x", good]}, "a text with the type": {"a": [VMSS, good]},
        "a list for a block": {"a": [["x"], good]}, "a list with the type": {"a": [[VMSS], good]}, "a number for a block": {"a": [1, good]}, "text for resources": {"a": [{VMSS: "x"}, good]}, "matching text": {"a": [{VMSS: "s"}]},
        "None for resources": {"a": [{VMSS: None}, good]}, "None for a resource": {"a": [B(None), good]}, "empty interface": {"a": [B({"network_interface": []})]}, "text interface": {"a": [B({"network_interface": "x"})]},
        "interface of texts": {"a": [B({"network_interface": ["x"]})]}, "no configuration": {"a": [B({"network_interface": [{}]})]}, "empty configuration": {"a": [B({"network_interface": [{"ip_configuration": []}]})]},
        "configuration of texts": {"a": [B({"network_interface": [{"ip_configuration": ["x"]}]})]}, "dict interface": {"a": [B({"network_interface": {"ip_configuration": 1}})]},
    }.items():
        scale("source: " + title, ["1"], blocks=blocks)
    scale("source error without zones", [], blocks={"a": [1]})
    step("create_zone_containers", "no metadata at all", {f"{SUB}.app": [f"{VMSS}.s~1"], f"{VMSS}.s~1": []}, {}, source={f"{VMSS}.s": body("${azurerm_subnet.app.id}")})
    step("create_zone_containers", "metadata that is no dict", {f"{SUB}.app": [f"{VMSS}.s~1"], f"{VMSS}.s~1": []}, {f"{VMSS}.s": "x"})
    step("create_zone_containers", "no copies", {f"{SUB}.app": [f"{VMSS}.s"], f"{VMSS}.s": []}, {f"{VMSS}.s": {"zones": ["1"]}})
    step("match_resources", "a machine and a scale set in zone 1", {f"{SUB}.app": [f"{NIC}.n[0]~1", f"{VMSS}.s~1"], f"{NIC}.n[0]~1": [], f"{VM}.v[0]~1": [], f"{VMSS}.s~1": [], f"{VMSS}.s": []},
         {f"{VM}.v[0]~1": {"zone": "${count.index + 1}", **ids("n[0]")}, f"{VMSS}.s": {"zones": ["1"]}}, source={f"{VMSS}.s": body("${azurerm_subnet.app.id}")})

    # ---- test_azure_entra.py
    def grant(title, graph, source, meta=None, plan=None, fn="step"):
        m = {**{k: {} for k in graph}, **(meta or {})}
        if fn == "step": step("azure_handle_permission_links", title, graph, m, plan or {}, source)
        else: handlers(title, graph, m, plan or {}, source)
    app, vault, read = f"{UAI}.app", f"{KV}.secrets", f"{RA}.read_secrets"
    base = {"principal_id": "${%s.principal_id}" % app, "scope": "${%s.id}" % vault, "role_definition_name": "Key Vault Secrets User"}
    label = {read: {"role_definition_name": "Key Vault Secrets User"}}
    grant("test: labelled arrow", {app: [], vault: [], read: []}, {read: base}, label)
    grant("test: system assigned", {"azurerm_kubernetes_cluster.aks": [], "azurerm_container_registry.acr": [], f"{RA}.pull": []},
          {f"{RA}.pull": {"principal_id": "${azurerm_kubernetes_cluster.aks.kubelet_identity[0].object_id}", "scope": "${azurerm_container_registry.acr.id}", "role_definition_name": "AcrPull"}})
    custom = {"principal_id": "${azuread_service_principal.ci.object_id}", "scope": "${azurerm_storage_account.data.id}", "role_definition_id": "${azurerm_role_definition.deployer.role_definition_resource_id}"}
    cg = {"azuread_service_principal.ci": [], "azurerm_storage_account.data": [], "azurerm_role_definition.deployer": [], f"{RA}.ci": []}
    grant("test: custom role", cg, {f"{RA}.ci": custom}, {"azurerm_role_definition.deployer": {"name": "Deployer"}})
    grant("custom role without a name", cg, {f"{RA}.ci": custom})
    grant("test: box scope", {app: [], "azurerm_resource_group.rg": [app], f"{RA}.c": []}, {f"{RA}.c": {"principal_id": "${%s.principal_id}" % app, "scope": "${azurerm_resource_group.rg.id}", "role_definition_name": "Contributor"}})
    member = {"azuread_user.alice": [], "azuread_group.admins": [], "azuread_group_member.alice": []}
    msrc = {"azuread_group_member.alice": {"member_object_id": "${azuread_user.alice.object_id}", "group_object_id": "${azuread_group.admins.object_id}"}}
    grant("test: memberships and the box", member, msrc, fn="handlers")
    grant("the other kinds", {"azuread_user.a": [], "azuread_service_principal.s": [], "azuread_directory_role.r": [], "azuread_app_role_assignment.x": [], "azuread_directory_role_assignment.y": []},
          {"azuread_app_role_assignment.x": {"principal_object_id": "${azuread_user.a.id}", "resource_object_id": "${azuread_service_principal.s.id}"}, "azuread_directory_role_assignment.y": {"principal_object_id": "${azuread_user.a.id}", "role_id": "${azuread_directory_role.r.id}"}}, fn="handlers")
    fw = f"{VM}.firewall"
    grant("test: a VM's identity", {fw: [], vault: [], read: []}, {read: {**base, "principal_id": "${%s.identity[0].principal_id}" % fw}}, label)
    grant("two grants of a pair repeat the label", {app: [vault], vault: [], read: [], f"{RA}.b": []}, {read: base, f"{RA}.b": base}, {**label, f"{RA}.b": {"role_definition_name": "R"}})
    grant("no source, no target", {app: [], vault: [], read: [vault]}, {})
    grant("no target still makes metadata", {app: [], read: []}, {read: base}, {})
    step("azure_handle_permission_links", "no entry for the source", {app: [], read: []}, {}, None, {read: base})
    step("azure_handle_permission_links", "metadata of the source is None", {app: [], vault: [], read: []}, {app: None}, None, {read: base})
    step("azure_handle_permission_links", "edges that are no list", {app: [], vault: [], read: []}, {app: {"permission_edges": 1}}, None, {read: base})
    grant("references of the plan and the metadata", {app: [], vault: [], read: []}, {}, {read: {"principal_id": "${%s.x}" % app}}, {read: {"scope": vault, "role_definition_name": "Plan"}})
    grant("modules, copies and hyphens", {f"module.m.{UAI}.app": [], f"module.n[\"k\"].{UAI}.app[0]~1": [], f"module.n[\"k\"].{UAI}.app[1]~2": [], f"{KV}.my-vault": [], f"{KV}.my": [], f"module.m.{RA}.r[0]~1": []},
          {f"{RA}.r": {"principal_id": "${%s.app[count.index].id}" % UAI, "scope": "${%s.my-vault.id}" % KV}})
    grant("a reference in a module", {f"module.m.{UAI}.app": [], app: [], vault: [], read: []}, {read: {**base, "principal_id": "${module.m.%s.id}" % app}})
    grant("a grant on itself", {app: [], read: []}, {read: {"principal_id": "${%s.id}" % app, "scope": "${%s.id}" % app}})
    grant("the grant is not its own end", {app: [read], read: []}, {read: {"principal_id": "${%s.id} ${%s.id}" % (app, read), "scope": "${%s.id}" % app}})

    # ---- lookups
    t = T({f"{NIC}.fw-0[0]~1": []}, {f"{NIC}.fw-0[0]~1": {"name": "nic-a"}, "x.v": {"k": "s", "n": 1, "e": ""}}, {f"{NIC}.fw-0[0]~1": {"name": "nic-b"}, "x.v": {"k": ["p"], "n": "q"}})
    n = f"{NIC}.fw-0[0]~1"
    for ref in ["${%s.fw-0[0].id}" % NIC, "fw-0[0]", "/sub/nic-b", "/sub/nic-a", "fw-0", "", None, True, [n], {"a": "nic-b"}, 0]:
        value("_node_matches", f"reference {ref!r}", n, ref, input=t)
    for node in ["x.v", "y.v", "y.w", "v", "x.v~1"]:
        for key in ["k", "n", "e", "z"]:
            value("_search_text", "views", node, key, input=t)
            value("_value", "views", node, key, input=t)
    s = T({}, {}, None, all_resource={"a": ["x", None, {"azurerm_a": {"b": {"c": "1", "d": None, "e": ["f"]}}}], "b": [{"azurerm_a": {"b": {"c": "2"}, "g": "text"}}], "c": "text", "d": {"azurerm_a": 1}})
    for node in ["azurerm_a.b", "module.m.azurerm_a.b[0]~2", "azurerm_a.g", "azurerm_a.h", "azurerm_a"]:
        for key in ["c", "d", "e", "z"]:
            value("_source_value", "blocks", node, key, input=s)
    value("_source_value", "None for blocks", "a.b", "c", input=T({}, {}, None, all_resource={"a": None}))
    value("_source_value", "None for resources", "a.b", "c", input=T({}, {}, None, all_resource={"a": [{"a": None}]}))
    value("_source_value", "text for resources", "a.b", "c", input=T({}, {}, None, all_resource={"a": [{"a": "b"}]}))
    value("_source_value", "no source", "a.b", "c", input=T({}, {}))
    for text in ["${azurerm_key_vault.kv.id}", "module.a.module.b-c.azurerm_x.y-z.id", 'module.a["k"].azurerm_x.y', "module.a.b.azurerm_x.y", "xazuread_a.b azurerm_a..b", "azurerm_\u00e9\u00b2.\u00fc-1", "azurerm_x.data.azurerm_y.z", "azurerm_.a azurerm_a.", "module.azurerm_a.azurerm_b.c", "module.m.module.azurerm_a.b", "azurerm_a.e\u0301"]:
        value("references", "pattern", text)

    # ---- the handler table: one case an entry, with the options only Azure uses
    LB, POOLA, NBA = "azurerm_lb.lb", "azurerm_lb_backend_address_pool.p", f"{NIC}_backend_address_pool_association.a"
    handlers("LB", {LB: [POOLA, "azurerm_lb_probe.x", "azurerm_lb_rule.r"], POOLA: [NBA, "azurerm_lb_rule.r"], NBA: [POOLA, f"{NIC}.n"], f"{NIC}.n": [], "azurerm_lb_probe.x": [], "azurerm_lb_rule.r": [], f"{OLD}.v": [f"{NIC}.n"]})
    handlers("LB, machines of other types", {LB: [f"{NIC}.n"], f"{NIC}.n": [], f"{VM}.v": [f"{NIC}.n"], f"{WIN}.w": [f"{NIC}.n"], f"{VM}_scale_set.s": [f"{NIC}.n"]})
    handlers("application gateway", {"azurerm_application_gateway.g": [f"{NIC}.n", f"{SUB}.s"], f"{NIC}.n": [], f"{SUB}.s": [], f"{VM}.v": [f"{NIC}.n"]})
    GW, CON, LOC = f"{VNET}_gateway.g", f"{VNET}_gateway_connection.c", "azurerm_local_network_gateway.l"
    handlers("VPN: the peer goes on premises", {GW: [CON], CON: [LOC], LOC: [], "azurerm_resource_group.rg": [GW, CON, LOC], "tv_azurerm_x.y": [LOC]})
    RT = "azurerm_route_table.r"
    handlers("route tables", {**{f"{SUB}.{s}": [f"{SUB}_route_table_association.{s}"] for s in "abc"}, **{f"{SUB}_route_table_association.{s}": [RT] for s in "abc"}, RT: [], "azurerm_route.x": [RT]}, {RT: {"name": "rt"}})
    handlers("Entra, some hidden", {"azuread_user.u": [], "azuread_application.a": ["azuread_application_password.p"], "azuread_application_password.p": [], "azurerm_resource_group.rg": ["azuread_user.u"]}, hidden=["azuread_application_password"])
    handlers("Entra in the names of others only", {"azurerm_x.azuread_y": []})
    services = {f"{KV}.k": [], "azurerm_storage_account.s": [], "azurerm_container_registry.r": [], "azurerm_monitor_action_group.m": []}
    handlers("shared services", {**services, "azurerm_resource_group.rg": list(services), "azurerm_app.a": [f"{KV}.k"]})
    handlers("one shared service", {f"{KV}.k": [], "azurerm_resource_group.rg": [f"{KV}.k"]})
    handlers("shared services in a group", {**services, "azurerm_group.platform": [f"{KV}.k"], "azurerm_resource_group.rg": ["azurerm_storage_account.s"]})
    transform("group_shared_services", "test_annotation_groups", T({"azurerm_group.platform": [f"{KV}.kv"], f"{KV}.kv": []}), service_patterns=[KV], group_name="azurerm_group.shared_services")
    shared_child(f"{SUB}.", 'azurerm_route_table.generic["apps.rt_apps"]', [f'{SUB}.generic["apps.{x}"]' for x in ("web", "db", "mgmt")], "azurerm_route.default_to_firewall")


def gcp():
    NET, SUB, IGM, TPL = "google_compute_network", "google_compute_subnetwork", "google_compute_instance_group_manager", "google_compute_instance_template"
    VM = "google_compute_instance"
    step("handle_special_cases", "IAM members", {"google_project_iam_member.m": ["a.b"], "module.x.google_project_iam_member.m[0]": ["a.b"], "a.b": ["google_project_iam_member.m"], "google_project_iam_binding.b": ["a.b"]})
    step("match_resources", "does nothing", {f"{NET}.n": [f"{SUB}.s"], f"{SUB}.s": []})
    for m in [{}, {"region": "us-central1"}, {"location": "europe-west1-b"}, {"region": "", "location": "eu"}, {"region": None}, {"region": True}, {"region": ["a-b"]}, {"region": 0, "location": []}, {"zone": "us-central1-a"}, {"zone": None}, {"zone": ""}, {"zone": True}, {"zone": 1.5}, {"zone": {"a-b": None}}]:
        value("generate_region_node_name", "metadata", f"{SUB}.s-1", m)
        value("generate_zone_node_name", "metadata", f"{VM}.v-1", m)

    def igm(title, plan, graph=None, original=None, name=f"{IGM}.web", meta=None, **kw):
        g = {f"{SUB}.app": [f"{TPL}.t"], f"{TPL}.t": [], name: [f"{TPL}.t"], **(graph or {})}
        step("gcp_link_igms_to_subnet_zones", title, g, meta, None if plan is None else {name: plan}, original_graphdict=g if original is None else original, **kw)
    full = {"zone": "us-central1-a", "target_size": 2, "base_instance_name": "web"}
    igm("zone box and instances", full)
    igm("no plan", None)
    igm("no zone", {"target_size": 1})
    for s in ["3", " 2 ", "x", "", True, False, None, 0, -1, 2.9, [], [2], {"a": 1}, "\u0662", "1_0", -99999999999999999999]:
        igm(f"target_size {s!r}", {**full, "target_size": s})
    for b in [None, True, "a-b", ""]:
        igm(f"base_instance_name {b!r}", {**full, "base_instance_name": b})
    for z in [None, True, "", 1]:
        igm(f"zone {z!r}", {**full, "zone": z})
    igm("the plan is no dict", "x")
    igm("no template", full, {f"{IGM}.web": []})
    igm("the first template", full, {f"{IGM}.web": ["a.b", f"{TPL}.u", f"{TPL}.t"]})
    igm("a template in no subnet", full, original={})
    igm("the last subnet with it", full, original={f"{SUB}.app": [f"{TPL}.t"], f"module.m.{SUB}.b": [f"{TPL}.t"]}, graph={f"module.m.{SUB}.b": []})
    igm("the template moved away", full, {f"{SUB}.app": []}, {f"{SUB}.app": [f"{TPL}.t"]})
    igm("the subnet is gone", full, original={f"{SUB}.gone": [f"{TPL}.t"]})
    igm("the subnet is gone and the plan is no dict", "x", original={f"{SUB}.gone": [f"{TPL}.t"]})
    igm("an IAM member of a subnet", full, original={f"{SUB}_iam_member.x": [f"{TPL}.t"]}, graph={f"{SUB}_iam_member.x": []})
    igm("done already", full, _gcp_igm_zones_processed=True)
    igm("not done", full, _gcp_igm_zones_processed=False)
    igm("hidden by address", full, hidden=[f"{IGM}.web"])
    igm("hidden by type is not", full, hidden=[IGM])
    igm("regional", full, name="google_compute_region_instance_group_manager.web")
    igm("in a module", full, name=f"module.m.{IGM}.web[0]")
    igm("a box in the subnet", full, {f"{SUB}.app": ["tv_gcp_zone.us_central1_a~4"], "tv_gcp_zone.us_central1_a~4": []})
    igm("a box in the subnet that is no node", full, {f"{SUB}.app": ["tv_gcp_zone.us_central1_a~4"]})
    igm("a box of a longer name", {**full, "zone": "z-1"}, {f"{SUB}.app": ["tv_gcp_zone.z_10"], "tv_gcp_zone.z_10": []})
    igm("a box elsewhere", full, {f"{SUB}.b": ["tv_gcp_zone.us_central1_a"], "tv_gcp_zone.us_central1_a": []}, original={f"{SUB}.app": [f"{TPL}.t"]})
    igm("a box in no subnet is counted, then removed", full, {"tv_gcp_region.r": ["tv_gcp_zone.us_central1_a"], "tv_gcp_zone.us_central1_a": [f"{VM}.x"]}, original={f"{SUB}.app": [f"{TPL}.t"]})
    igm("metadata that exists", full, meta={"tv_gcp_zone.us_central1_a": {"mine": 1}, f"{VM}.web~1": {"mine": 2}})
    igm("instances that exist", full, {f"{VM}.web~1": ["a.b"]})
    step("gcp_link_igms_to_subnet_zones", "two managers, one zone each subnet", {f"{SUB}.a": [f"{TPL}.a"], f"{SUB}.b": [f"{TPL}.b"], f"{IGM}.a": [f"{TPL}.a"], f"{IGM}.b": [f"{TPL}.b"], f"{IGM}.c": [f"{TPL}.a"]}, None, {f"{IGM}.{x}": full for x in "abc"})
    step("gcp_link_igms_to_subnet_zones", "loose boxes only", {"tv_gcp_zone.a": [], "a.b": ["tv_gcp_zone.a", "tv_gcp_zone.a"], f"module.m.{SUB}.s": ["tv_gcp_zone.b"], "tv_gcp_zone.b": []})

    # ---- the handler table, with the options only GCP uses
    zone = lambda z: {"zone": z}
    region = lambda r: {"region": r}
    handlers("test_zone_per_parent: a zone box a subnet", {f"{NET}.n": [f"{SUB}.a", f"{SUB}.b"], f"{SUB}.a": [f"{VM}.x", f"{VM}.y"], f"{SUB}.b": [f"{VM}.z"], f"{VM}.x": [], f"{VM}.y": [], f"{VM}.z": []},
             None, {f"{SUB}.a": region("us-east1"), f"{SUB}.b": region("us-east1"), f"{VM}.x": zone("us-east1-b"), f"{VM}.y": zone("us-east1-b"), f"{VM}.z": zone("us-east1-b")})
    handlers("two networks, one region", {f"{NET}.n": [f"{SUB}.a"], f"{NET}.m": [f"{SUB}.b"], f"{SUB}.a": [], f"{SUB}.b": []}, None, {f"{SUB}.a": region("us-east1"), f"{SUB}.b": region("us-east1")})
    handlers("the plan wins", {f"{NET}.n": [f"{SUB}.a"], f"{SUB}.a": []}, {f"{SUB}.a": {"region": "${var.region}", "count": 2}}, {f"{SUB}.a": region("us-east1")})
    handlers("without plan", {f"{NET}.n": [f"{SUB}.a"], f"{SUB}.a": [f"{VM}.v"], f"{VM}.v": []}, {f"{SUB}.a": {"region": "${var.region}"}})
    handlers("GKE by location", {f"{NET}.n": ["google_container_cluster.c"], "google_container_cluster.c": []}, None, {"google_container_cluster.c": {"location": "europe-west1"}})
    R = "google_compute_region_instance_group_manager.r"
    handlers("regional manager", {f"{NET}.n": [R], R: []}, None, {R: region("us-west1")})
    handlers("managers and templates", {f"{NET}.n": [f"{SUB}.a"], f"{SUB}.a": [f"{TPL}.t"], f"{TPL}.t": [], f"{IGM}.g": [f"{TPL}.t"]}, None, {f"{SUB}.a": region("us-east1"), f"{IGM}.g": full}, original_graphdict={f"{SUB}.a": [f"{TPL}.t"]})
    parts = ["google_compute_global_forwarding_rule.f", "google_compute_target_http_proxy.p", "google_compute_url_map.u", "google_compute_backend_service.b", "google_compute_health_check.h", "google_compute_global_address.a", "module.m.google_compute_target_pool.t"]
    handlers("load balancer box", {**{a: [b] for a, b in zip(parts, parts[1:])}, parts[-1]: [f"{VM}.v"], f"{NET}.n": parts[3:5], f"{VM}.v": [parts[3]], "tv_gcp_users.u": [parts[0]]})
    handlers("no rule, no box", {parts[3]: [parts[4]], parts[4]: []})
    shared_child(f"{SUB}.", "google_compute_route.egress", [f"{SUB}.{x}" for x in ("web", "app", "db")], "google_compute_router.nat")


{"azure": azure, "gcp": gcp}[PROVIDER]()
