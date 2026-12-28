"""Records what the reference's interpreter does: scenarios.json, random.json.gz.

Usage: tools/fixtures/run interp/gen.py OUTDIR [N] [SEED]
"""
import sys, os, json, random, copy, gzip, signal, io, contextlib
ROOT = os.path.abspath(__file__).rsplit("/tools/fixtures/", 1)[0] + "/reference/terravision-0.60"
sys.path.insert(0, ROOT); sys.path.insert(0, ROOT + "/tests")
import click
from unittest.mock import MagicMock; sys.modules["pytest"] = MagicMock()
from pathlib import Path
from modules import interpreter as I, helpers as H, plan_resolver as P

def reset():
    I._FRV_CACHE.clear(); I._FRV_STACK.clear(); I._FRV_STATE.clear(); I._FRV_STATE["calls"] = 0

# name -> (function, index of the tfdata argument or None)
F = {
 "prefix_module_names": (lambda t: I.prefix_module_names(t) and None, 0),
 "resolve_all_variables": (lambda t, d, a: I.resolve_all_variables(t, d, a) and None, 0),
 "both": (lambda t: I.resolve_all_variables(I.prefix_module_names(t), False, True) and None, 0),
 "get_variable_values": (lambda t, a: I.get_variable_values(t, a) and None, 0),
 "extract_locals": (lambda t: I.extract_locals(t) and None, 0),
 "merge_metadata": (lambda t: I.merge_metadata(t) and None, 0),
 "handle_metadata_vars": (lambda t: I.handle_metadata_vars(t) and None, 0),
 "inject_module_variables": (lambda t: I.inject_module_variables(t) and None, 0),
 "find_replace_values": (lambda t, s, m: I.find_replace_values(s, m, t), 0),
 "replace_data_values": (lambda f, v: I.replace_data_values(f, v, {}), None),
 "replace_local_values": (lambda t, f, v, m: I.replace_local_values(f, v, m, t), 0),
 "replace_module_vars": (lambda t, f, v, m: I.replace_module_vars(f, v, m, t, 0), 0),
 "replace_var_values": (lambda t, f, o, v, m: I.replace_var_values(f, o, v, m, t), 0),
 "handle_module_vars": (lambda t, s: I.handle_module_vars(s, t), 0),
 "replace_variables": (lambda v, f, a: H.replace_variables(v, f, a, False), None),
 "handle_implied_resources": (lambda t, i, y, n: I.handle_implied_resources(i, y, n, t, {})[0], 0),
 "handle_numbered_nodes": (lambda t, n, m: I.handle_numbered_nodes(n, t, m), 0),
 "without_module_keys": (I.without_module_keys, None),
 "without_own_index": (H.without_own_index, None),
 "parse_resource_node": (lambda n: list(I.parse_resource_node(n)), None),
 "module_calls_for_file": (I._module_calls_for_file, None),
 "output_file_matches_module": (lambda f, m, d: H.output_file_matches_module(f, m, {"module_source_dict": d}), None),
 "plan_address": (lambda r, p: P.resolve_module_ref_from_plan(r, {"plandata": p}), None),
 "plan_value": (lambda r, p: P.resolve_module_ref_to_value(r, {"plandata": p}), None),
 "is_hcl_function_suffix": (P.is_hcl_function_suffix, None),
 "normpath": (os.path.normpath, None),
 "parent": (lambda p: str(Path(p).parent), None),
 "lower": (str.lower, None),
 "message_path": (lambda p: os.path.basename(os.path.dirname(p)) + "/" + os.path.basename(p), None),
}

class TooSlow(BaseException): pass
def alarm(*a): raise TooSlow()
signal.signal(signal.SIGALRM, alarm)

def call(name, fn, *args, env=None):
    rec = {"name": name, "fn": fn, "args": json.loads(json.dumps(args))}
    if env: rec["env"] = env
    args = copy.deepcopy(list(args)); f, ti = F[fn]
    reset(); said = []
    orig = click.echo
    def echo(m="", **k):
        m = click.unstyle(str(m)).strip()
        for p in ("WARNING: ", "ERROR: "):
            if m.startswith(p): said.append(m[len(p):])
    out = io.StringIO()
    click.echo = echo
    os.environ.update(env or {})
    signal.setitimer(signal.ITIMER_REAL, 3)
    try:
        with contextlib.redirect_stdout(out):
            real_print = print
            import builtins
            def pr(*a, **k):
                m = " ".join(map(str, a)); said.append(m)
            builtins.print = pr
            try: r = f(*args)
            finally: builtins.print = real_print
        rec["result"] = json.loads(json.dumps(r))
        if ti is not None:
            before = rec["args"][ti]; after = json.loads(json.dumps(args[ti]))
            rec["after"] = {k: v for k, v in after.items() if k not in before or json.dumps(before[k]) != json.dumps(v)}
            assert not [k for k in before if k not in after]
    except SystemExit as e:
        rec["exit"] = said.pop()
    except TooSlow:
        return None
    except RecursionError:
        return None
    except Exception as e:
        rec["raises"] = type(e).__name__
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        click.echo = orig
        for k in env or {}: del os.environ[k]
    rec["warnings"] = said
    return rec

exec(open(os.path.join(os.path.dirname(__file__), "scenarios.py")).read())
exec(open(os.path.join(os.path.dirname(__file__), "rand.py")).read())

out = sys.argv[1]; n = int(sys.argv[2]) if len(sys.argv) > 2 else 3000; seed = int(sys.argv[3]) if len(sys.argv) > 3 else 1
sc = scenarios()
assert all(sc)
json.dump(sc, open(out + "/scenarios.json", "w"), indent=1, ensure_ascii=False)
rnd = [r for r in randoms(n, seed) if r]
with open(out + "/random.json.gz", "wb") as fh:
    with gzip.GzipFile(fileobj=fh, mode="wb", mtime=0, compresslevel=9) as g:
        for r in rnd: g.write((json.dumps(r, ensure_ascii=False) + "\n").encode())
import collections
c = collections.Counter((r["fn"], r.get("raises") or ("exit" if "exit" in r else "ok")) for r in rnd)
for k, v in sorted(c.items()): print(k, v)
