"""Replay changed versions of the golden inputs through the whole reference.

    tools/fixtures/run pipeline/record.py internal/enrich/steps/pipeline/testdata/variants.jsonl.gz

The goldens leave two things untested that only show when all steps run on one
state: how the result depends on the order of the input, and what the user's
annotations do to later steps (no golden case has any). So every case is also
replayed

    order      with its nodes, links, metadata and node list shuffled (3 seeds)
    keys       with only its nodes shuffled, as the order-sensitivity probe of
               tools/oracle does (5 seeds), for the five sensitive cases
    annotated  with random annotations about its nodes (4 seeds)

With "--hunt FIRST COUNT" after the file there are only COUNT annotated replays
per case, with seeds from FIRST: for a one-off search for differences, with
GOCASSO_VARIANTS=<file> go test ./internal/enrich/steps/pipeline -run Variants.

Each line has the change, a digest of the state after every step, and the
exported graph if it differs from oracle-final.json. Everything is run under
three hash seeds; a digest that varies is null.
"""

import contextlib
import gzip
import hashlib
import io
import json
import os
import random
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools" / "oracle"))
import oracle  # noqa: E402

GOLDEN = ROOT / "testdata" / "golden"
SENSITIVE = (
    "aws/nested-modules",
    "aws/secretsmanager-rds",
    "aws/wordpress",
    "gcp/gcp-three-tier-webapp",
    "gcp/gcp-us8-vpc",
)
GRAPHS = ("graphdict", "original_graphdict", "original_graphdict_with_relations")
UNREAD = ("plandata", "tfgraph", "tf_resources_created")  # large, never changed


