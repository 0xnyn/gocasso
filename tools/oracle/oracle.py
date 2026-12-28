#!/usr/bin/env python
"""Replay the pinned TerraVision reference in-process and record its state.

Development tool, not part of the product. See README.md.

The reference checkout is never modified: every hook is a wrapper installed
from outside, bytecode writing is off, and the replay runs in a scratch
directory. The step list is read from the reference's own source
(``_enrich_graph_data``), so it cannot drift from the code being run.
"""

from __future__ import annotations

import argparse
import ast
import contextlib
import copy
import functools
import hashlib
import io
import json
import os
import random
import re
import subprocess
import sys
import tempfile
import traceback
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Tuple

ROOT = Path(__file__).resolve().parents[2]
DEFAULT_REFERENCE = ROOT / "reference" / "terravision-0.60"
FORMAT = 1

SHUFFLE_MODES = ("keys", "lists", "graph", "meta", "all")


# --------------------------------------------------------------------------
# Serialisation
# --------------------------------------------------------------------------


def encode(value: Any) -> Any:
    """JSON-ready copy that keeps dict order and makes sets explicit.

    Sets have no order in Python, so they are written sorted, as
    ``{"$set": [...]}``. Anything unexpected raises rather than being
    silently stringified.
    """
    if value is None or isinstance(value, (bool, int, float, str)):
        return value
    if isinstance(value, dict):
        out = {}
        for key, item in value.items():
            if not isinstance(key, str):
                raise TypeError(f"non-string key {key!r}")
            out[key] = encode(item)
        return out
    if isinstance(value, (list, tuple)):
        return [encode(v) for v in value]
    if isinstance(value, (set, frozenset)):
        return {"$set": sorted((encode(v) for v in value), key=compact)}
    if isinstance(value, Path):
        return str(value)
    raise TypeError(f"cannot record a {type(value).__name__}")


