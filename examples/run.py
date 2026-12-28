#!/usr/bin/env python3
"""Runs the commands in the READMEs of the examples, and in the guides.

test.sh and render.sh call this. The documents are the scripts: every block of
shell commands in them is run, so what they say is what was tried. Comments in
the Markdown, which a reader does not see, say what is special about the block
below them:

  [//]: # (needs: terraform)    run only if these programs are there (see TOOLS)
  [//]: # (exit: 3)             the last command must end with this code, not 0
  [//]: # (skip: why)           do not run it
  [//]: # (file: shop.tvg.json) not commands: write the block to this file
  [//]: # (output)              not commands: what the block before it prints; a
                                line of "..." stands for any lines

"[//]: # (folder: empty)" anywhere in a document starts it in an empty folder,
not in a copy of the repository.

This is the form in docs/, where the site cannot hold HTML comments; a blank
line must come before it. The READMEs of the examples, which are only read on
GitHub, may also write <!-- needs: terraform -->.

Nothing of the caller's environment is passed on except PATH and what KEEP
names, and the home folder is a new one: so there are no cloud credentials, and
a plan cannot reach anybody's account. One command runs at a time.

It needs Python 3.9 or later and nothing else.
"""

import argparse
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
EXAMPLES = ROOT / "examples"
GUIDES = [
    "docs/tutorials/*.md", "docs/guide/shape/annotations.md", "docs/guide/inputs/graph-file.md", "docs/examples.md",
    "docs/guide/help/faq.md", "docs/guide/help/terravision.md",
    "docs/workflows/ai/skill.md", "docs/workflows/ai/graph-file.md", "docs/workflows/ai/suggestions.md",
    "docs/workflows/ai/privacy.md",
    "docs/workflows/ci/keep-current.md", "docs/workflows/ci/limits.md", "docs/workflows/ci/pre-commit.md", "docs/workflows/ci/pull-request.md", "docs/workflows/drawio/*.md",
]

# Programs that a block can need, and the variable that says where one is that
# is not on PATH. The engines are what --no-engine leaves out.
TOOLS = {"terraform": "TERRAFORM", "tofu": "TOFU", "terragrunt": "TERRAGRUNT"}
KEEP = ["LANG", "TMPDIR", "TF_PLUGIN_CACHE_DIR", "GOMAXPROCS", "SSL_CERT_FILE", "HTTPS_PROXY", "NO_PROXY"]
TIME = "1767225600"  # 2026-01-01, for the footer
LIMIT = 15 * 60  # seconds for one block

FENCE = re.compile(r"^( *)```(\w*).*$")
COMMENT = re.compile(r"^ *(?:<!-- (\w+)(?:: (.*?))? -->|\[//\]: # \((\w+)(?:: ((?:\\.|[^()\\])*))?\))$")


class Block:
    def __init__(self, language, marks, line):
        self.language, self.marks, self.line, self.text = language, marks, line, ""


def mark(line):
    """Returns the name and value of a comment that says something about a
    block, or None."""
    found = COMMENT.match(line)
    if not found:
        return None
    if found[1]:
        return found[1], found[2] or ""
    return found[3], re.sub(r"\\(.)", r"\1", found[4] or "")


def blocks(path):
    """Returns the code blocks of a document that this program acts on."""
    found, marks, block, indent = [], {}, None, ""
    for number, line in enumerate(path.read_text().splitlines(), 1):
        fence = FENCE.match(line)
        if block is not None:
            if fence and not fence[2] and fence[1] == indent:
                found.append(block)
                block, marks = None, {}
            else:
                block.text += line.removeprefix(indent) + "\n"
        elif fence:
            block, indent = Block(fence[2], marks, number), fence[1]
        elif comment := mark(line):
            marks[comment[0]] = comment[1]
        elif line.strip():
            marks = {}
    if block is not None:
        raise SystemExit(f"{path}:{block.line}: the block has no end")
    return [b for b in found if b.language == "sh" or "file" in b.marks or "output" in b.marks]


def missing_lines(expected, got):
    """Returns the first expected line that did not come, or None."""
    lines, at, free = [x.rstrip() for x in got.splitlines()], 0, True
    for want in (x.rstrip() for x in expected.splitlines()):
        if want.strip() == "...":
            free = True
            continue
        try:
            here = lines.index(want, at)
        except ValueError:
            return want
        if not free and here != at:
            return want
        at, free = here + 1, False
    return None


