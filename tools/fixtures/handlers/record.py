"""Usage: record.py cases.jsonl out.jsonl.gz. Runs every case under eight hash
seeds. order=false: links or keys come in another order; content that differs drops the case."""
import sys, json, subprocess, gzip, os
src, out = sys.argv[1:]
data = open(src).read()
runs = []
procs = []
for seed in map(str, range(8)):
    procs.append(subprocess.Popen([sys.executable, os.path.join(os.path.dirname(__file__), "run.py")],
        stdin=open(src), stdout=subprocess.PIPE, text=True, env={**os.environ, "PYTHONHASHSEED": seed}))
runs = [p.communicate()[0].splitlines() for p in procs]
assert all(p.returncode == 0 for p in procs)
def canon(o):
    o = json.loads(o)
    if "error" in o: return "error"
    if "output" in o:
        g = o["output"].get("graphdict", {})
        o["output"]["graphdict"] = {k: sorted(v) for k, v in g.items()}
    return json.dumps(o, sort_keys=True)
dropped = unordered = errors = n = 0
with gzip.GzipFile(out, "wb", 9, mtime=0) as z:
    for i, line in enumerate(data.splitlines()):
        rs = [r[i] for r in runs]
        c = json.loads(line)
        if len(set(map(canon, rs))) > 1:
            dropped += 1; print("varies:", c["kind"], c["name"], c.get("title")) if "-v" in os.environ.get("V","") else None
            continue
        r = json.loads(rs[0]); c.update(r)
        errors += "error" in r
        if "error" not in r and len(set(rs)) > 1: c["unordered"] = True; unordered += 1
        if "output" in c:  # only what changed
            c["output"] = {k: v for k, v in c["output"].items() if json.dumps(v) != json.dumps(c["input"].get(k, 0))}
            c["removed"] = []
        z.write((json.dumps(c, ensure_ascii=False, separators=(",", ":")) + "\n").encode()); n += 1
print(f"{n} cases, {errors} errors, {unordered} without order, {dropped} dropped")
