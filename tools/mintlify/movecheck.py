#!/usr/bin/env python3
"""Checks that the reorganisation of docs/ in December 2026 lost nothing.

movemap.json says for every page of the old docs/ into which files its content
went, on the site (docs/) or in the repository (project/). Every heading, code
block (byte for byte, with the comments that examples/run.py reads), table cell,
image and sentence of the old page must be in one of those files. What was cut
or reworded on purpose is in movemap.json too, with the reason.

It needs the copy of docs/ from before the move. Without it, it does nothing:

    python3 tools/mintlify/movecheck.py [--old FOLDER] [--verbose]
"""

import argparse
import functools
import hashlib
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MAP = Path(__file__).with_name("movemap.json")
OLD = ROOT / ".tools/scratch/restructure/docs-before"

FENCE = re.compile(r"^( *)(`{3,}|~{3,})")
COMMENT = re.compile(r"^ *(\[//\]: #|<!--)")


def parts(text):
    """Splits a page into (title lines, headings, fences, tables, images, prose)."""
    titles = []
    head = re.match(r"\A---\n(.*?)\n---\n", text, re.S)
    if head:
        for line in head[1].splitlines():
            key, _, value = line.partition(":")
            value = value.strip()
            if key in ("title", "sidebarTitle", "description"):
                titles.append((key, json.loads(value) if value.startswith('"') else value))
        text = text[head.end():]
    headings, fences, tables, prose = [], [], [], []
    lines, i, marks = text.split("\n"), 0, []
    while i < len(lines):
        line = lines[i]
        fence = FENCE.match(line)
        if fence:
            end = i + 1
            while end < len(lines) and lines[end].strip() != fence[2]:
                end += 1
            fences.append("\n".join(marks + lines[i:end + 1]))
            marks, i = [], end + 1
            prose.append("")
            continue
        if COMMENT.match(line):
            marks.append(line.strip())
        elif line.strip():
            marks = []
            if re.match(r"#{1,6} ", line):
                headings.append(line.lstrip("#").strip())
                prose.append("")
            elif line.lstrip().startswith("|"):
                if not re.fullmatch(r"[|\s:-]+", line.strip()):
                    tables.extend(c.strip() for c in re.split(r"(?<!\\)\|", line.strip().strip("|")) if c.strip())
                prose.append("")
            else:
                prose.append(line)
        else:
            prose.append("")
        i += 1
    images = re.findall(r"!\[[^\]]*\]\(([^)]+)\)", text)
    return titles, headings, fences, tables, images, "\n".join(prose)


@functools.lru_cache(maxsize=None)
def plain(text):
    """Markdown as a reader sees it, without what differs between the two forms."""
    text = re.sub(r"!?\[((?:[^\[\]]|\[[^\]]*\])*)\]\([^()]*\)", r"\1", text)
    text = re.sub(r"</?(Note|Warning|Check|Tip|Info|CardGroup|Card)\b[^>]*>|<br ?/?>", " ", text)
    text = re.sub(r"^\s*>\s?(\*\*(Note|Warning|Check|Tip|Info)\.\*\*)?", " ", text, flags=re.M)
    text = re.sub(r"\\([\\`*_{}\[\]<>~#|-])", r"\1", text).replace("`", "").replace("**", "")
    return re.sub(r"\s+", " ", text).strip()


def sentences(prose):
    for block in re.split(r"\n\s*\n|\n(?=\s*(?:[-*]|\d+\.) )", prose):
        block = plain(re.sub(r"^\s*(?:[-*]|\d+\.) ", "", block))
        for s in re.split(r"(?<=[.!?:])\s+(?=[A-Z*`\"'\[(])", block):
            if s:
                yield s


def found(kind, item, name, page):
    """Says whether this one file has the item."""
    if kind == "code blocks":
        return item in page[2]
    if kind == "images":
        return Path(item).name in {Path(i).name for i in page[4]}
    return plain(item) in plain((ROOT / name).read_text())


def words(path):
    return len(path.read_text().split())


