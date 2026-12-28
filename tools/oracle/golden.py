#!/usr/bin/env python
"""Import upstream's replayable fixtures into testdata/golden.

    ./oracle golden import   scrub, replay, verify and write every case
    ./oracle golden probe    order-sensitivity probe; updates case.yaml, index
    ./oracle golden check    re-run every imported case; exit 1 on any drift

See README.md. Original account IDs and home folders are never printed or
written: only placeholders reach the repository.
"""

from __future__ import annotations

import argparse
import json
import re
import shutil
import sys
from collections import Counter
from pathlib import Path
from typing import Any, Dict, List, Tuple

import yaml

import oracle as o

GOLDEN = o.ROOT / "testdata" / "golden"
PLANS = o.ROOT / "testdata" / "plans"
SEEDS = (1, 2, 3, 4, 5)
PROBE_MODES = ("keys", "lists", "graph", "meta")

# Raw plan + graph pairs: case -> (plan, graph, Terraform source folder)
PLAN_PAIRS = {
    "bastion": ("json/bastion-plan.json", "json/bastion-graph.dot", None),
    "glue_catalog_planfile": (
        "fixtures/aws_terraform/glue_catalog_planfile/plan.json",
        "fixtures/aws_terraform/glue_catalog_planfile/graph.dot",
        "fixtures/aws_terraform/glue_catalog_planfile",
    ),
    "hybrid_network": (
        "fixtures/aws_terraform/hybrid_network/plan.json",
        "fixtures/aws_terraform/hybrid_network/graph.dot",
        "fixtures/aws_terraform/hybrid_network",
    ),
}

# --------------------------------------------------------------------------
# Scrubbing
# --------------------------------------------------------------------------

# Obvious placeholders already in the corpus
_NOT_ACCOUNTS = {"123456789012", "123456789123", "000000000000", "111111111111"}
_ACCOUNT = re.compile(r"(?<![0-9A-Za-z.])\d{12}(?![0-9A-Za-z])")
_PRINCIPAL = re.compile(r"\b(AROA|AIDA|AKIA|ASIA)[A-Z0-9]{16,17}\b(:[\w.@-]+)?")
_CANONICAL = re.compile(r"(?<![0-9a-f])[0-9a-f]{64}(?![0-9a-f])")
_AZURE_ID = re.compile(
    r"(?:subscriptions/|(?:subscription_id|tenant_id)\W{1,8})"
    r"([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})"
)
_SSO = re.compile(r"(AWSReservedSSO_\w+?_)[0-9a-f]{16}/[\w.@-]+")
# Names of a real project. They are found by where they stand, so that they are
# not in this file either: the project by its private DNS zone, which every
# other name is made of.
_PROJECT = re.compile(r"\bsandbox\.([a-z]+-[a-z]+)\.ai\b")
_EMAIL = re.compile(r"(?<![\w.+-])([\w.+]+)-\w+@(?!example\.)[\w-]+(?:\.[\w-]+)+")
_KEY = re.compile(
    r"(?::key/|:secret:rds!db-)([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})"
)
_PUBLIC_IP = re.compile(r'"public_ip": *"(\d{1,3}(?:\.\d{1,3}){3})"')
_RDS_HOST = re.compile(r"\.([a-z0-9]{12})(?=\.[a-z0-9-]+\.rds\.amazonaws\.)")
_ELB_HOST = re.compile(r"-(\d{8,10})(?=\.[a-z0-9-]+\.elb\.amazonaws\.)")
PROJECT = "gocasso-demo"


