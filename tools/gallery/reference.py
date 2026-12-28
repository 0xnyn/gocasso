"""Draw with the reference (TerraVision) and record what it draws.

Development tool, not part of the product. Run it through ./reference, which
picks the oracle's environment. It needs Graphviz (dot, gvpr) on PATH.

    record   what the reference draws for every golden case and gallery graph:
             nodes with their box, boxes, arrows, labels, badges. Written to
             testdata/render/reference.json.gz, the oracle of internal/scene/build
    draw     the reference's own PNG files, for the side-by-side sheets

Positions are not recorded: gocasso has its own layout.
"""

from __future__ import annotations

import argparse
import contextlib
import gzip
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import traceback
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tools" / "oracle"))
import oracle  # noqa: E402

REFERENCE = oracle.DEFAULT_REFERENCE
GOLDEN = ROOT / "testdata" / "golden"
GRAPHS = ROOT / "testdata" / "graphs"
EPOCH = "1700000000"


def inputs() -> list[tuple[str, Path, Path | None]]:
    """(name, source, annotation file) of everything there is to draw."""
    found = []
    for case in sorted(GOLDEN.glob("*/*/input.tfdata.json")):
        found.append((f"golden/{case.parent.parent.name}/{case.parent.name}", case, None))
    for graph in sorted(GRAPHS.glob("*/*.tvg.json")):
        name = graph.name.removesuffix(".tvg.json")
        notes = REFERENCE / "examples" / "graphs" / f"{name}.annotations.yml"
        found.append((f"{graph.parent.name}/{name}", graph,
                      notes if graph.parent.name == "gallery" and notes.exists() else None))
    return found


def load():
    import importlib.metadata as metadata

    # The checkout is not installed, and the reference asks for its version.
    real = metadata.version
    version = oracle.describe_reference(REFERENCE)["version"]
    metadata.version = lambda name: version if name == "terravision" else real(name)
    sys.path.insert(0, str(REFERENCE))
    import terravision.terravision as tv
    from modules import drawing, graphmaker, helpers

    return tv, drawing, graphmaker, helpers


def compile_state(tv, graphmaker, source: Path, notes: Path | None, simplified: bool):
    data = tv.compile_tfdata(str(source), [], "default", False, str(notes or ""))
    if simplified:
        graphmaker.simplify_graphdict(data)
    return data


def record_one(job):
    name, source, notes, simplified = job
    log = io.StringIO()
    work = tempfile.mkdtemp(prefix="reference-")
    os.chdir(work)
    os.environ["SOURCE_DATE_EPOCH"] = EPOCH
    try:
        with contextlib.redirect_stdout(log):
            tv, drawing, graphmaker, helpers = load()
            data = compile_state(tv, graphmaker, source, notes, simplified)
            found = {"labels": labels(helpers, data)}
            helpers.USE_TF_NAMES = helpers.USE_RESOURCE_NAMES = False
            helpers._RESOURCE_ORIGINAL_META = data.get("original_metadata")
            _, before, after = drawing._build_diagram(data, "out", "SOURCE", "png", False)
            laid_out = json.loads(subprocess.run(
                ["neato", "-n2", "-Tjson0", str(after)], check=True, capture_output=True).stdout)
        found |= drawn(laid_out, data)
        found["links"] = sorted(data.get("group_links_drawn") or [])
        found["hidden"] = data["hidden"]
        found["legend"] = [
            {k: str(v) for k, v in e.items()} for e in data.get("flow_legend_entries") or []
        ]
        found["warnings"] = re.findall(r"WARNING: (.*)", re.sub("\x1b\\[[0-9;]*m", "", log.getvalue()))
        return name + ("+simplified" if simplified else ""), found
    except BaseException:  # noqa: BLE001 - sys.exit too
        return name + ("+simplified" if simplified else ""), {"error": traceback.format_exc(limit=-3)}


def labels(helpers, data):
    """Every label mode for every node, as a card and as a caption."""
    names = sorted(set(data["graphdict"]).union(*data["graphdict"].values()))
    helpers._RESOURCE_ORIGINAL_META = data.get("original_metadata")
    out = {}
    for name in names:
        row = [helpers.get_cidr_label(name, data)]
        for tf, res in ((False, False), (True, False), (False, True)):
            helpers.USE_TF_NAMES, helpers.USE_RESOURCE_NAMES = tf, res
            for group in (False, True):
                try:
                    row.append(helpers.node_label(name, data, is_group=group))
                except Exception as err:  # noqa: BLE001
                    row.append({"raises": type(err).__name__})
        out[name] = row
    return out


