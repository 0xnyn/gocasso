"""Worker: runs cases (JSON lines on stdin) against the pinned reference."""
import sys, json, io, copy, contextlib
sys.path[:0] = [__file__.rsplit('/tools/fixtures/', 1)[0] + '/tools/oracle']
import oracle
with contextlib.redirect_stdout(io.StringIO()):
    oracle.import_reference(oracle.DEFAULT_REFERENCE)
from ast import literal_eval
from modules import (resource_handlers_aws as aws, resource_transformers as tr, helpers,
                     graphmaker, agentcore_project)

def undump(v):
    if isinstance(v, dict):
        if set(v) == {"$set"}: return set(undump(x) for x in v["$set"])
        return {k: undump(x) for k, x in v.items()}
    if isinstance(v, list): return [undump(x) for x in v]
    return v

def enc(v):
    if isinstance(v, tuple): return [enc(x) for x in v]
    if isinstance(v, dict): return {str(k): enc(x) for k, x in v.items()}
    if isinstance(v, list): return [enc(x) for x in v]
    if isinstance(v, (set, frozenset)): return oracle.encode({x if not isinstance(x, tuple) else str(x) for x in v})
    if v is None or isinstance(v, (bool, int, float, str)): return v
    raise TypeError(type(v))

def run(c):
    kind, name = c["kind"], c["name"]
    if kind == "value":
        a = c["args"]
        f = {"literal_eval": literal_eval, "generate_az_node_name": aws.generate_az_node_name,
             "is_eks_auto_mode": lambda m: aws.is_eks_auto_mode({"meta_data": {"c": m}}, "c"),
             "pretty_name": helpers.pretty_name,
             "host": agentcore_project._host,
             "check_variant": lambda n, m: helpers.check_variant(n, m, {"provider_detection": {"primary_provider": "aws"}}),
             "subnets_named_by": aws._subnets_named_by, "subnet_ids": aws._collect_subnet_ids_from_meta,
             }[name]
        r = f(*copy.deepcopy(a))
        return {"value": enc(r), "tuple": isinstance(r, tuple)}
    t = undump(copy.deepcopy(c["input"]))
    if kind == "step": t = getattr(aws, name)(t)
    elif kind == "none": getattr(aws, name)(t)
    elif kind == "graphnone": getattr(aws, name)(t["graphdict"])
    elif kind == "graph": t["graphdict"] = getattr(aws, name)(t["graphdict"])
    elif kind == "transform": t = tr.apply_transformation_pipeline(t, [{"operation": name, "params": c["params"]}])
    elif kind == "handlers": t = graphmaker.handle_special_resources(t)
    else: raise SystemExit("kind " + kind)
    return {"output": {k: oracle.encode(v) for k, v in t.items()}}

for line in sys.stdin:
    c = json.loads(line)
    with contextlib.redirect_stdout(io.StringIO()):
        try: r = run(c)
        except Exception as e: r = {"error": f"{type(e).__name__}: {e}"[:200]}
    print(json.dumps(r, ensure_ascii=False, separators=(",", ":")))