class Scrubber:
    """Text-level replacement, so formatting and key order are untouched.

    IDs are numbered in ascending order over the whole corpus: the same ID
    gets the same placeholder in every file, a re-import gives the same
    result, and placeholders sort as the originals did.
    """

    def __init__(self, corpus: List[str]):
        def collect(pattern, group=0):
            return sorted({m.group(group) for t in corpus for m in pattern.finditer(t)})

        accounts = [a for a in collect(_ACCOUNT) if a not in _NOT_ACCOUNTS]
        self.accounts = {a: f"{100000000000 + n}" for n, a in enumerate(accounts, 1)}
        principals = sorted({p.split(":")[0] for p in collect(_PRINCIPAL)})
        self.principals = {
            p: p[:4] + "EXAMPLE" + str(n).zfill(len(p) - 11)
            for n, p in enumerate(principals, 1)
        }
        self.canonical = {
            c: str(n).zfill(64) for n, c in enumerate(collect(_CANONICAL), 1)
        }
        self.azure = {
            a: f"00000000-0000-0000-0000-{n:012d}"
            for n, a in enumerate(collect(_AZURE_ID, 1), 1)
        }
        # Longer first, so that no name is replaced inside another
        names = {p + ".ai": f"{PROJECT}.example.com" for p in collect(_PROJECT, 1)}
        names |= {p: PROJECT for p in collect(_PROJECT, 1)}
        if len(names) > 2:
            raise SystemExit("more than one project: they need different names")
        names |= {
            a: f"00000000-0000-4000-8000-{n:012d}"
            for n, a in enumerate(collect(_KEY, 1), 1)
        }
        hosts = enumerate(collect(_RDS_HOST, 1) + collect(_ELB_HOST, 1), 1)
        names |= {h: str(n).zfill(len(h)) for n, h in hosts}
        self.names = dict(sorted(names.items(), key=lambda x: (-len(x[0]), x[0])))
        # RFC 5737, in the order of the originals as text
        addresses = {i: f"203.0.113.{n}" for n, i in enumerate(collect(_PUBLIC_IP, 1), 1)}
        self.addresses = {
            re.compile(rf"(?<![\d.]){re.escape(i)}(?![\d.])"): new
            for i, new in addresses.items()
        }
        self.counts: Counter = Counter()

    def __call__(self, text: str) -> str:
        def swap(kind: str, replace):
            def inner(match: re.Match) -> str:
                new = replace(match)
                if new != match.group():
                    self.counts[kind] += 1
                return new

            return inner

        text = _SSO.sub(swap("sso", lambda m: m[1] + "0" * 16 + "/dev"), text)
        text = _PRINCIPAL.sub(
            swap(
                "principal",
                lambda m: self.principals[m[0].split(":")[0]]
                + (":dev" if m[2] else ""),
            ),
            text,
        )
        text = _ACCOUNT.sub(
            swap("account", lambda m: self.accounts.get(m[0], m[0])), text
        )
        text = _CANONICAL.sub(swap("canonical", lambda m: self.canonical[m[0]]), text)
        for old, new in self.azure.items():
            self.counts["azure"] += text.count(old)
            text = text.replace(old, new)
        for old, new in self.names.items():
            self.counts["name"] += text.count(old)
            text = text.replace(old, new)
        for pattern, new in self.addresses.items():
            text = pattern.sub(swap("address", lambda m, new=new: new), text)
        text = _EMAIL.sub(swap("email", lambda m: m[1] + "@example.com"), text)
        text = re.sub(r"/Users/[\w.-]+", swap("home", lambda m: "/Users/dev"), text)
        # /home/bastion is inside the EC2 user data, not a developer's folder
        text = re.sub(
            r"/home/(?!bastion\b)[\w.-]+/git",
            swap("home", lambda m: "/home/dev/git"),
            text,
        )
        text = re.sub(
            r"/var/folders/\w+/\w+",
            swap("tmp", lambda m: "/var/folders/xx/scrubbed"),
            text,
        )
        return re.sub(r"/tmp/tmp\w{8}", swap("tmp", lambda m: "/tmp/tmpscrubbed"), text)


def shape(value: Any) -> Any:
    """Sizes only: detects a scrub that merged two dict keys."""
    if isinstance(value, dict):
        return [len(value), [shape(v) for v in value.values()]]
    if isinstance(value, list):
        return [shape(v) for v in value]
    return type(value).__name__


# --------------------------------------------------------------------------
# Comparison
# --------------------------------------------------------------------------


def canonical(graph: Dict[str, List[str]]) -> str:
    """A graph's content without its order; duplicates still count."""
    return json.dumps({k: sorted(v) for k, v in graph.items()}, sort_keys=True)