class Runner:
    def __init__(self, args, scratch):
        self.args = args
        self.home, self.bin = scratch / "home", scratch / "bin"
        self.scratch = scratch
        self.home.mkdir()
        self.bin.mkdir()
        (self.bin / "gocasso").symlink_to(args.gocasso)
        for tool, variable in TOOLS.items():
            if os.environ.get(variable):
                (self.bin / tool).symlink_to(Path(os.environ[variable]).resolve())
        self.env = {k: os.environ[k] for k in KEEP if k in os.environ}
        nowhere = str(scratch / "none")
        self.env |= {
            "PATH": f"{self.bin}{os.pathsep}{os.environ['PATH']}",
            "HOME": str(self.home),
            "SOURCE_DATE_EPOCH": TIME,
            "PYTHONDONTWRITEBYTECODE": "1",
            "AWS_SHARED_CREDENTIALS_FILE": nowhere,
            "AWS_CONFIG_FILE": nowhere,
            "AWS_EC2_METADATA_DISABLED": "true",
            "AZURE_CONFIG_DIR": nowhere,
            "CLOUDSDK_CONFIG": nowhere,
            "GOOGLE_APPLICATION_CREDENTIALS": nowhere,
            # Without it Terraform downloads a cached provider again whenever a
            # folder has no lock file.
            "TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE": "true",
        }
        if "TF_PLUGIN_CACHE_DIR" not in self.env:
            (scratch / "providers").mkdir()
            self.env["TF_PLUGIN_CACHE_DIR"] = str(scratch / "providers")

    def lacks(self, block):
        """Says why a block cannot be run here, or returns None."""
        if "skip" in block.marks:
            return block.marks["skip"]
        for tool in filter(None, re.split(r"[, ]+", block.marks.get("needs", ""))):
            if tool in TOOLS and self.args.no_engine:
                return f"{tool} is an engine (--no-engine)"
            if not shutil.which(tool, path=self.env["PATH"]):
                return f"{tool} is not installed"
        return None

    def shell(self, block, folder):
        """Runs a block and returns its exit code and output."""
        with subprocess.Popen(
            ["bash", "-euo", "pipefail", "-c", block.text], cwd=folder, env=self.env, text=True,
            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True,
        ) as p:
            try:
                out, _ = p.communicate(timeout=LIMIT)
            except BaseException as e:
                os.killpg(p.pid, signal.SIGTERM)
                if isinstance(e, subprocess.TimeoutExpired):
                    return -1, f"no end after {LIMIT} seconds"
                raise
        return p.returncode, out

    def document(self, path, folder):
        """Runs a document. Returns how many blocks ran, what was skipped, and errors."""
        ran, skipped, errors, out = 0, [], [], None
        for b in blocks(path):
            where = f"{path.relative_to(ROOT)}:{b.line}"
            if "file" in b.marks:
                target = folder / b.marks["file"]
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(b.text)
            elif "output" in b.marks:
                if out is not None and (want := missing_lines(b.text, out)) is not None:
                    errors.append(f"{where}: this was not printed: {want}\n{out}")
            elif why := self.lacks(b):
                skipped.append(f"{where}: {why}")
                out = None
            else:
                code, out = self.shell(b, folder)
                ran += 1
                if self.args.verbose:
                    print(f"--- {where}\n{b.text}{out}", flush=True)
                if code != int(b.marks.get("exit", 0)):
                    errors.append(f"{where}: exit code {code}\n{out}")
                    break  # what follows needs this
        return ran, skipped, errors


def wrong(path, private):
    """Says what is wrong with a file that an example made, or returns None."""
    data = path.read_bytes()
    kind = path.suffix
    if not data:
        return "is empty"
    if kind == ".png" and not data.startswith(b"\x89PNG"):
        return "is no PNG"
    if kind == ".pdf" and not data.startswith(b"%PDF"):
        return "is no PDF"
    if kind in (".svg", ".drawio"):
        try:
            ET.fromstring(data)
        except ET.ParseError as e:
            return f"is no XML: {e}"
    if kind == ".html" and (b"default-src 'none'" not in data or re.search(rb"<(script|link|img|iframe)\b[^>]{0,200}(src|href)=.https?:", data)):
        return "can load something from elsewhere"
    for p in private:
        if str(p).encode() in data:
            return f"has the local path {p}"
    return None