def compact(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def dumps(value: Any) -> str:
    """One-space indent: diffable, and much smaller than upstream's four."""
    return json.dumps(value, ensure_ascii=False, indent=1) + "\n"


def sha256(data: Any) -> str:
    if isinstance(data, str):
        data = data.encode()
    return hashlib.sha256(data).hexdigest()


# --------------------------------------------------------------------------
# Loading the reference
# --------------------------------------------------------------------------


def git(reference: Path, *args: str) -> str:
    result = subprocess.run(
        ["git", "-C", str(reference), *args], capture_output=True, text=True
    )
    return result.stdout.strip()


def describe_reference(reference: Path) -> Dict[str, Any]:
    text = (reference / "pyproject.toml").read_text()
    version = re.search(r'^version = "([^"]+)"', text, re.M).group(1)
    pinned = re.search(r'python-hcl2\s*=\s*"[^0-9]*([\d.]+)"', text) or re.search(
        r'"python-hcl2[^0-9"]*([\d.]+)"', text
    )
    return {
        "version": version,
        "commit": git(reference, "rev-parse", "HEAD"),
        "dirty": bool(git(reference, "status", "--porcelain")),
        "python_hcl2_pinned": pinned.group(1) if pinned else None,
    }


def step_list(reference: Path) -> List[Tuple[str, str]]:
    """(module, function) of each enrichment step, from the reference source."""
    source = (reference / "terravision" / "terravision.py").read_text()
    for node in ast.walk(ast.parse(source)):
        if isinstance(node, ast.FunctionDef) and node.name == "_enrich_graph_data":
            for stmt in node.body:
                if (
                    isinstance(stmt, ast.Assign)
                    and getattr(stmt.targets[0], "id", "") == "steps"
                ):
                    return [_step_name(e) for e in stmt.value.elts]
    raise SystemExit("cannot find the step list in the reference")


def _step_name(element: ast.expr) -> Tuple[str, str]:
    if isinstance(element, ast.Lambda):
        element = element.body.func
    return element.value.id, element.attr


def import_reference(reference: Path):
    """Import the reference's CLI module without installing it."""
    import importlib.metadata as metadata

    sys.dont_write_bytecode = True
    sys.path.insert(0, str(reference))
    real_version = metadata.version
    version = describe_reference(reference)["version"]
    metadata.version = lambda name: (
        version if name == "terravision" else real_version(name)
    )
    import terravision.terravision as cli

    if not Path(cli.__file__).resolve().is_relative_to(reference.resolve()):
        raise SystemExit(f"imported the wrong terravision: {cli.__file__}")
    return cli


# --------------------------------------------------------------------------
# Recording
# --------------------------------------------------------------------------


class Recorder:
    """Keeps one snapshot per step; a key is stored only when it changed.

    ``graphdict`` is always stored. For any other key, the value after step N
    is the one in the latest file at or before N that holds it, else the
    input's.
    """

    def __init__(self, initial: Dict[str, Any]):
        self.last = {k: compact(encode(v)) for k, v in initial.items()}
        self.records: List[Dict[str, Any]] = []

    def snap(self, name: str, tfdata: Dict[str, Any]) -> None:
        state, changed = {}, []
        for key, value in tfdata.items():
            encoded = encode(value)
            text = compact(encoded)
            if self.last.get(key) != text:
                changed.append(key)
                self.last[key] = text
                state[key] = encoded
            elif key == "graphdict":
                state[key] = encoded
        removed = [k for k in self.last if k not in tfdata]
        for key in removed:
            del self.last[key]
        self.records.append(
            {"step": name, "changed": changed, "removed": removed, "state": state}
        )


def _install_hooks(cli, steps: List[Tuple[str, str]], recorder: Recorder) -> None:
    depth = [0]

    def wrap(module: Any, attr: str) -> None:
        original = getattr(module, attr)

        # functools.wraps keeps __name__, which the reference reads. Steps
        # also call each other (create_multiple_resources runs the
        # cross-subnet cleanup), so only the outermost call is recorded.
        @functools.wraps(original)
        def hooked(*args: Any, **kwargs: Any) -> Any:
            depth[0] += 1
            try:
                result = original(*args, **kwargs)
            finally:
                depth[0] -= 1
            if depth[0] == 0:
                recorder.snap(attr, result)
            return result

        setattr(module, attr, hooked)

    for module_name, attr in steps:
        wrap(getattr(cli, module_name), attr)

    enrich = cli._enrich_graph_data

    @functools.wraps(enrich)
    def enrich_hooked(tfdata: Dict[str, Any], *args: Any, **kwargs: Any) -> Any:
        recorder.snap("loaded", tfdata)
        return enrich(tfdata, *args, **kwargs)

    cli._enrich_graph_data = enrich_hooked


def rebuild_base(cli, tfdata: Dict[str, Any]) -> Dict[str, Any]:
    """The base graph current code builds from the plan and terraform graph."""
    fresh = {
        "codepath": tfdata.get("codepath"),
        "workdir": tfdata.get("workdir"),
        "plandata": copy.deepcopy(tfdata["plandata"]),
        "tf_resources_created": copy.deepcopy(tfdata["plandata"]["resource_changes"]),
        "tfgraph": copy.deepcopy(tfdata["tfgraph"]),
    }
    fresh = cli.tfwrapper.tf_makegraph(fresh, False)
    return {
        "graphdict": encode(fresh["original_graphdict"]),
        "meta_data": encode(fresh["original_metadata"]),
        "node_list": encode(fresh["node_list"]),
        "hidden": encode(fresh["hidden"]),
    }


def recorded_base(tfdata: Dict[str, Any]) -> Dict[str, Any]:
    return {
        "graphdict": tfdata["original_graphdict"],
        "meta_data": tfdata["original_metadata"],
        "node_list": tfdata["node_list"],
        "hidden": tfdata.get("hidden"),
    }


def use_base(tfdata: Dict[str, Any], base: Dict[str, Any]) -> None:
    tfdata["original_graphdict"] = base["graphdict"]
    tfdata["original_metadata"] = base["meta_data"]
    tfdata["node_list"] = base["node_list"]


def shuffle_base(tfdata: Dict[str, Any], mode: str, seed: int) -> None:
    """Reorder the base graph; the content stays the same."""
    rng = random.Random(seed)

    def reorder(d: Dict[str, Any]) -> Dict[str, Any]:
        keys = list(d)
        rng.shuffle(keys)
        return {k: d[k] for k in keys}

    graph = tfdata["original_graphdict"]
    if mode in ("keys", "graph", "all"):
        graph = reorder(graph)
    if mode in ("lists", "graph", "all"):
        graph = {k: rng.sample(v, len(v)) for k, v in graph.items()}
    tfdata["original_graphdict"] = graph
    if mode in ("meta", "all"):
        tfdata["original_metadata"] = reorder(tfdata["original_metadata"])
        rng.shuffle(tfdata["node_list"])


def run_job(job: Dict[str, Any]) -> Dict[str, Any]:
    """Runs in its own interpreter: the reference keeps global state."""
    reference = Path(job["reference"])
    # TV_AGENTCORE, TV_MAX_NODES, TV_TIMEOUT_MINUTES... would change the result
    for name in [n for n in os.environ if n.startswith("TV_")]:
        del os.environ[name]
    raw = Path(job["input"]).read_bytes()
    out: Dict[str, Any] = {"input_sha256": sha256(raw), "error": None}
    log = io.StringIO()
    with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
        cli = import_reference(reference)
        tfdata = json.loads(raw)
        out["recorded_base"] = recorded_base(tfdata)
        try:
            out["rebuilt_base"] = rebuild_base(cli, tfdata)
        except Exception as err:  # reported, not fatal: replay still works
            out["rebuilt_base"] = None
            out["rebuild_error"] = f"{type(err).__name__}: {err}"
        if job["what"] == "base":
            return out

        if job.get("base") == "rebuilt":
            if out["rebuilt_base"] is None:
                raise SystemExit(out["rebuild_error"])
            use_base(tfdata, copy.deepcopy(out["rebuilt_base"]))
        if job.get("shuffle"):
            shuffle_base(tfdata, job["shuffle"], job["seed"])

        recorder = Recorder(tfdata)
        _install_hooks(cli, step_list(reference), recorder)
        with tempfile.TemporaryDirectory() as scratch:
            os.chdir(scratch)
            source = Path(scratch) / "replay-tfdata.json"
            source.write_text(json.dumps(tfdata))
            if job.get("unalias"):
                _unalias(cli)
            try:
                result = cli.compile_tfdata(str(source), [], "default", True)
                recorder.snap("sort_graphdict", result)
                exported = cli.graphmaker.innermost_listings(result)
                # As the graphdata command writes it (indent 4, sorted keys)
                out["final"] = json.dumps(exported, indent=4, sort_keys=True)
            except Exception as err:
                cause = err.__cause__ or err
                out["error"] = f"{type(cause).__name__}: {cause}"
                out["traceback"] = "".join(traceback.format_exception(cause))
            finally:
                os.chdir("/")
    out["steps"] = recorder.records
    plain = re.sub(r"\x1b\[[0-9;]*m", "", log.getvalue())
    out["warnings"] = [
        line.strip() for line in plain.splitlines() if "WARNING" in line
    ]
    return out


def _unalias(cli) -> None:
    """Load as a live run would: original_* are deep copies of the graph.

    The reference's replay loader copies only the outer dicts, so the lists
    in original_graphdict are the very lists enrichment edits.
    """
    load = cli.tfwrapper.load_json_source

    def loaded(source: str) -> Dict[str, Any]:
        tfdata = load(source)
        for key, original in (
            ("graphdict", "original_graphdict"),
            ("meta_data", "original_metadata"),
        ):
            tfdata[key] = copy.deepcopy(tfdata[original])
        return tfdata

    cli.tfwrapper.load_json_source = loaded


# --------------------------------------------------------------------------
# Parent side
# --------------------------------------------------------------------------


def run_isolated(job: Dict[str, Any], hash_seed: str = "0") -> Dict[str, Any]:
    env = {**os.environ, "PYTHONHASHSEED": hash_seed, "PYTHONDONTWRITEBYTECODE": "1"}
    env.pop("PYTHONPATH", None)
    result = subprocess.run(
        [sys.executable, str(Path(__file__).resolve()), "_worker"],
        input=json.dumps(job),
        capture_output=True,
        text=True,
        env=env,
    )
    if result.returncode:
        raise RuntimeError(f"{job['input']}: {result.stderr.strip()[-2000:]}")
    return json.loads(result.stdout)


def make_job(reference: Path, source: Path, **extra: Any) -> Dict[str, Any]:
    return {
        "reference": str(reference.resolve()),
        "input": str(source.resolve()),
        "what": "replay",
        **extra,
    }


def environment(reference: Path) -> Dict[str, Any]:
    from importlib.metadata import version

    info = describe_reference(reference)
    installed = version("python-hcl2")
    if info["python_hcl2_pinned"] != installed:
        raise SystemExit(
            f"reference {info['version']} pins python-hcl2 "
            f"{info['python_hcl2_pinned']}, this environment has {installed}. "
            "Use ./oracle, which picks the matching environment."
        )
    return {
        "reference": {k: info[k] for k in ("version", "commit", "dirty")},
        "python": ".".join(map(str, sys.version_info[:3])),
        "python_hcl2": installed,
    }


def write_replay(
    result: Dict[str, Any],
    env: Dict[str, Any],
    out: Path,
    input_name: str,
    steps_dir: str = "steps",
    final_name: str = "oracle-final.json",
    manifest_name: str = "manifest.json",
    base: str = "recorded",
) -> Dict[str, Any]:
    """Write one file per step, the final graph and a manifest."""
    folder = out / steps_dir
    folder.mkdir(parents=True, exist_ok=True)
    for old in folder.glob("[0-9][0-9]-*.json"):
        old.unlink()
    listing = []
    for number, record in enumerate(result["steps"]):
        name = f"{number:02d}-{record['step']}.json"
        text = dumps(
            {
                "step": record["step"],
                "changed": record["changed"],
                "removed": record["removed"],
                "state": record["state"],
            }
        )
        (folder / name).write_text(text)
        graph = record["state"]["graphdict"]
        listing.append(
            {
                "file": f"{steps_dir}/{name}",
                "step": record["step"],
                "changed": record["changed"],
                "nodes": len(graph),
                "edges": sum(len(v) for v in graph.values()),
                "sha256": sha256(text),
            }
        )
    manifest = {
        "format": FORMAT,
        **env,
        "input": {"name": input_name, "sha256": result["input_sha256"]},
        "base": base,
        "steps": listing,
        "final": None,
        "error": result["error"],
        "warnings": result["warnings"],
    }
    if result.get("final") is not None:
        (out / final_name).write_text(result["final"])
        manifest["final"] = {"file": final_name, "sha256": sha256(result["final"])}
    (out / manifest_name).write_text(dumps(manifest))
    return manifest


def parallel(function: Callable, items: List[Any], workers: Optional[int] = None):
    with ThreadPoolExecutor(workers or int(os.environ.get("ORACLE_WORKERS", 0)) or max(1, (os.cpu_count() or 2) - 2)) as pool:
        return list(pool.map(function, items))


def case_name(path: Path) -> str:
    return path.name.removesuffix(".json").removesuffix("-tfdata")


# --------------------------------------------------------------------------
# Command line
# --------------------------------------------------------------------------


def main() -> None:
    if sys.argv[1:] == ["_worker"]:
        # Real stdout is kept for the result; run_job redirects everything
        # the reference prints
        stdout = sys.stdout
        result = run_job(json.load(sys.stdin))
        stdout.write(compact(result))
        return

    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--reference", type=Path, default=DEFAULT_REFERENCE)
    commands = parser.add_subparsers(dest="command", required=True)

    replay = commands.add_parser("replay", help="replay one tfdata.json")
    replay.add_argument("input", type=Path)
    replay.add_argument("-o", "--out", type=Path, required=True)
    every = commands.add_parser("all", help="replay every *-tfdata.json in a folder")
    every.add_argument("--fixtures", type=Path, help="default: the reference's own")
    every.add_argument("-o", "--out", type=Path, required=True)
    for sub in (replay, every):
        sub.add_argument(
            "--base",
            choices=("recorded", "rebuilt"),
            default="recorded",
            help="start from the recorded base graph, or rebuild it from the plan",
        )
        sub.add_argument("--shuffle", choices=SHUFFLE_MODES)
        sub.add_argument("--seed", type=int, default=1)
        sub.add_argument("--unalias", action="store_true", help=_unalias.__doc__)

    base = commands.add_parser("base", help="write the pre-enrichment base graph")
    base.add_argument("input", type=Path)
    base.add_argument("-o", "--out", type=Path, required=True)
    commands.add_parser("steps", help="list the reference's enrichment steps")
    args = parser.parse_args()

    if args.command == "steps":
        for number, (module, name) in enumerate(step_list(args.reference), 1):
            print(f"{number:02d} {module}.{name}")
        return

    env = environment(args.reference)
    if args.command == "base":
        result = run_isolated(make_job(args.reference, args.input, what="base"))
        args.out.mkdir(parents=True, exist_ok=True)
        (args.out / "base.json").write_text(dumps(result["recorded_base"]))
        rebuilt = result["rebuilt_base"]
        if rebuilt is None:
            print(f"cannot rebuild: {result['rebuild_error']}")
            sys.exit(1)
        (args.out / "base.rebuilt.json").write_text(dumps(rebuilt))
        same = all(
            rebuilt[k] == result["recorded_base"][k] for k in ("graphdict", "meta_data")
        )
        print(f"recorded base {'matches' if same else 'DIFFERS FROM'} a rebuild")
        return

    def one(source: Path, out: Path) -> str:
        result = run_isolated(
            make_job(
                args.reference,
                source,
                base=args.base,
                shuffle=args.shuffle,
                seed=args.seed,
                unalias=args.unalias,
            )
        )
        manifest = write_replay(result, env, out, source.name, base=args.base)
        status = manifest["error"] or "ok"
        verdict = ""
        for name in (f"expected-{case_name(source)}", f"{case_name(source)}-expected"):
            expected = source.parent / f"{name}.json"
            if expected.exists() and result.get("final"):
                same = json.loads(expected.read_text()) == json.loads(result["final"])
                verdict = "equals expected" if same else "DIFFERS from expected"
        return f"{case_name(source):32} {len(result['steps']):3} files  {status}  {verdict}"

    if args.command == "replay":
        print(one(args.input, args.out))
    else:
        folder = args.fixtures or args.reference / "tests" / "json"
        sources = sorted(folder.glob("*-tfdata.json"))
        for line in parallel(lambda s: one(s, args.out / case_name(s)), sources):
            print(line)


if __name__ == "__main__":
    main()