def unordered(value: Any) -> Any:
    """Any value without the order of its keys and lists; duplicates count."""
    if isinstance(value, dict):
        return {k: unordered(value[k]) for k in sorted(value)}
    if isinstance(value, list):
        return sorted((unordered(v) for v in value), key=o.compact)
    return value


def first_divergence(a: Dict[str, Any], b: Dict[str, Any]) -> str:
    """First step whose graph content (not order) differs, or ""."""
    for number, (x, y) in enumerate(zip(a["steps"], b["steps"])):
        if canonical(x["state"]["graphdict"]) != canonical(y["state"]["graphdict"]):
            return f"{number:02d}-{x['step']}"
    return ""


def diff_nodes(a: Dict[str, List[str]], b: Dict[str, List[str]]) -> List[str]:
    return sorted(
        k
        for k in set(a) | set(b)
        if k not in a or k not in b or sorted(a[k]) != sorted(b[k])
    )


def base_difference(recorded: Dict[str, Any], rebuilt: Dict[str, Any]) -> Dict:
    """How a rebuilt base graph differs from the recorded one."""
    out: Dict[str, Any] = {}
    a, b = recorded["graphdict"], rebuilt["graphdict"]
    if a != b:
        out["nodes_only_recorded"] = sorted(set(a) - set(b))
        out["nodes_only_rebuilt"] = sorted(set(b) - set(a))
        out["nodes_with_other_links"] = [
            k for k in diff_nodes(a, b) if k in a and k in b
        ]
        order_only = canonical(a) == canonical(b)
        if order_only:
            out["order_only"] = True
    elif list(a) != list(b):
        out["key_order"] = True
    ma, mb = recorded["meta_data"], rebuilt["meta_data"]
    changed = [k for k in ma if k in mb and ma[k] != mb[k]]
    if changed:
        out["nodes_with_other_metadata"] = sorted(changed)
    return out


# --------------------------------------------------------------------------
# Import
# --------------------------------------------------------------------------


def expected_file(source: Path) -> Path:
    name = o.case_name(source)
    for candidate in (f"expected-{name}.json", f"{name}-expected.json"):
        if (source.parent / candidate).exists():
            return source.parent / candidate
    raise SystemExit(f"no expected file for {name}")


def terraform_source(tests: Path, case: str) -> Any:
    wanted = re.sub(r"[-_]", "", case.removeprefix("azure-").removeprefix("gcp-"))
    for folder in sorted((tests / "fixtures").glob("*_terraform/*")):
        name = re.sub(r"[-_]", "", folder.name.removeprefix("test_"))
        gcp = re.fullmatch(r"(us\d+)-.*", case.removeprefix("gcp-"))
        if name == wanted or (gcp and folder.name.startswith(gcp[1] + "_")):
            return f"tests/fixtures/{folder.parent.name}/{folder.name}"
    return None


def corpus(tests: Path) -> List[Path]:
    files = [p for p in sorted((tests / "json").iterdir()) if p.is_file()]
    for _, _, folder in PLAN_PAIRS.values():
        if folder:
            files += [p for p in sorted((tests / folder).iterdir()) if p.is_file()]
    return files


