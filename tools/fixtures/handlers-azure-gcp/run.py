"""Worker: runs cases (JSON lines on stdin) against the pinned reference and
writes one result a line. Usage: run.py azure|gcp"""

import contextlib
import copy
import io
import json
import logging
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "oracle"))
import oracle

with contextlib.redirect_stdout(io.StringIO()):
    oracle.import_reference(oracle.DEFAULT_REFERENCE)
from modules import graphmaker
from modules import resource_handlers_azure as azure
from modules import resource_handlers_gcp as gcp
from modules import resource_transformers as transformers

logging.disable(logging.CRITICAL)
MODULE = {"azure": azure, "gcp": gcp}[sys.argv[1]]


def arithmetic(text):
    try:
        return azure._eval_zone_arithmetic(text)
    except (ValueError, SyntaxError, ZeroDivisionError):
        raise
    except Exception as e:  # the port relies on there being no others
        raise SystemExit(f"{text!r} raises {type(e).__name__}")


VALUES = {
    "int": int,
    "_eval_zone_arithmetic": arithmetic,
    "references": lambda text: azure._REFERENCE.findall(text),
    "_vnet_containing": lambda subnets, t: azure._vnet_containing(subnets, t) or "",
}


def undump(v):
    if isinstance(v, dict):
        if set(v) == {"$set"}:
            return set(undump(x) for x in v["$set"])
        return {k: undump(x) for k, x in v.items()}
    if isinstance(v, list):
        return [undump(x) for x in v]
    return v


def run(c):
    kind, name = c["kind"], c["name"]
    t = undump(copy.deepcopy(c.get("input")))
    if kind == "value":
        f = VALUES.get(name) or getattr(MODULE, name)
        args = copy.deepcopy(c["args"]) + ([t] if t is not None else [])
        return {"value": oracle.encode(f(*args))}
    if kind == "step":
        t = getattr(MODULE, name)(t)
    elif kind == "transform":
        t = transformers.apply_transformation_pipeline(
            t, [{"operation": name, "params": c["params"]}]
        )
    elif kind == "handlers":
        t = graphmaker.handle_special_resources(t)
    else:
        raise SystemExit("kind " + kind)
    return {"output": {k: oracle.encode(v) for k, v in t.items()}}


for line in sys.stdin:
    case = json.loads(line)
    with contextlib.redirect_stdout(io.StringIO()):
        try:
            result = run(case)
        except Exception as e:
            result = {"error": f"{type(e).__name__}: {e}"[:200]}
    print(json.dumps(result, ensure_ascii=False, separators=(",", ":")))
