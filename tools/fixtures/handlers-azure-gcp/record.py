"""Records what the reference makes of cases. Usage:
record.py azure|gcp cases.jsonl out.jsonl.gz

Every case runs under eight hash seeds. One whose links or keys come in another
order is marked "unordered"; one whose content differs is dropped. Prints how
often each function ran, changed something and raised."""

import collections
import gzip
import json
import os
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

provider, source, out = sys.argv[1:]
workers = [
    subprocess.Popen(
        [sys.executable, str(Path(__file__).with_name("run.py")), provider],
        stdin=open(source),
        stdout=subprocess.PIPE,
        text=True,
        env={**os.environ, "PYTHONHASHSEED": str(seed)},
    )
    for seed in range(8)
]
# All at once: a worker whose pipe is full waits. splitlines() would also split
# at characters inside the texts.
with ThreadPoolExecutor(len(workers)) as pool:
    outputs = list(pool.map(lambda w: w.communicate()[0], workers))
runs = [o.rstrip("\n").split("\n") for o in outputs]
assert all(w.returncode == 0 for w in workers)
lines = open(source).read().rstrip("\n").split("\n")
assert all(len(r) == len(lines) for r in runs)


def canonical(text):
    r = json.loads(text)
    if "error" in r:
        return "error"
    if "output" in r:
        r["output"]["graphdict"] = {
            k: sorted(v) for k, v in r["output"]["graphdict"].items()
        }
    return json.dumps(r, sort_keys=True)


stats = collections.defaultdict(collections.Counter)
with gzip.GzipFile(out, "wb", 9, mtime=0) as z:
    for i, line in enumerate(lines):
        results = [r[i] for r in runs]
        case = json.loads(line)
        n = stats[case["name"]]
        if len(set(map(canonical, results))) > 1:
            n["dropped"] += 1
            continue
        case.update(json.loads(results[0]))
        if "error" in case:
            n["raises"] += 1
        elif len(set(results)) > 1:
            case["unordered"] = True
            n["unordered"] += 1
        if "output" in case:  # keep only what changed
            before = case["input"]
            case["output"] = {
                k: v
                for k, v in case["output"].items()
                if k not in before or json.dumps(v) != json.dumps(before[k])
            }
            if set(case["output"]) - {"_gcp_igm_zones_processed"}:
                n["acts"] += 1
        n["cases"] += 1
        text = json.dumps(case, ensure_ascii=False, separators=(",", ":"))
        z.write((text + "\n").encode())
columns = ("cases", "acts", "raises", "unordered", "dropped")
print(f"{out}\n{'':34}" + "".join(f"{c:>10}" for c in columns))
for name, n in stats.items():
    print(f"{name:34}" + "".join(f"{n[c]:10}" for c in columns))