def import_case(args: Tuple[Path, Path, Dict, Scrubber]) -> Dict[str, Any]:
    reference, source, env, scrub = args
    name = o.case_name(source)
    raw = source.read_text()
    text = scrub(raw)
    data = json.loads(text)
    if shape(json.loads(raw)) != shape(data):
        raise SystemExit(f"{name}: scrubbing changed the document's shape")

    original = o.run_isolated(o.make_job(reference, source))
    provider = next(
        s["state"]["provider_detection"]["primary_provider"]
        for s in original["steps"]
        if "provider_detection" in s["state"]
    )
    out = GOLDEN / provider / name
    if out.exists():
        shutil.rmtree(out)
    out.mkdir(parents=True)
    (out / "input.tfdata.json").write_text(text)
    (out / "plan.json").write_text(o.dumps(data["plandata"]))
    (out / "tfgraph.json").write_text(o.dumps(data["tfgraph"]))
    (out / "base.json").write_text(o.dumps(o.recorded_base(data)))
    expected_text = scrub(expected_file(source).read_text())
    (out / "expected.json").write_text(expected_text)
    expected = json.loads(expected_text)

    scrubbed_job = o.make_job(reference, out / "input.tfdata.json")
    result = o.run_isolated(scrubbed_job)
    o.write_replay(result, env, out, "input.tfdata.json")
    if result["error"] or original["error"]:
        raise SystemExit(f"{name}: {result['error'] or original['error']}")

    # Scrubbing must commute with the replay, at every step. A name that sorts
    # elsewhere than the original may change the order, and nothing else.
    scrub_changes, scrub_order = [], []
    pairs = [
        (f"{i:02d}-{a['step']}", o.compact(a["state"]), o.compact(b["state"]))
        for i, (a, b) in enumerate(zip(original["steps"], result["steps"]))
    ] + [("final", original["final"], result["final"])]
    for step, before, after in pairs:
        before = scrub(before)
        if before == after:
            continue
        same = unordered(json.loads(before)) == unordered(json.loads(after))
        (scrub_order if same else scrub_changes).append(step)

    final = json.loads(result["final"])
    rebuilt = result["rebuilt_base"]
    stale, recapture = {}, None
    if rebuilt is None:
        stale = {"cannot_rebuild": result["rebuild_error"]}
    else:
        stale = base_difference(result["recorded_base"], rebuilt)
    if stale and rebuilt is not None:
        again = o.run_isolated({**scrubbed_job, "base": "rebuilt"})
        if again["error"]:
            raise SystemExit(f"{name}: recapture: {again['error']}")
        (out / "base.recaptured.json").write_text(o.dumps(rebuilt))
        (out / "expected.recaptured.json").write_text(again["final"] + "\n")
        recapture = {
            "base": "base.recaptured.json",
            "expected": "expected.recaptured.json",
            "final_changes_at_nodes": diff_nodes(final, json.loads(again["final"])),
        }

    plan = data["plandata"]
    changes = [c for c in plan["resource_changes"] if c["mode"] == "managed"]
    actions = Counter("+".join(c["change"]["actions"]) for c in changes)
    targets = {t for v in expected.values() for t in v}
    notes = []
    if data["tf_resources_created"] != plan["resource_changes"]:
        notes.append("tf_resources_created differs from plandata.resource_changes")
    if any(v != sorted(v) for v in expected.values()):
        notes.append("expected.json has unsorted lists (tv_ renaming after sorting)")
    if any(len(v) != len(set(v)) for v in expected.values()):
        notes.append("expected.json lists a target twice")
    case = {
        "case": name,
        "provider": provider,
        "reference": f"v{env['reference']['version']} ({env['reference']['commit']})",
        "upstream": {
            "input": f"tests/json/{source.name}",
            "expected": f"tests/json/{expected_file(source).name}",
            "terraform_source": terraform_source(reference / "tests", name),
        },
        "terraform_version": plan.get("terraform_version"),
        "resources": len(changes),
        "actions": dict(sorted(actions.items())),
        "expected_nodes": len(expected),
        "expected_edges": sum(len(v) for v in expected.values()),
        "expected_dangling_targets": sorted(targets - set(expected)),
        "oracle_equals_expected": final == expected,
        "scrubbing_changes_result": scrub_changes or False,
        **({"scrubbing_changes_order": scrub_order} if scrub_order else {}),
        "base_stale": bool(stale),
        "base_difference": stale or None,
        "recaptured": recapture,
        "order_sensitivity": None,
        "notes": notes,
    }
    write_case(out, case)
    return case


def write_case(out: Path, case: Dict[str, Any]) -> None:
    (out / "case.yaml").write_text(
        yaml.safe_dump(case, sort_keys=False, allow_unicode=True, width=100)
    )


def load_cases() -> List[Tuple[Path, Dict[str, Any]]]:
    return [
        (p.parent, yaml.safe_load(p.read_text()))
        for p in sorted(GOLDEN.glob("*/*/case.yaml"))
    ]


