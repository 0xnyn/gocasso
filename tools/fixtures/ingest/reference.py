"""Runs the ingest stage of the pinned reference on files, for comparison.

    tools/fixtures/run ingest/reference.py base OUT NAME=PLAN,GRAPH ...
    tools/fixtures/run ingest/reference.py base OUT --golden
    tools/fixtures/run ingest/reference.py redump IN OUT
    tools/fixtures/run ingest/reference.py compile OUT SOURCE [PLAN GRAPH]
    tools/fixtures/run ingest/reference.py terragrunt CASES OUT

base builds the base graph as process_pregenerated_source does up to the
parsing of the source, from Terraform's plan as JSON and its graph as DOT, or as
JSON if the name ends in .json. It writes one JSON object a line: name, and
either error or the keys of tfdata. redump loads a tfdata.json and writes it
again with export_tfdata. compile runs all of compile_tfdata on a tfdata.json, or
on plan files with their source, and writes what graphdata would. terragrunt calls pure functions of tgwrapper.py; see
internal/ingest/terragrunt/pyoracle_test.go.

One process does all cases. It never starts Terraform or Terragrunt.
"""

import contextlib
import io
import json
import os
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.dont_write_bytecode = True
sys.path.insert(0, str(ROOT / "reference" / "terravision-0.60"))

import modules.helpers as helpers  # noqa: E402
import modules.tfwrapper as tfwrapper  # noqa: E402

KEYS = (
    "graphdict",
    "meta_data",
    "node_list",
    "hidden",
    "original_graphdict",
    "original_metadata",
    "tfgraph",
)


def base(name, plan, graph):
    plandata = json.loads(Path(plan).read_text())
    if graph.endswith(".json"):
        graphdata = json.loads(Path(graph).read_text())
    else:
        graphdata = tfwrapper.convert_dot_to_json(graph)
    tfdata = {"codepath": [], "workdir": "/", "plandata": dict(plandata)}
    try:
        tfdata = tfwrapper.make_tf_data(tfdata, plandata, graphdata, "/")
        tfdata = tfwrapper.tf_makegraph(tfdata, False)
    except Exception as err:
        return {"name": name, "error": f"{type(err).__name__}: {err}"}
    return {"name": name, **{k: tfdata[k] for k in KEYS}}


def bases(out, args):
    if args == ["--golden"]:
        folder = ROOT / "testdata" / "golden"
        args = [
            f"{p.parent.relative_to(folder)}={p},{p.parent / 'tfgraph.json'}"
            for p in sorted(folder.glob("*/*/plan.json"))
        ]
    with open(out, "w") as handle:
        for arg in args:
            name, files = arg.split("=", 1)
            plan, graph = files.split(",")
            with contextlib.redirect_stdout(io.StringIO()):
                result = base(name, plan, graph)
            handle.write(json.dumps(result) + "\n")


def redump(source, out):
    out = Path(out).resolve()
    tfdata = json.loads(Path(source).read_text())
    with tempfile.TemporaryDirectory() as scratch:
        os.chdir(scratch)
        with contextlib.redirect_stdout(io.StringIO()):
            helpers.export_tfdata(tfdata)
        out.write_bytes(Path("tfdata.json").read_bytes())
        os.chdir("/")


def compile_all(out, source, *files):
    import importlib.metadata as metadata

    real = metadata.version
    metadata.version = lambda n: "0.60.0" if n == "terravision" else real(n)
    import terravision.terravision as cli

    out, source = Path(out).resolve(), str(Path(source).resolve())
    files = [str(Path(f).resolve()) for f in files]
    for name in [n for n in os.environ if n.startswith("TV_")]:
        del os.environ[name]
    with tempfile.TemporaryDirectory() as scratch:
        os.chdir(scratch)
        with contextlib.redirect_stdout(io.StringIO()):
            tfdata = cli.compile_tfdata(source, [], "default", False, "", *files)
            graph = cli.graphmaker.innermost_listings(tfdata)
        out.write_text(json.dumps(graph, indent=4, sort_keys=True))
        os.chdir("/")


def terragrunt(cases, out):
    import modules.tgwrapper as tg

    results = []
    for case in json.loads(Path(cases).read_text()):
        kind, args = case["function"], case["args"]
        with contextlib.redirect_stdout(io.StringIO()):
            if kind == "inject":
                deps = {k: tg._parse_tg_dependencies(v) for k, v in args["units"].items()}
                merged = tg._inject_dependency_refs(
                    {"graphdict": args["graph"]}, deps, args["resources"], args["root"]
                )
                result = merged["graphdict"]
            elif kind == "module_name":
                result = tg._module_name_from_path(*args)
            else:
                result = {
                    "dependencies": tg._parse_tg_dependencies,
                    "dependency_dirs": tg._scan_dependency_dirs,
                    "detect": tg.detect_terragrunt,
                    "type_hint": tg._find_resource_by_type_hint,
                    "merge": tg._merge_graphs,
                    "cache_dir": tg._find_terragrunt_cache_dir,
                    "hint": tg._get_init_error_hint,
                }[kind](*args)
        results.append(result)
    Path(out).write_text(json.dumps(results))


if __name__ == "__main__":
    command, *rest = sys.argv[1:]
    if command == "base":
        bases(rest[0], rest[1:])
    elif command == "redump":
        redump(*rest)
    elif command == "compile":
        compile_all(*rest)
    elif command == "terragrunt":
        terragrunt(*rest)
    else:
        raise SystemExit(__doc__)