def digest(tfdata):
    state = {k: oracle.encode(v) for k, v in tfdata.items() if k not in UNREAD}
    for key in GRAPHS:
        if key in state:
            state[key] = {k: sorted(v) for k, v in state[key].items()}
    text = json.dumps(state, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return hashlib.sha256(text.encode()).hexdigest()[:16]


def shuffled(rng, items):
    order = list(range(len(items)))
    rng.shuffle(order)
    return order


def order_change(rng, t, links=True, meta=True):
    graph = list(t["original_graphdict"].items())
    change = {
        "graph": [
            [i, shuffled(rng, graph[i][1]) if links else list(range(len(graph[i][1])))]
            for i in shuffled(rng, graph)
        ]
    }
    if meta:
        change["meta"] = shuffled(rng, list(t["original_metadata"]))
        change["nodes"] = shuffled(rng, t["node_list"])
    return change


def annotations(rng, t, final):
    """Random but sensible annotations, by names from before and after."""
    provider = t["original_graphdict"] and next(
        p
        for prefix, p in (("aws_", "aws"), ("azurerm_", "azure"), ("google_", "gcp"))
        if any(k.split(".")[-2].startswith(prefix) for k in t["original_graphdict"])
    )
    before, after = list(t["original_graphdict"]), list(final)
    prefix = {"aws": "aws_", "azure": "azurerm_", "gcp": "google_"}[provider]

    def node():
        return rng.choice(before if rng.random() < 0.4 else after)

    def some(low, high):
        return [node() for _ in range(rng.randint(low, high))]

    def target():
        return {node(): rng.choice(["calls", "läuft"])} if rng.random() < 0.5 else node()

    group = {"aws": "aws_group", "azure": "azurerm_group", "gcp": "tv_gcp_logical_group"}
    a = {"format": "0.2"}
    if rng.random() < 0.8:
        name = f"{group[provider]}.mine"
        a["add"] = {name: {"label": "Mine"}}
        a["connect"] = {name: some(2, 5)}
    if rng.random() < 0.5:
        extra = prefix + rng.choice(["thing", "lambda_function", "storage_bucket"]) + ".extra"
        a.setdefault("add", {})[extra] = {"count": rng.choice([1, 3]), "tags": ["a"]}
        a.setdefault("connect", {})[node()] = [extra, target()]
    if rng.random() < 0.6:
        for _ in range(3):
            a.setdefault("connect", {})[node()] = [target() for _ in range(rng.randint(1, 3))]
    if rng.random() < 0.4:
        linked = [(k, v) for k, v in final.items() if v]
        for k, v in rng.sample(linked, min(2, len(linked))):
            a.setdefault("disconnect", {})[k] = [rng.choice(v)]
    if rng.random() < 0.4:
        a["remove"] = some(1, 2)
        if rng.random() < 0.3:
            a["remove"].append(node().split(".")[-2] + "*")
    if rng.random() < 0.6:
        shared = {"label": "Named", "tags": {"team": "x"}, "count": rng.choice([2, "2"])}
        for _ in range(rng.randint(1, 3)):
            keys = rng.sample(list(shared), rng.randint(1, 2))
            a.setdefault("update", {})[node()] = {k: shared[k] for k in keys}
        if rng.random() < 0.5:
            a["update"][node().split(".")[-2] + "*"] = {"note": "all"}
    return a


def apply(t, change):
    if "graph" in change:
        graph = list(t["original_graphdict"].items())
        t["original_graphdict"] = {
            graph[i][0]: [graph[i][1][j] for j in links] for i, links in change["graph"]
        }
    if "meta" in change:
        meta = list(t["original_metadata"].items())
        t["original_metadata"] = dict(meta[i] for i in change["meta"])
        t["node_list"] = [t["node_list"][i] for i in change["nodes"]]
    if "annotations" in change:
        t["annotations"] = change["annotations"]


def worker(case):
    """Runs one change in an interpreter of its own; the change is on stdin."""
    for name in [n for n in os.environ if n.startswith(("TV_", "TF_VAR_"))]:
        del os.environ[name]
    t = json.loads((GOLDEN / case / "input.tfdata.json").read_text())
    apply(t, json.load(sys.stdin))
    digests, out = [], {}

    class Recorder:
        def snap(self, _step, tfdata):
            digests.append(digest(tfdata))

    with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
        cli = oracle.import_reference(oracle.DEFAULT_REFERENCE)
        oracle._install_hooks(cli, oracle.step_list(oracle.DEFAULT_REFERENCE), Recorder())
        with tempfile.TemporaryDirectory() as scratch:
            os.chdir(scratch)
            source = Path(scratch) / "x-tfdata.json"
            source.write_text(json.dumps(t))
            try:
                result = cli.compile_tfdata(str(source), [], "default", True)
                exported = cli.graphmaker.innermost_listings(result)
                out["final"] = json.dumps(exported, indent=4, sort_keys=True)
            except Exception as err:
                cause = err.__cause__ or err
                out["error"] = f"{type(cause).__name__}: {cause}"[:300]
            finally:
                os.chdir("/")
    out["digests"] = digests
    print(json.dumps(out))


def run(job):
    results = []
    for seed in ("0", "1", "2"):
        r = subprocess.run(
            [sys.executable, __file__, "_worker", job["case"]],
            input=json.dumps(job["change"]),
            capture_output=True,
            text=True,
            env={**os.environ, "PYTHONHASHSEED": seed},
        )
        if r.returncode:
            raise SystemExit(f"{job['case']}: {r.stderr[-2000:]}")
        results.append(json.loads(r.stdout))
    first = results[0]
    line = dict(job)
    line["digests"] = [
        d[0] if len(set(d)) == 1 else None for d in zip(*(r["digests"] for r in results))
    ]
    if len({r.get("error") for r in results}) > 1 or len({r.get("final") for r in results}) > 1:
        line["varies"] = True  # with the hash seed: nothing to compare the export with
    elif "error" in first:
        line["error"] = first["error"]
    elif first["final"] != (GOLDEN / job["case"] / "oracle-final.json").read_text():
        line["final"] = first["final"]
    return line


def main():
    jobs = []
    first, count = 1, 4
    hunt = "--hunt" in sys.argv
    if hunt:
        first, count = map(int, sys.argv[3:5])
    for path in sorted(GOLDEN.glob("*/*/input.tfdata.json")):
        case = f"{path.parts[-3]}/{path.parts[-2]}"
        t = json.loads(path.read_text())
        final = json.loads((path.parent / "oracle-final.json").read_text())
        for seed in range(0) if hunt else range(1, 4):
            rng = random.Random(f"order {case} {seed}")
            jobs.append({"case": case, "kind": "order", "seed": seed, "change": order_change(rng, t)})
        if case in SENSITIVE and not hunt:
            for seed in range(1, 6):
                # The same random numbers as "oracle --shuffle keys --seed N"
                keys = list(t["original_graphdict"])
                where = {k: i for i, k in enumerate(keys)}
                random.Random(seed).shuffle(keys)
                graph = [[where[k], list(range(len(t["original_graphdict"][k])))] for k in keys]
                jobs.append({"case": case, "kind": "keys", "seed": seed, "change": {"graph": graph}})
        for seed in range(first, first + count):
            rng = random.Random(f"annotated {case} {seed}")
            change = {"annotations": annotations(rng, t, final)}
            jobs.append({"case": case, "kind": "annotated", "seed": seed, "change": change})
    with ThreadPoolExecutor(max(1, (os.cpu_count() or 2) - 1)) as pool:
        lines = list(pool.map(run, jobs))
    with gzip.GzipFile(sys.argv[1], "wb", 9, mtime=0) as f:
        for line in lines:
            f.write((json.dumps(line, ensure_ascii=False, separators=(",", ":")) + "\n").encode())

    def having(key):
        return sum(key in line for line in lines)

    print(
        f"{len(lines)} replays: {having('final')} with another export, {having('error')} errors, "
        f"{having('varies')} vary with the hash seed"
    )


if __name__ == "__main__":
    if sys.argv[1] == "_worker":
        worker(sys.argv[2])
    else:
        main()