def import_all(reference: Path) -> None:
    env = o.environment(reference)
    if env["reference"]["dirty"]:
        raise SystemExit("the reference checkout has local changes")
    tests = reference / "tests"
    scrub = Scrubber([p.read_text() for p in corpus(tests)])
    sources = sorted((tests / "json").glob("*-tfdata.json"))
    cases = o.parallel(import_case, [(reference, s, env, scrub) for s in sources])
    for case, (plan, graph, folder) in PLAN_PAIRS.items():
        out = PLANS / case
        out.mkdir(parents=True, exist_ok=True)
        (out / "plan.json").write_text(scrub((tests / plan).read_text()))
        (out / "graph.dot").write_text(scrub((tests / graph).read_text()))
        for tf in sorted((tests / folder).glob("*.tf")) if folder else []:
            (out / tf.name).write_text(scrub(tf.read_text()))
    write_index(env)
    print(f"imported {len(cases)} cases; replacements: {dict(scrub.counts)}")
    print("oracle != expected:", [c["case"] for c in cases if not c["oracle_equals_expected"]])
    print("scrubbing changed:", [c["case"] for c in cases if c["scrubbing_changes_result"]])
    print("scrubbing changed the order only:", [c["case"] for c in cases if c.get("scrubbing_changes_order")])
    print("stale base:", [c["case"] for c in cases if c["base_stale"]])


# --------------------------------------------------------------------------
# Order-sensitivity probe
# --------------------------------------------------------------------------


def probe_case(args: Tuple[Path, Path]) -> Dict[str, Any]:
    reference, folder = args
    job = o.make_job(reference, folder / "input.tfdata.json")
    plain = o.run_isolated(job)
    base = json.loads(plain["final"])
    out: Dict[str, Any] = {"seeds": len(SEEDS)}
    for mode in PROBE_MODES:
        steps: Counter = Counter()
        final_changed, nodes, errors = 0, set(), set()
        for seed in SEEDS:
            run = o.run_isolated({**job, "shuffle": mode, "seed": seed})
            if run["error"]:
                errors.add(run["error"])
                continue
            step = first_divergence(plain, run)
            if step:
                steps[step] += 1
            final = json.loads(run["final"])
            changed = diff_nodes(base, final)
            if changed:
                final_changed += 1
                nodes.update(changed)
        out[mode] = {
            "final_changed": final_changed,
            "first_divergence": dict(sorted(steps.items())),
        }
        if nodes:
            out[mode]["final_nodes"] = sorted(nodes)
        if errors:
            out[mode]["errors"] = sorted(errors)
    order_only, content = set(), set()
    for seed in ("1", "2", "3", "4", "5"):
        run = o.run_isolated(job, seed)
        for number, (a, b) in enumerate(zip(plain["steps"], run["steps"])):
            x, y = a["state"]["graphdict"], b["state"]["graphdict"]
            if canonical(x) != canonical(y):
                content.add(f"{number:02d}-{a['step']}")
            elif o.compact(x) != o.compact(y):
                order_only.add(f"{number:02d}-{a['step']}")
        if run["final"] != plain["final"]:
            content.add("final")
    out["python_hash_seed"] = {
        "steps_with_other_order": sorted(order_only - content),
        "steps_with_other_content": sorted(content),
    }
    return out


def probe_all(reference: Path) -> None:
    env = o.environment(reference)
    cases = load_cases()
    results = o.parallel(probe_case, [(reference, folder) for folder, _ in cases])
    for (folder, case), result in zip(cases, results):
        case["order_sensitivity"] = result
        write_case(folder, case)
        shown = {
            m: (result[m]["final_changed"], result[m]["first_divergence"])
            for m in PROBE_MODES
            if result[m]["final_changed"] or result[m]["first_divergence"]
        }
        if shown:
            print(case["case"], shown)
    write_index(env)


# --------------------------------------------------------------------------
# Check and index
# --------------------------------------------------------------------------