def drawn(graph, data):
    objects = {o["_gvid"]: o for o in graph["objects"]}
    boxes = data.get("cluster_id_map") or {}
    parent = {}
    size = lambda o: len(o.get("nodes") or []) + 1000 * len(o.get("subgraphs") or [])  # noqa: E731

    def visit(ident, above):
        o = objects[ident]
        is_box = o["name"].startswith("cluster")
        for child in o.get("subgraphs") or []:
            if is_box and objects[child]["name"].startswith("cluster"):
                parent[child] = ident
        for child in o.get("nodes") or []:
            # A node is listed in every box around it; the innermost is the
            # one that no other of them is nested in.
            if is_box and (child not in parent or inside(ident, parent[child])):
                parent[child] = ident

    def inside(box, of):
        while box is not None:
            if box == of:
                return True
            box = parent.get(box)
        return False

    ids = [i for i, o in objects.items() if o["name"].startswith("cluster")]
    for ident in ids:  # nesting of boxes first
        for child in objects[ident].get("subgraphs") or []:
            if objects[child]["name"].startswith("cluster"):
                parent[child] = ident
    for ident in ids:
        visit(ident, None)

    def title(ident):
        if ident is None:
            return ""
        name = objects[ident]["name"]
        return boxes.get(name, "cloud")

    out = {"nodes": [], "boxes": [], "arrows": []}
    resource = {}
    for ident, o in objects.items():
        if ident in ids:
            out["boxes"].append({"name": title(ident), "class": o["name"].split("_", 1)[1].split(".")[0],
                                 "parent": title(parent.get(ident))})
        elif "tf_resource_name" in o:
            resource[ident] = o["tf_resource_name"]
            node = {"name": o["tf_resource_name"], "parent": title(parent.get(ident))}
            if o.get("_edgenode"):
                node["edge"] = True
            if o.get("_badgenode"):
                node["badge"] = True
            if o.get("_flowsteps"):
                node["steps"], node["colors"] = o["_flowsteps"], o["_flowcolors"]
            out["nodes"].append(node)
    for e in graph.get("edges") or []:
        if e["tail"] not in resource or e["head"] not in resource:
            continue
        kind = "group" if e.get("_grouplink") else "box" if e.get("_boxlink") else ""
        arrow = {"from": resource[e["tail"]], "to": resource[e["head"]], "dir": e.get("dir", "")}
        if e.get("style") == "invis" and "dir" not in e:
            continue  # holds a grid together
        if kind:
            arrow["kind"] = kind
            for end, key in (("from", "ltail"), ("to", "lhead")):
                if e.get(key):
                    arrow[end] = boxes[e[key]]
        for key, attr in (("style", "style"), ("text", "_edgetext"), ("steps", "_flowsteps"),
                          ("colors", "_flowcolors"), ("count", "_boxlink")):
            if e.get(attr):
                arrow[key] = e[attr]
        out["arrows"].append(arrow)
    return out


def command_record(args) -> int:
    jobs = [(n, s, a, simplified) for n, s, a in inputs() if args.only in n for simplified in (False, True)]
    with ProcessPoolExecutor(args.jobs, max_tasks_per_child=1) as pool:
        found = dict(pool.map(record_one, jobs))
    failed = {k: v["error"] for k, v in found.items() if "error" in v}
    for name, error in failed.items():
        print(name, error, file=sys.stderr)
    value = {"reference": oracle.describe_reference(REFERENCE)["commit"], "cases": found}
    text = json.dumps(value, ensure_ascii=False, separators=(",", ":"), sort_keys=True)
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_bytes(gzip.compress(text.encode(), mtime=0))
    print(f"{len(found)} cases, {len(failed)} failed, {out.stat().st_size} bytes", file=sys.stderr)
    return 0


def draw_one(job):
    name, source, notes, simplified, out, scale = job
    target = Path(out) / (name.replace("/", "-") + ("+simplified" if simplified else "") + ".png")
    work = Path(tempfile.mkdtemp(prefix="reference-"))
    os.chdir(work)
    os.environ["SOURCE_DATE_EPOCH"] = EPOCH
    with contextlib.redirect_stdout(io.StringIO()):
        tv, drawing, graphmaker, helpers = load()
        data = compile_state(tv, graphmaker, source, notes, simplified)
        helpers._RESOURCE_ORIGINAL_META = data.get("original_metadata")
        _, _, after = drawing._build_diagram(data, "out", source.name, "png", False)
    subprocess.run(["neato", "-n2", "-Tpng", f"-Gdpi={scale}", "-o", str(target), str(after)], check=True)
    return name


def command_draw(args) -> int:
    out = Path(args.out).resolve()
    out.mkdir(parents=True, exist_ok=True)
    jobs = [(n, s, a, args.simplified, str(out), args.dpi) for n, s, a in inputs() if re.search(args.only, n)]
    with ProcessPoolExecutor(args.jobs, max_tasks_per_child=1) as pool:
        for name in pool.map(draw_one, jobs):
            print(name)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(required=True)
    record = commands.add_parser("record")
    record.add_argument("-o", "--out", default=str(ROOT / "testdata/render/reference.json.gz"))
    record.set_defaults(run=command_record)
    draw = commands.add_parser("draw")
    draw.add_argument("-o", "--out", required=True)
    draw.add_argument("--dpi", type=int, default=36)
    draw.add_argument("--simplified", action="store_true")
    draw.set_defaults(run=command_draw)
    for command in (record, draw):
        command.add_argument("--only", default="", help="part of the name (record) or pattern (draw)")
        command.add_argument("-j", "--jobs", type=int, default=6)
    args = parser.parse_args()
    return args.run(args)


if __name__ == "__main__":
    sys.exit(main())
