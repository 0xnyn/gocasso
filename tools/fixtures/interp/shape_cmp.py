import sys, json, glob, copy, collections
sys.path.insert(0, "reference/terravision-0.60")
import click; click.echo = lambda *a, **k: None
from modules import interpreter as I
a, b = json.load(open(sys.argv[1])), json.load(open(sys.argv[2]))
KEYS = {"all_resource": "resource", "all_module": "module", "all_output": "output", "all_locals": "locals", "all_variable": "variable"}
def run(t):
    try: I.resolve_all_variables(I.prefix_module_names(t), False, True); return t["meta_data"], None
    except BaseException as e: return {}, repr(e)
tot=collections.Counter(); ex=[]
import re
def refs(s): return sorted(set(re.findall(r"(?:aws|azurerm|google)_\w+\.[\w-]+", str(s))))
for f in sorted(glob.glob("testdata/golden/*/*/input.tfdata.json")):
    case = f.split("/")[3]; t = json.load(open(f)); n = m = 0
    u = copy.deepcopy(t)
    for k, sec in KEYS.items():
        for path, lst in (t.get(k) or {}).items():
            m += 1
            for src, d in a.items():
                if d.get(sec) == lst and "_error" not in b[src] and src.rsplit("/",1)[1] == path.rsplit("/",1)[-1].split(";")[-1]:
                    u[k][path] = b[src].get(sec, []); n += 1; break
    (x, ex1), (y, ey) = run(t), run(u)
    diff = [(r, k) for r in x for k in set(x[r]) | set(y.get(r, {})) if x[r].get(k) != y.get(r, {}).get(k)]
    rd = [(r, k) for r, k in diff if refs(x[r].get(k)) != refs(y.get(r, {}).get(k))]
    print(case, f"files {n}/{m}", "attrs differ", len(diff), "refs differ", len(rd), ex1 or "", ey or "")
    ex += [(case, r, k, x[r].get(k), y.get(r,{}).get(k)) for r, k in (rd or diff)[:1]]
for e in ex[:14]: print("\n", e[0], e[1], e[2], "\n 4.3:", str(e[3])[:350], "\n 8.2:", str(e[4])[:350])