def check_case(args: Tuple[Path, Path, Dict]) -> List[str]:
    reference, folder, env = args
    problems = []
    manifest = json.loads((folder / "manifest.json").read_text())
    result = o.run_isolated(o.make_job(reference, folder / "input.tfdata.json"))
    if manifest["reference"] != env["reference"]:
        problems.append("recorded from another reference commit")
    if manifest["input"]["sha256"] != result["input_sha256"]:
        problems.append("input.tfdata.json changed")
    for entry, record in zip(manifest["steps"], result["steps"], strict=True):
        text = o.dumps(
            {k: record[k] for k in ("step", "changed", "removed", "state")}
        )
        on_disk = (folder / entry["file"]).read_text()
        if not (o.sha256(text) == entry["sha256"] == o.sha256(on_disk)):
            problems.append(f"{entry['file']} differs")
    if (folder / "oracle-final.json").read_text() != result["final"]:
        problems.append("oracle-final.json differs")
    if json.loads((folder / "expected.json").read_text()) != json.loads(result["final"]):
        problems.append("expected.json differs from the replay")
    return [f"{folder.name}: {p}" for p in problems]


def check_all(reference: Path) -> None:
    env = o.environment(reference)
    cases = load_cases()
    found = o.parallel(check_case, [(reference, f, env) for f, _ in cases])
    problems = [p for group in found for p in group]
    print("\n".join(problems) or f"{len(cases)} cases reproduce exactly")
    sys.exit(bool(problems))


def order_summary(case: Dict[str, Any]) -> str:
    probe = case["order_sensitivity"]
    if probe is None:
        return "not probed"
    changed = {m: probe[m]["final_changed"] for m in PROBE_MODES}
    if any(changed.values()):
        return "final: " + ", ".join(f"{m} {n}/5" for m, n in changed.items() if n)
    if any(probe[m]["first_divergence"] for m in PROBE_MODES):
        return "intermediate only"
    return "-"


def write_index(env: Dict[str, Any]) -> None:
    rows, lines = [], []
    for folder, case in load_cases():
        rows.append(
            {
                "path": str(folder.relative_to(GOLDEN)),
                **{
                    k: case[k]
                    for k in (
                        "case",
                        "provider",
                        "terraform_version",
                        "resources",
                        "actions",
                        "expected_nodes",
                        "expected_edges",
                        "oracle_equals_expected",
                        "base_stale",
                    )
                },
                "recaptured_final_differs": bool(
                    (case["recaptured"] or {}).get("final_changes_at_nodes")
                ),
                "order_sensitivity": order_summary(case),
            }
        )
        r = rows[-1]
        stale = "-"
        if r["base_stale"]:
            stale = "stale" + (
                ", final differs" if r["recaptured_final_differs"] else ", same final"
            )
        lines.append(
            f"| [{r['case']}]({r['path']}/) | {r['provider']} | {r['terraform_version']} "
            f"| {r['resources']} | {r['expected_nodes']} | {r['expected_edges']} "
            f"| {'yes' if r['oracle_equals_expected'] else '**no**'} | {stale} "
            f"| {r['order_sensitivity']} |"
        )
    ref = env["reference"]
    (GOLDEN / "index.json").write_text(o.dumps({**env, "cases": rows}))
    (GOLDEN / "INDEX.md").write_text(
        "# Golden cases\n\n"
        "Generated by `tools/oracle/oracle golden`; do not edit. "
        f"Reference: v{ref['version']}, commit `{ref['commit']}`.\n\n"
        "Order sensitivity: how many of five shuffles of the base graph (`keys`, "
        "`lists`, `graph` = both, `meta` = metadata and node list) change the final "
        "graph. `intermediate only`: some step's graph changes, the final does not.\n\n"
        "| Case | Provider | Terraform | Resources | Nodes | Edges | Oracle = expected "
        "| Base graph | Order sensitivity |\n|---|---|---|---:|---:|---:|---|---|---|\n"
        + "\n".join(lines)
        + "\n"
    )


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--reference", type=Path, default=o.DEFAULT_REFERENCE)
    parser.add_argument("command", choices=("import", "probe", "check"))
    args = parser.parse_args()
    {"import": import_all, "probe": probe_all, "check": check_all}[args.command](
        args.reference
    )


if __name__ == "__main__":
    main()
