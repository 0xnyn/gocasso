#!/usr/bin/env python3
"""Fails if a control of gocasso is on no page that a person reads.

A control is a flag of a command, an environment variable that the code reads,
or a key of the configuration file (terravision.yml, gocasso.yml) or of a stack
manifest. The flags come from the CLI reference, which tools/docgen writes from
the binary; the variables and keys from the Go code. Each must be named in a
page of docs/ outside reference/cli/: a flag or variable as such, a key in code
or in a YAML block. Python 3 (3.12 or later), standard library only; it is part
of "just docs".
"""

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DOCS = ROOT / "docs"
# Pages that only list what exists, and do not count.
GENERATED = ("reference/cli/", "reference/rules.md", "reference/icons.md")
# Attributes of the section "update" that change what is drawn.
ATTRIBUTES = ["label", "edge_labels", "cidr_block", "address_space", "address_prefixes", "ip_cidr_range"]


def go_sources():
    for folder in ("internal", "cmd"):
        for f in sorted((ROOT / folder).rglob("*.go")):
            if not f.name.endswith(("_test.go", "_gen.go")):
                yield f.read_text()


def quoted(text):
    return re.findall(r'"([A-Za-z_][A-Za-z0-9_]*)"', text)


def body(path, pattern):
    """The text between the braces that start where pattern matches."""
    found = re.search(pattern, (ROOT / path).read_text())
    if not found:
        raise SystemExit(f"controls: {path} no longer has {pattern!r}; change tools/mintlify/controls.py")
    return found[1]


def flags():
    out = {}
    for f in sorted((DOCS / "reference/cli").glob("*.md")):
        for flag in re.findall(r"^\s+(?:-\w, )?(--[a-z][a-z0-9-]*)", f.read_text(), re.M):
            out.setdefault(flag, f.stem.replace("_", " "))
    return out


def variables():
    names = set()
    for text in go_sources():
        names |= set(re.findall(r'"((?:GOCASSO|TV|TERRAVISION)_[A-Z_]*[A-Z])"', text))
        # Getenv("X"), env("X"), env.get("X"), tfexec.Getenv(environ, "X"), variables("X", "Y")
        for call in re.findall(r"(?:Getenv|LookupEnv|\benv|env\.get|env\.has|\bvariables)\(((?:[^()\n]|\([^()\n]*\))*)\)", text):
            names |= set(re.findall(r'"([A-Z][A-Z0-9_]{2,}|LocalAppData)"', call))
    # Names that are put together from a prefix and a list.
    settings = body("internal/engine/doctor.go", r'(?s)for _, name := range \[\]string\{(\s*"TIMEOUT_MINUTES".*?)\}')
    names |= {"GOCASSO_" + n for n in quoted(settings)}
    return sorted(names)


def keys():
    annot = body("internal/enrich/steps/annot/graphfile.go", r"func GraphAnnotationKeys\(\) \[\]string \{\s*return \[\]string\{([^}]*)\}")
    top = body("internal/ai/read.go", r"func topLevel\(\) \[\]string \{\s*return \[\]string\{([^}]*)\}")
    flows = set(quoted((ROOT / "internal/enrich/steps/annot/flows.go").read_text())) & {
        "description", "color", "steps", "resource", "xlabel", "detail"}
    mapping = (ROOT / "internal/stack/mapping.go").read_text()
    stack = {"stack"}
    for found in re.findall(r'(?:onlyKeys\("the file", d, |entries\("\w+", \[\]string\{)([^)}]*)', mapping):
        stack |= set(quoted(found))
    if len(flows) < 6 or len(stack) < 10:
        raise SystemExit("controls: the keys are no longer found in the code; change tools/mintlify/controls.py")
    return sorted(set(quoted(annot)) | set(quoted(top)) | flows | stack | set(ATTRIBUTES))


def main():
    pages = {}
    for f in sorted(DOCS.rglob("*.md")):
        name = str(f.relative_to(DOCS))
        if not name.startswith(GENERATED):
            pages[name] = f.read_text()
    text = "\n".join(pages.values())
    missing = []

    all_flags = flags()
    for flag, command in all_flags.items():
        if not re.search(re.escape(flag) + r"(?![a-z0-9-])", text):
            missing.append(f"flag {flag} of {command}")

    all_variables = variables()
    prefix_rule = "`TV_" in text  # the pages say that TV_ names work too
    families = [w[:-1] for w in re.findall(r"`([A-Z_]+_\*)`", text)]
    for name in all_variables:
        if re.search(rf"(?<![A-Z_]){name}(?![A-Z_])", text):
            continue
        if name.startswith("TV_") and prefix_rule and "GOCASSO_" + name[3:] in text:
            continue
        # A family such as AWS_* covers the variables of another program.
        if not name.startswith(("GOCASSO_", "TV_", "TERRAVISION_")) and any(name.startswith(f) for f in families):
            continue
        missing.append(f"environment variable {name}")

    code = "\n".join(re.findall(r"`[^`\n]+`", text) + re.findall(r"(?ms)^ *```ya?ml\n.*?^ *```", text))
    all_keys = keys()
    for key in all_keys:
        if not re.search(rf"`{key}`|(?m:^ *(?:- )?{key}:)", code):
            missing.append(f"configuration key {key}")

    for m in missing:
        print(f"controls: {m} is on no page outside reference/cli/")
    print(f"controls: {len(all_flags)} flags, {len(all_variables)} environment variables, {len(all_keys)} keys; {len(missing)} missing")
    return 1 if missing else 0


if __name__ == "__main__":
    sys.exit(main())