def outputs(folder):
    return {p.relative_to(folder) for p in folder.glob("output/**/*") if p.is_file()}


def copy_of_repository(target):
    """The examples as a copy, everything else as links."""
    target.mkdir()
    for p in ROOT.iterdir():
        if p.name not in ("examples", ".git", ".tools"):
            (target / p.name).symlink_to(p)
    shutil.copytree(EXAMPLES, target / "examples", ignore=shutil.ignore_patterns("output", "__pycache__"))
    for p in EXAMPLES.glob("*/output"):
        (target / "examples" / p.parent.name / "output").mkdir()


def main():
    p = argparse.ArgumentParser(description="Run the commands in the READMEs of the examples.")
    p.add_argument("gocasso", nargs="?", help="the program to use (default: the one on PATH)")
    p.add_argument("--in-place", action="store_true", help="write the pictures into the repository, not into a copy")
    p.add_argument("--no-engine", action="store_true", help="leave out what needs Terraform, OpenTofu or Terragrunt")
    p.add_argument("--no-guides", action="store_true", help="leave out the guides under docs/")
    p.add_argument("--only", metavar="TEXT", help="only documents with this in their path")
    p.add_argument("--verbose", action="store_true", help="show each block and what it prints")
    args = p.parse_args()
    found = shutil.which(args.gocasso or "gocasso")
    if not found:
        p.error(f"{args.gocasso or 'gocasso'} is not a program; build it with: go build -o bin/ ./cmd/gocasso")
    args.gocasso = Path(found).resolve()

    documents = sorted(EXAMPLES.glob("[0-9]*/README.md"))
    if not args.in_place and not args.no_guides:
        documents += [d for g in GUIDES for d in sorted(ROOT.glob(g))]
    documents = [d for d in documents if not args.only or args.only in str(d.relative_to(ROOT))]
    failed, notes, same, differ = 0, [], 0, []

    with tempfile.TemporaryDirectory(prefix="gocasso-examples-") as scratch:
        scratch = Path(scratch).resolve()
        runner = Runner(args, scratch)
        root = ROOT
        if not args.in_place:
            root = scratch / "repository"
            copy_of_repository(root)
        for n, doc in enumerate(documents):
            start = time.time()
            example = doc.parent if doc.is_relative_to(EXAMPLES) else None
            folder = root
            if ("folder", "empty") in map(mark, doc.read_text().splitlines()):
                folder = scratch / f"empty-{n}"
                folder.mkdir()
            ran, skipped, errors = runner.document(doc, folder)
            made = set()
            if example:
                here = root / example.relative_to(ROOT)
                made = {f for f in outputs(here) if (here / f).stat().st_mtime >= start - 1}
                for f in sorted(made):
                    if why := wrong(here / f, [scratch, ROOT, Path.home()]):
                        errors.append(f"{example.name}/{f} {why}")
                    elif not args.in_place and (example / f).exists():
                        if (example / f).read_bytes() == (here / f).read_bytes():
                            same += 1
                        else:
                            differ.append(f"{example.name}/{f}")
                if not skipped and not errors:
                    for f in sorted(outputs(example) - made):
                        errors.append(f"{example.name}/{f} is in the repository, but no command makes it")
                    if not args.in_place:
                        for f in sorted(made - outputs(example)):
                            errors.append(f"{example.name}/{f} is made, but not in the repository; run render.sh")
            notes += [f"skipped {s}" for s in skipped]
            failed += bool(errors)
            state = "FAIL" if errors else "ok" if ran else "skip"
            name = example.name if example else str(doc.relative_to(ROOT))
            print(f"{state:5}{name:42}{ran:3} run {len(skipped):2} skipped {len(made):3} files {time.time() - start:6.1f}s", flush=True)
            for e in errors:
                print("     " + e.rstrip().replace("\n", "\n     "), flush=True)
    for n in notes:
        print(n)
    if same or differ:
        print(f"{same} files are the same as in the repository, {len(differ)} differ" + "".join(f"\n  {d}" for d in differ))
    print(f"{len(documents) - failed} of {len(documents)} documents passed")
    return 1 if failed or not documents else 0


if __name__ == "__main__":
    sys.exit(main())
