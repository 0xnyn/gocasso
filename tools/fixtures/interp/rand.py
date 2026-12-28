def randoms(count, seed):
    R = random.Random(seed); C = R.choice
    MODS = ["m", "net", "my_module", "a-b", "main", "net_two"]
    VARS = ["a", "name", "name_prefix", "Env", "obj", "zone-x", "é", "size1"]
    OUTS = ["vpc_id", "ids", "id", "subnet1", "cfg"]
    TYPES = ["aws_vpc", "aws_subnet", "azurerm_subnet", "google_compute_network", "aws_iam_policy"]
    NAMES = ["main", "web", "web_admin", "this", "v"]
    DIRS = {"m": "/p/modules/m", "net": "/p/modules/net", "my_module": "./x/../modules/m", "a-b": "ns/name/prov", "main": "/p", "net_two": "/p/modules/net_two/"}
    def ref():
        return C([lambda: f"var.{C(VARS)}", lambda: f"var.{C(VARS)}.{C(['k','key','x'])}", lambda: f"local.{C(VARS)}", lambda: f"local.{C(VARS)}{C(['[0]','.k',''])}",
          lambda: f"module.{C(MODS)}.{C(OUTS)}{C(['','','[0]','[count.index]','[*].id','.*.id','.x'])}", lambda: f"module.{C(MODS)}.{C(TYPES)}.{C(NAMES)}.id",
          lambda: f"module.{C(MODS)}[\"k\"].{C(OUTS)}", lambda: f"module.{C(MODS)}.{C(['tomap','for'])}",
          lambda: f"data.{C(['aws_subnet_ids','aws_vpc_ids','aws_availability_zones_names','aws_ami'])}.{C(NAMES)}{C(['.ids','[0]',''])}",
          lambda: f"{C(TYPES)}.{C(NAMES)}{C(['.id','.*.id','[0].id','[each.key].arn'])}", lambda: "each.value", lambda: C(VARS)])()
    def expr():
        r = ref()
        return C([lambda: "${%s}" % r, lambda: "${%s}" % r, lambda: r, lambda: "${lookup(%s, \"k\")}" % r, lambda: "${try(%s, %s)}" % (r, ref()), lambda: "${ join(\",\", %s) }" % r,
          lambda: "${tomap({x = %s})}" % r, lambda: "${%s ? %s : %s}" % (r, ref(), ref()), lambda: "%s ${%s}" % (r, ref()), lambda: "${[for s in %s : s.id]}" % r])()
    def text(d=0):
        return C(["", " ", "-"]).join(C([expr, expr, lambda: C(["plain", "~", "{", "}", "$", "é", "\"q\"", "it's", "[", "logs:", "NOTFOUND", "\n", " "])])() for _ in range(R.randint(0, 3)))
    def val(d=2):
        k = R.random()
        if k < .55 or d == 0: return text()
        if k < .6: return C([1, 0, 2.5, True, False, None, 10**20])
        if k < .8: return [val(d-1) for _ in range(R.randint(0, 3))]
        return {C(["k", "key", "x", "name"]): val(d-1) for _ in range(R.randint(0, 3))}
    def outputs():
        o = {}
        for m in R.sample(MODS, R.randint(0, 4)):
            f = C([f"/cache/r;{m};/outputs.tf", f"/p/modules/{m}/outputs.tf"])
            o[f] = [{C(OUTS): {"value": val()}} for _ in range(R.randint(0, 4))]
        return o
    def varmap():
        return {m: {C(VARS).lower() if m != "main" else C(VARS): val() for _ in range(R.randint(0, 4))} for m in ["main"] * (R.random() < .95) + R.sample(MODS, R.randint(0, 4))}
    def plan():
        def mod(d):
            m = {"outputs": {C(OUTS): {"expression": C([{"constant_value": val(1)}, {"references": [C([ref(), "aws_vpc.main.id", "module.net.ids", "module.m.id", "path"]) for _ in range(R.randint(0, 2))]}, {}])} for _ in range(R.randint(0, 4))}}
            if d: m["module_calls"] = {x: {"module": mod(d-1)} for x in R.sample(MODS, R.randint(0, 3))}
            return m
        def vals(addr, d):
            r = {"resources": [{"address": (addr + "." if addr else "") + C(TYPES) + "." + C(NAMES), "values": {C(["id", "arn", "name", "x"]): C([None, "v1", 3])}} for _ in range(R.randint(0, 5))]}
            if addr: r["address"] = addr
            if d: r["child_modules"] = [vals((addr + "." if addr else "") + "module." + x, d-1) for x in R.sample(MODS, R.randint(0, 3))]
            return r
        return C([{}, {"configuration": {"root_module": mod(2)}, "planned_values": {"root_module": vals("", 2)}}])
    def sources(): return {m: DIRS[m] for m in R.sample(MODS, R.randint(0, 4))}
    def files(): return C(["/p/main.tf", "/p/modules/m/main.tf", "/p/modules/net/v.tf", "/p/modules/net_two/a.tf", "/c/r;net;/x.tf", "x/modules/m/a.tf"])
    def address():
        p = "".join(f"module.{C(MODS)}{C(['', '', '[0]', chr(91)+chr(34)+'a.b'+chr(34)+']'])}." for _ in range(C([0, 0, 1, 1, 1, 2])))
        return p + C(TYPES) + "." + C(NAMES) + C(["", "", "[0]", "[1]", '["x"]', "[0]~1", "~2"])
    def attrs():
        a = {C(["cidr", "name", "tags", "subnet_id", "depends_on", "x"]): val() for _ in range(R.randint(0, 4))}
        if R.random() < .2: a["count"] = val(1)
        if R.random() < .97: a["policy"] = C(["{x}", "logs:", ["logs:a"], ["b"], text() or "p", "z"])
        return a
    def tf():
        nodes = list(dict.fromkeys(address() for _ in range(R.randint(1, 8))))
        src = sources()
        res = {files(): [{C(TYPES): {C(NAMES): attrs() for _ in range(R.randint(1, 2))} for _ in range(C([1, 1, 1, 2]))} for _ in range(R.randint(0, 4))] for _ in range(R.randint(0, 4))}
        t = {"graphdict": {n: [] for n in nodes}, "node_list": nodes, "meta_data": {}, "original_metadata": {n: {**attrs(), "module": C(MODS + ["main"] * 5 + ['net["a"]'])} for n in nodes if R.random() < .95},
             "all_resource": res, "module_source_dict": src, "all_output": outputs(),
             "all_module": {files(): [{m: {"source": src[m], C(VARS): val(), C(VARS): val(), "version": "1"}} for m in src if R.random() < .95]},
             "all_variable": {files(): [{C(VARS): C([{}, {"default": val()}, {"type": "x"}])} for _ in range(R.randint(0, 5))] for _ in range(R.randint(0, 3))}, "plandata": plan()}
        if R.random() < .9: t["all_locals"] = {files(): [{C(VARS): val() for _ in range(R.randint(1, 3))} for _ in range(R.randint(0, 3))] for _ in range(R.randint(1, 3))}
        if R.random() < .4: t["varfile_values"] = {C(VARS): val() for _ in range(R.randint(0, 3))}
        return t
    def scope():
        return {"variable_map": varmap(), "variable_list": {C(VARS).lower(): val() for _ in range(R.randint(0, 6))}, "all_locals": {m: {C(VARS): val() for _ in range(R.randint(0, 5))} for m in ["main"] * (R.random() < .8) + R.sample(MODS, R.randint(0, 2))},
                "all_output": outputs(), "module_source_dict": sources(), "plandata": plan()}
    def refs(p, s): 
        import re
        return re.findall(p, H.strip_var_curlies(s))
    for i in range(count):
        n = f"random {i}"; k = i % 20
        if k < 6: yield call(n, "both", tf())
        elif k == 6: yield call(n, "prefix_module_names", tf())
        elif k == 7: yield call(n, "get_variable_values", tf(), C([True, False]))
        elif k == 8: yield call(n, "merge_metadata", tf())
        elif k < 13: yield call(n, "find_replace_values", scope(), text() or expr(), C(MODS))
        elif k == 13:
            v = expr() + " " + text(); yield call(n, "replace_module_vars", scope(), refs(r"module\.[A-Za-z0-9_\-\.\[\]]+", v), v, C(MODS))
        elif k == 14:
            v = expr() + " " + text(); yield call(n, "replace_var_values", scope(), refs(r"var\.[A-Za-z0-9_\-]+", v), refs(r"var\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+", v), v, C(MODS + [""]))
        elif k == 15:
            s = scope(); s["meta_data"] = {}; yield call(n, "handle_module_vars", s, C(["${module.%s.%s%s}" % (C(MODS), C(OUTS), C(["", "[1]", ".*.id"])), "module.net.ids " + text(), expr() + "module.m.id"]))
        elif k == 16:
            s = scope(); s["all_module"] = {"f": [{m: {"source": C(["./x", "/a/b"]), C(VARS): val(), C(VARS): val()}} for m in s["variable_map"]]}; s["meta_data"] = {}
            yield call(n, "inject_module_variables", s)
        elif k == 17: yield call(n, "plan_address", f"module.{C(MODS)}.{C(MODS + OUTS)}.{C(OUTS)}" if R.random() < .5 else f"module.{C(MODS)}.{C(OUTS)}", plan())
        elif k == 18: yield call(n, "plan_value", f"module.{C(MODS)}.{C(OUTS)}", plan())
        else:
            s = scope(); s["meta_data"] = {address(): {"module": C(MODS), "x": val(), "y": val()} for _ in range(3)}
            yield call(n, "handle_metadata_vars", s)