def main():
    p = argparse.ArgumentParser(description="Check that the reorganisation of docs/ lost nothing.")
    p.add_argument("--old", type=Path, default=OLD)
    p.add_argument("--verbose", action="store_true", help="print what is allowed to be missing, too")
    args = p.parse_args()
    if not args.old.is_dir():
        print(f"movecheck: no copy of the old docs in {args.old}; nothing to compare")
        return 0
    data = json.loads(MAP.read_text())
    allowed = {(d["page"], d["kind"], d["text"]): d["reason"] for d in data["dropped"]}
    used, missing = set(), []
    total = {k: [0, 0, 0, 0] for k in ("headings", "code blocks", "tables", "images", "sentences")}
    old_pages = sorted(str(f.relative_to(args.old))[:-3] for f in args.old.rglob("*.md"))
    new_files = set()
    for page in old_pages:
        targets = data["pages"].get(page)
        if not targets:
            missing.append((page, "page", "not in the move map"))
            continue
        new = {}
        for t in targets:
            if not (ROOT / t).is_file():
                missing.append((page, "page", f"{t} does not exist"))
                continue
            new[t] = parts((ROOT / t).read_text())
            new_files.add(t)
        _, headings, fences, tables, images, prose = parts((args.old / (page + ".md")).read_text())
        titles = parts((args.old / (page + ".md")).read_text())[0]
        have_headings = {plain(h) for n in new.values() for h in n[1] + [v for _, v in n[0]]}
        have_fences = {hashlib.sha256(f.encode()).hexdigest() for n in new.values() for f in n[2]}
        have_text = " ".join(plain((ROOT / t).read_text()) for t in new)
        have_images = {Path(i).name for n in new.values() for i in n[4]}
        checks = [
            ("headings", [v for k, v in titles if k == "title"] + headings, lambda x: plain(x) in have_headings or (x, True) is None),
            ("code blocks", fences, lambda x: hashlib.sha256(x.encode()).hexdigest() in have_fences),
            ("tables", tables, lambda x: plain(x) in have_text),
            ("images", images, lambda x: Path(x).name in have_images),
            ("sentences", list(sentences("\n\n".join([v for k, v in titles if k == "description"] + [prose]))),
             lambda x: x in have_text or x.rstrip(".:") in have_text),
        ]
        for kind, items, there in checks:
            for item in items:
                total[kind][0] += 1
                if there(item):
                    where = "site" if any(found(kind, item, t, new[t]) for t in new if t.startswith("docs/")) else "project"
                    total[kind][1 if where == "site" else 2] += 1
                    continue
                key = (page, kind, item if kind != "code blocks" else hashlib.sha256(item.encode()).hexdigest())
                if key in allowed:
                    used.add(key)
                    total[kind][3] += 1
                    if args.verbose:
                        print(f"allowed  {page}: {kind}: {item[:90]!r}: {allowed[key]}")
                else:
                    missing.append((page, kind, item))
    print(f"{'':14}{'old':>7}{'site':>7}{'project':>9}{'on purpose':>12}{'missing':>9}")
    for kind, (old, site, project, drop) in total.items():
        print(f"{kind:14}{old:7}{site:7}{project:9}{drop:12}{old - site - project - drop:9}")
    before = sum(words(args.old / (p + ".md")) for p in old_pages)
    everywhere = sorted({str(f.relative_to(ROOT)) for d in ("docs", "project") for f in (ROOT / d).rglob("*.md")})
    site = sum(words(ROOT / f) for f in everywhere if f.startswith("docs/"))
    project = sum(words(ROOT / f) for f in everywhere if f.startswith("project/"))
    print(f"words: old {before}; now site {site} + project {project} = {site + project} ({site + project - before:+})")
    for page, kind, item in missing:
        print(f"MISSING  {page}: {kind}: {item[:200]!r}")
    for page, kind, text in sorted(set(allowed) - used):
        print(f"note: listed as dropped but found: {page}: {kind}: {text[:80]!r}")
    print(f"movecheck: {len(old_pages)} old pages, {len(missing)} missing")
    return 1 if missing else 0


if __name__ == "__main__":
    sys.exit(main())
