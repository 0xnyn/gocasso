"""Run the recorded inputs of the relations group through the reference again.

    tools/fixtures/run relations/rerecord.py IN_DIR OUT_DIR

The script that generated the inputs was not kept, so they come from the
fixtures themselves: IN_DIR has reference.jsonl.gz and cidr.json, and OUT_DIR
gets the same files with the outcomes recorded anew. To add an input, append a
line with "step", "in" and an empty "want" to reference.jsonl.
"""

import contextlib
import copy
import gzip
import io
import ipaddress
import json
import os
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "oracle"))
import oracle  # noqa: E402

SEEDS = 6
OPTIONAL = ("original_graphdict_with_relations", "ambiguous_instance_refs")


def sort_graph(graph):
    return {k: sorted(graph[k]) for k in sorted(graph)}


def worker():
    with contextlib.redirect_stdout(io.StringIO()):
        cli = oracle.import_reference(oracle.DEFAULT_REFERENCE)
    steps = {
        "inject_data_source_nodes": cli.graphmaker.inject_data_source_nodes,
        "add_relations": cli.graphmaker.add_relations,
        "reverse_relations": cli.graphmaker.reverse_relations,
        "find_bidirectional_links": cli.helpers.find_bidirectional_links,
    }
    for line in sys.stdin:
        case = json.loads(line)
        with contextlib.redirect_stdout(io.StringIO()):
            try:
                t = steps[case["step"]](copy.deepcopy(case["in"]))
            except Exception as err:
                out = {"raises": type(err).__name__}
            else:
                out = {
                    "node_list": sorted(t["node_list"]),
                    "graphdict": sort_graph(t["graphdict"]),
                    "meta_data": t["meta_data"],
                }
                for key in OPTIONAL:
                    if key in t:
                        out[key] = sort_graph(t[key]) if isinstance(t[key], dict) else t[key]
                if "bidirectional_edges" in t:
                    out["bidirectional_edges"] = sorted(sorted(p) for p in t["bidirectional_edges"])
        print(json.dumps(out))


def steps(source, target):
    lines = gzip.open(source, "rt").read().splitlines()
    runs = []
    for seed in range(SEEDS):
        r = subprocess.run(
            [sys.executable, __file__, "_worker"],
            input="\n".join(lines) + "\n",
            capture_output=True,
            text=True,
            check=True,
            env={**os.environ, "PYTHONHASHSEED": str(seed)},
        )
        runs.append([json.loads(x) for x in r.stdout.splitlines()])
    changed = 0
    with gzip.GzipFile(target, "wb", 9, mtime=0) as f:
        for i, line in enumerate(lines):
            case = json.loads(line)
            want = []
            for run in runs:
                if run[i] not in want:
                    want.append(run[i])
            # Outcomes that these seeds do not show stay valid
            changed += any(w not in case["want"] for w in want)
            case["want"] = case["want"] + [w for w in want if w not in case["want"]]
            f.write((json.dumps(case, separators=(",", ":")) + "\n").encode())
    print(f"{len(lines)} cases, {changed} with an outcome that was not recorded")


def cidr(source, target):
    with contextlib.redirect_stdout(io.StringIO()):
        cli = oracle.import_reference(oracle.DEFAULT_REFERENCE)
    d = json.loads(source.read_text())

    def text(network):
        return None if network is None else str(network)

    def address(number):
        try:
            return ipaddress.ip_network(number, strict=False)
        except ValueError:
            return None

    networks = [cli.tfwrapper._cidr_network(v) for v in d["values"]]
    new = {
        "values": d["values"],
        "networks": [text(n) for n in networks],
        "overlaps": [
            [a is not None and b is not None and a.overlaps(b) for b in networks] for a in networks
        ],
        "numbers": d["numbers"],
        "addresses": [text(address(n)) for n in d["numbers"]],
    }
    target.write_text(json.dumps(new, ensure_ascii=False, separators=(",", ":")))
    print("cidr.json", "is unchanged" if new == d else "CHANGED")


if __name__ == "__main__":
    if sys.argv[1] == "_worker":
        worker()
    else:
        old, new = map(Path, sys.argv[1:])
        steps(old / "reference.jsonl.gz", new / "reference.jsonl.gz")
        cidr(old / "cidr.json", new / "cidr.json")
