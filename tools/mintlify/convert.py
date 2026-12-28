#!/usr/bin/env python3
"""Check the pages of docs/, a Mintlify project, for what Mintlify would not
show as written: --lint. The same program converted the MkDocs documentation
and proved that nothing was lost. Standard library only; see README.md beside
this file."""

from __future__ import annotations

import argparse
import collections
import difflib
import hashlib
import json
import os
import posixpath
import re
import shutil
import sys
import unicodedata
from pathlib import Path
from urllib.parse import quote, unquote

REPO_URL = "https://github.com/0xnyn/gocasso"
BRANCH = "main"
PRIMARY = "#2563EB"
HISTORY_TAB = "Project history"
IGNORE_FILE = ".mintignore"
IGNORE_TEXT = "# Not pages: the inputs of the old MkDocs build.\nrequirements.*\n"
GENERATED_FILES = {"docs.json", IGNORE_FILE}
# Names the Mintlify CLI never turns into pages, at any depth.
RESERVED = {"README.md", "LICENSE.md", "CHANGELOG.md", "CONTRIBUTING.md"}
RENAME = {"README.md": "index.md"}

ADMONITIONS = {
    "note": "Note", "abstract": "Note", "summary": "Note", "question": "Note",
    "example": "Note", "quote": "Note", "info": "Info", "todo": "Info",
    "tip": "Check", "hint": "Check", "success": "Check",
    "important": "Info", "warning": "Warning", "caution": "Warning",
    "attention": "Warning", "danger": "Danger", "error": "Danger",
    "failure": "Danger", "bug": "Danger",
}
CALLOUTS = sorted(set(ADMONITIONS.values()))
VOID = {"br", "hr", "img", "input", "source"}
HTML_TAGS = VOID | {"a", "details", "summary", "sup", "sub", "kbd", "mark"}
# Components that a page may add to what it says, such as the cards of the home
# page. The comparison leaves them out.
DECORATION = re.compile(r"^<CardGroup\b.*?^</CardGroup>\n\n?", re.M | re.S)
COMPONENTS = set(CALLOUTS) | {"Tabs", "Tab", "Card", "CardGroup", "Columns", "Steps", "Step"}

FENCE = re.compile(r"^([ \t>]*)(`{3,}|~{3,})(.*)$")
HEADING = re.compile(r"^(#{1,6})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$")
TAG = re.compile(r"<(/?)([A-Za-z][A-Za-z0-9-]*)((?:\s+[^\s<>/=]+(?:\s*=\s*(?:\"[^\"]*\"|'[^']*'|\{\{[^{}]*\}\}|\{[^{}<>]*\}|[^\s<>\"'{}]+))?)*)\s*(/?)>")
AUTOLINK = re.compile(r"<((?:https?|mailto):[^<>\s]+|[\w.+-]+@[\w-]+\.[\w.-]+)>")
REFDEF = re.compile(r"^( {0,3}\[(?!//\])[^\]^]+\]:[ \t]+)(<[^>]*>|\S+)", re.M)
# A comment that neither Mintlify nor GitHub shows: a link reference definition
# that nothing refers to. It must not follow a line of a paragraph.
REFCOMMENT = r"\[//\]: # \((?:\\.|[^()\\\n])*\)"
COMMENTS = re.compile(r"<!--.*?-->|\{/\*.*?\*/\}|^[ \t]*" + REFCOMMENT + r"[ \t]*$", re.M | re.S)
LEAD = r"(?:\s*(?:<!--.*?-->|\{/\*.*?\*/\}|" + REFCOMMENT + r"))*\s*"
SCHEME = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")


class Problem(Exception):
    pass


# ---------------------------------------------------------------- reading

def split_frontmatter(text):
    if text.startswith("---\n"):
        end = text.find("\n---\n", 4)
        if end >= 0:
            return text[4:end + 1], text[end + 5:]
    return None, text


def read_front(front):
    out = {}
    for line in (front or "").splitlines():
        m = re.match(r"^([\w:-]+):\s*(.*)$", line)
        if m:
            value = m[2].strip()
            if value.startswith('"'):
                value = json.loads(value)
            out[m[1]] = value
    return out


def segments(text):
    """Splits a document into ("text", str) and ("fence", str) pieces."""
    out, buf, fence = [], [], None
    for line in text.splitlines(keepends=True):
        m = FENCE.match(line.rstrip("\n"))
        if fence is None:
            if m and not (m[2][0] == "`" and "`" in m[3]):
                if buf:
                    out.append(("text", "".join(buf)))
                buf, fence = [line], m[2]
            else:
                buf.append(line)
        else:
            buf.append(line)
            if m and m[2][0] == fence[0] and len(m[2]) >= len(fence) and not m[3].strip():
                out.append(("fence", "".join(buf)))
                buf, fence = [], None
    if buf:
        if fence is not None:
            raise Problem("a code block has no end")
        out.append(("text", "".join(buf)))
    return out


def escaped(s, i):
    n = 0
    while i - n - 1 >= 0 and s[i - n - 1] == "\\":
        n += 1
    return n % 2 == 1


def code_span(s, i):
    """The end of the code span that starts at s[i], or None."""
    run = len(s) - i - len(s[i:].lstrip("`"))
    stop = s.find("\n\n", i)
    stop = len(s) if stop < 0 else stop
    for m in re.finditer(r"`+", s[i + run:stop]):
        if len(m[0]) == run:
            return i + run + m.end()
    return None


def link_destination(s, i):
    """s[i:] follows "](". Returns (start, end) of the destination."""
    j = i
    while j < len(s) and s[j] in " \t\n":
        j += 1
    if j < len(s) and s[j] == "<":
        k = s.find(">", j)
        return (j, k + 1) if k > 0 else None
    depth, k = 0, j
    while k < len(s) and s[k] not in " \t\n":
        if s[k] == "(":
            depth += 1
        elif s[k] == ")":
            if depth == 0:
                break
            depth -= 1
        k += 1
    return (j, k)


def tokens(chunk):
    """Yields (kind, text, start) over a piece of prose. Kinds: code, comment,
    mdxcomment, refcomment, autolink, tag, dest, char."""
    i, n = 0, len(chunk)
    while i < n:
        c = chunk[i]
        if c == "[" and not chunk[chunk.rfind("\n", 0, i) + 1:i].strip():
            m = re.compile(REFCOMMENT + r"(?=[ \t]*(?:\n|$))").match(chunk, i)
            if m:
                yield "refcomment", m[0], i
                i = m.end()
                continue
        if c == "\\" and i + 1 < n:
            yield "char", chunk[i:i + 2], i
            i += 2
            continue
        if c == "`":
            end = code_span(chunk, i)
            if end:
                yield "code", chunk[i:end], i
                i = end
                continue
            run = len(chunk) - i - len(chunk[i:].lstrip("`"))
            yield "char", chunk[i:i + run], i
            i += run
            continue
        if c == "<":
            if chunk.startswith("<!--", i):
                k = chunk.find("-->", i + 4)
                if k < 0:
                    raise Problem("an HTML comment has no end")
                yield "comment", chunk[i:k + 3], i
                i = k + 3
                continue
            m = AUTOLINK.match(chunk, i)
            if m:
                yield "autolink", m[0], i
                i = m.end()
                continue
            m = TAG.match(chunk, i)
            if m and (m[2] in HTML_TAGS or m[2] in COMPONENTS):
                yield "tag", m[0], i
                i = m.end()
                continue
        if c == "{" and chunk.startswith("{/*", i):
            k = chunk.find("*/}", i + 3)
            if k >= 0:
                yield "mdxcomment", chunk[i:k + 3], i
                i = k + 3
                continue
        if c == "]" and chunk.startswith("](", i):
            span = link_destination(chunk, i + 2)
            if span:
                yield "char", chunk[i:span[0]], i
                yield "dest", chunk[span[0]:span[1]], span[0]
                i = span[1]
                continue
        yield "char", c, i
        i += 1


# ---------------------------------------------------------------- headings

def smarty(s):
    s = s.replace("---", "—").replace("--", "—").replace("...", "…")
    out = []
    for i, c in enumerate(s):
        prev = s[i - 1] if i else " "
        opening = prev.isspace() or prev in "([{-—"
        if c == '"':
            c = "“" if opening else "”"
        elif c == "'":
            c = "’"
        out.append(c)
    return "".join(out)


def plain(md, typographic=False):
    """The visible text of a line of Markdown."""
    md = re.sub(r"[ \t]*\{#[\w-]+\}[ \t]*$", "", md)
    codes = []

    def keep(text):
        codes.append(text)
        return "\x00%d\x00" % (len(codes) - 1)

    buf = []
    for kind, text, _ in tokens(md):
        if kind == "code":
            ticks = len(text) - len(text.lstrip("`"))
            buf.append(keep(text[ticks:-ticks].strip()))
        elif kind in ("comment", "mdxcomment", "refcomment", "tag", "dest"):
            continue
        elif kind == "autolink":
            buf.append(keep(text[1:-1]))
        elif kind == "char" and len(text) == 2 and text[0] == "\\":
            buf.append(keep(text[1]))
        else:
            buf.append(text)
    s = "".join(buf)
    s = re.sub(r"!?\[([^\]]*)\]\(\)", r"\1", s)
    s = re.sub(r"\*\*(.+?)\*\*", r"\1", s)
    s = re.sub(r"(?<!\w)__(?!\s)(.+?)__(?!\w)", r"\1", s)
    s = re.sub(r"(?<![\w*])\*(?!\s)(.+?)\*(?![\w*])", r"\1", s)
    s = re.sub(r"(?<!\w)_(?!\s)(.+?)_(?!\w)", r"\1", s)
    if typographic:
        s = smarty(s)
    return re.sub("\x00(\\d+)\x00", lambda m: codes[int(m[1])], s).strip()


def headings(body):
    out = []
    for kind, text in segments(body):
        if kind != "text":
            continue
        text = COMMENTS.sub("", text)
        for line in text.split("\n"):
            m = HEADING.match(line)
            if m:
                out.append((len(m[1]), m[2]))
    return out


def slug_mintlify(raw):
    """Follows the anchor function of the Mintlify client (CLI 4.3): lower case,
    spaces to hyphens, percent-encoding, @sindresorhus/slugify keeping % and _,
    decoding, then some punctuation removed. Checked against rendered pages."""
    custom = re.search(r"\{#([\w-]+)\}\s*$", raw)
    if custom:
        return custom[1]
    s = re.sub(r"\s+", "-", plain(raw, typographic=True).lower().strip())
    s = quote(s, safe="-_.!~*'()")
    s = re.sub(r"[^A-Za-z0-9%_]+", "-", s)
    s = re.sub(r"([A-Za-z\d]+)-([ts])(-|$)", r"\1\2\3", s)  # its contractions rule
    s = unquote(re.sub(r"-{2,}", "-", s).strip("-"))
    s = re.sub(r"[?,;:!'\"()\[\]{}]", "", s)
    return "".join(c for c in s if not (unicodedata.category(c) == "So" and ord(c) >= 0x2600)
                   and c not in "\u200d\ufe0e\ufe0f")


def slug_github(raw):
    s = plain(raw).lower()
    return re.sub(r"[^\w\- ]", "", s).replace(" ", "-")


def slug_mkdocs(raw):
    s = unicodedata.normalize("NFKD", plain(raw)).encode("ascii", "ignore").decode()
    s = re.sub(r"[^\w\s-]", "", s).strip().lower()
    return re.sub(r"[-\s]+", "-", s)


def numbered(slugs, sep, first):
    seen, out = collections.Counter(), []
    for s in slugs:
        seen[s] += 1
        out.append(s if seen[s] == 1 else f"{s}{sep}{seen[s] + first - 2}")
    return out


def anchors(heads, style):
    raws = [r for _, r in heads]
    if style == "mintlify":
        return numbered([slug_mintlify(r) for r in raws], "-", 2)
    if style == "github":
        return numbered([slug_github(r) for r in raws], "-", 1)
    return numbered([slug_mkdocs(r) for r in raws], "_", 1)


# ---------------------------------------------------------------- the tree

class Tree:
    def __init__(self, src, repo):
        self.src, self.repo = src, repo
        self.files = {}
        for p in sorted(src.rglob("*")):
            rel = p.relative_to(src).as_posix()
            if p.is_file() and "__pycache__" not in rel and p.name != ".DS_Store":
                self.files[rel] = p.read_bytes()
        self.pages = [f for f in self.files if f.endswith(".md")]
        self.renamed = {}
        for f in self.pages:
            if posixpath.basename(f) in RENAME:
                new = posixpath.join(posixpath.dirname(f), RENAME[posixpath.basename(f)])
                if new in self.files:
                    raise Problem(f"{f} and {new} both exist")
                self.renamed[f] = new
            elif posixpath.basename(f) in RESERVED:
                raise Problem(f"{f}: Mintlify does not serve a file of this name")
        self.texts = {f: self.files[f].decode() for f in self.pages}
        self.cache = {}

    def new_name(self, page):
        return self.renamed.get(page, page)

    def heads(self, page):
        """(level, raw) of every heading, and how many the title took."""
        if page not in self.cache:
            front, body = split_frontmatter(self.texts[page])
            self.cache[page] = (headings(body), front)
        return self.cache[page]


# ---------------------------------------------------------------- converting

class Report:
    def __init__(self):
        self.comments = []
        self.outside = []
        self.anchors = []
        self.escapes = collections.Counter()
        self.admonitions = []
        self.tabs = []
        self.moved = []
        self.broken = []
        self.indented = []


def indented_block(lines, i):
    """The lines of an admonition or tab that starts before lines[i]."""
    body = []
    while i < len(lines) and (not lines[i].strip() or lines[i].startswith("    ")):
        body.append(lines[i][4:] if lines[i].strip() else "")
        i += 1
    while body and not body[-1]:
        body.pop()
        i -= 1
    while body and not body[0]:
        body.pop(0)
    return body, i


def blocks_to_components(body, page, report):
    lines, out, i, fence, tabs = body.split("\n"), [], 0, None, []

    def close_tabs():
        if tabs:
            out.extend(["<Tabs>"] + tabs + ["</Tabs>", ""])
            tabs.clear()

    while i < len(lines):
        line = lines[i]
        m = FENCE.match(line)
        if fence:
            if m and m[2][0] == fence[0] and len(m[2]) >= len(fence) and not m[3].strip():
                fence = None
            out.append(line)
            i += 1
            continue
        adm = re.match(r'^(!!!|\?\?\?\+?)[ \t]+([\w-]+)(?:[ \t]+[\w-]+)*?(?:[ \t]+"(.*)")?[ \t]*$', line)
        tab = re.match(r'^===\+?!?[ \t]+"(.*)"[ \t]*$', line)
        if adm:
            close_tabs()
            inner, i = indented_block(lines, i + 1)
            name = ADMONITIONS.get(adm[2], "Note")
            if adm[1] != "!!!":
                raise Problem(f"{page}: collapsible blocks (???) are not handled")
            title = f" title={json.dumps(adm[3], ensure_ascii=False)}" if adm[3] else ""
            report.admonitions.append((page, adm[2], name))
            out.extend([f"<{name}{title}>", ""] + blocks_to_components("\n".join(inner), page, report).split("\n") + ["", f"</{name}>"])
            continue
        if tab:
            inner, i = indented_block(lines, i + 1)
            report.tabs.append((page, tab[1]))
            tabs.extend([f"<Tab title={json.dumps(tab[1], ensure_ascii=False)}>", ""]
                        + blocks_to_components("\n".join(inner), page, report).split("\n") + ["", "</Tab>"])
            while i < len(lines) and not lines[i].strip():
                i += 1
            continue
        if line.strip():
            close_tabs()
        if m:
            fence = m[2]
        out.append(line)
        i += 1
    close_tabs()
    return "\n".join(out)


FLAG = re.compile(r"--[A-Za-z][\w-]*(?:=[^\s,;:()\[\]`|]*[^\s,;:.()\[\]`|])?")
LIST_ITEM = re.compile(r"^ {0,3}(?:[-*+]|\d{1,9}[.)])(?:\s|$)")


def quote_flags(chunk):
    """Puts long options that stand in prose into code spans: Mintlify's
    typography turns a bare -- into a dash, and no escape stops it."""
    out, skip = [], 0
    for kind, text, start in tokens(chunk):
        if start < skip:
            continue
        if kind == "char" and text == "-" and chunk[start - 1:start] not in ("-",) \
                and not (start and chunk[start - 1].isalnum()):
            m = FLAG.match(chunk, start)
            if m:
                text, skip = f"`{m[0]}`", m.end()
        out.append(text)
    return "".join(out)


def indented_to_fences(body, page, found=None):
    """MDX has no indented code blocks: makes fenced blocks of them."""
    lines, out, i, fence, in_list, blank = body.split("\n"), [], 0, None, False, True
    while i < len(lines):
        line = lines[i]
        m = FENCE.match(line)
        wide = line.expandtabs(4)
        indent = len(wide) - len(wide.lstrip(" "))
        if fence:
            if m and m[2][0] == fence[0] and len(m[2]) >= len(fence) and not m[3].strip():
                fence = None
        elif line.strip() and indent >= 4 and blank and not in_list:
            block = []
            while i < len(lines) and (not lines[i].strip() or lines[i].startswith(("\t", "    "))):
                block.append(lines[i][1:] if lines[i].startswith("\t") else lines[i][4:])
                i += 1
            while not block[-1].strip():
                block.pop()
                i -= 1
            ticks = "```"
            while any(ticks in l for l in block):
                ticks += "`"
            out += [ticks] + block + [ticks]
            if found is not None:
                found.append((page, "\n".join(block)))
            blank = False
            continue
        elif line.strip():
            if LIST_ITEM.match(line):
                in_list = True
            elif indent == 0 and blank:
                in_list = False
            if in_list and blank and indent >= 10:
                raise Problem(f"{page}: an indented code block inside a list; fence it by hand")
            if m:
                fence = m[2]
        blank = not line.strip() and not fence
        out.append(line)
        i += 1
    return "\n".join(out)


def rewrite_target(tree, page, dest, report):
    """The link that replaces dest on this page. Relative, with ./ or ../, so
    that both Mintlify and GitHub follow it."""
    angled = dest.startswith("<")
    url = dest[1:-1] if angled else dest
    if not url or SCHEME.match(url) or url.startswith("//"):
        return dest
    path, _, anchor = url.partition("#")
    target = page
    if path:
        if path.startswith("/"):
            report.broken.append((page, dest, "root-relative link"))
            return dest
        target = posixpath.normpath(posixpath.join("docs", posixpath.dirname(page), unquote(path)))
        inside = target.startswith("docs/") or target == "docs"
        rel = target[5:] if inside else None
        if rel is not None and rel not in tree.files:
            for index in ("index.md", "README.md"):
                if posixpath.join(rel, index).lstrip("./") in tree.files:
                    rel = posixpath.join(rel, index)
        servable = rel is not None and rel in tree.files and not rel.startswith("requirements.")
        if rel is None or not servable:
            on_disk = tree.repo / target
            if not on_disk.exists():
                report.broken.append((page, dest, "no such file"))
                return dest
            kind = "tree" if on_disk.is_dir() else "blob"
            new = f"{REPO_URL}/{kind}/{BRANCH}/{quote(target)}" + (f"#{anchor}" if anchor else "")
            report.outside.append((page, url, new))
            return new
        target = rel
    new_anchor = anchor
    if anchor and target.endswith(".md"):
        heads, front = tree.heads(target)
        wanted = unquote(anchor)
        quoted = [(level, quote_flags(raw)) for level, raw in heads]
        mint = anchors(quoted, "mintlify")
        styles = ("github", "mkdocs", "mintlify") if front is None else ("mintlify", "github", "mkdocs")
        index = next((anchors(heads, s).index(wanted) for s in styles
                      if wanted in anchors(heads, s)), None)
        if index is None:
            report.broken.append((page, dest, "no such heading"))
        elif index == 0 and front is None and title_heading(tree.texts[target]) is not None:
            new_anchor = ""
        else:
            # The title heading leaves the body, so it no longer counts.
            if front is None and title_heading(tree.texts[target]) is not None:
                mint = [""] + anchors(quoted[1:], "mintlify")  # the title has none
            new_anchor = mint[index]
            new_anchor = new_anchor.replace(" ", "%20").replace("(", "%28").replace(")", "%29").replace("<", "%3C").replace(">", "%3E")
        if new_anchor != anchor:
            report.anchors.append((page, url, anchor, new_anchor))
    if path:
        new_path = posixpath.relpath(tree.new_name(target), posixpath.dirname(page) or ".")
        if not new_path.startswith("../"):
            new_path = "./" + new_path
        new = quote(new_path, safe="/.-_~")
    else:
        new = ""
    if new_anchor or not path:
        new += "#" + new_anchor
    return f"<{new}>" if angled else new


def fix_tag(text):
    m = TAG.fullmatch(text)
    if not m:
        raise Problem(f"cannot read the tag {text!r}")
    slash, name, attrs, selfclose = m.groups()
    attrs = re.sub(r"(\s)class=", r"\1className=", attrs)

    def style(s):
        pairs = [p.split(":", 1) for p in s[2].split(";") if ":" in p]
        inner = ", ".join(f"{re.sub(r'-(\w)', lambda c: c[1].upper(), k.strip())}: {json.dumps(v.strip())}" for k, v in pairs)
        return f"{s[1]}style={{{{{inner}}}}}"

    attrs = re.sub(r"(\s)style=\"([^\"]*)\"", style, attrs)
    if name in VOID and not slash:
        return f"<{name}{attrs.rstrip()} />"
    return f"<{slash}{name}{attrs}{' /' if selfclose else ''}>"


def ref_comment(inner):
    return "[//]: # (%s)" % re.sub(r"([\\()])", r"\\\1", " ".join(inner.split()))


def separate_comments(text):
    """Puts a blank line before a comment that follows a line of text, where it
    would be shown as part of the paragraph."""
    out = []
    for line in text.split("\n"):
        if out and out[-1].strip() and re.match(r"[ \t]*" + REFCOMMENT, line) \
                and not re.match(r"[ \t]*" + REFCOMMENT, out[-1]):
            out.append("")
        out.append(line)
    return "\n".join(out)


def convert_prose(tree, page, chunk, report):
    quoted = quote_flags(chunk)
    report.escapes["long option put in a code span"] += (len(quoted) - len(chunk)) // 2
    chunk = quoted
    out = []
    in_heading_id = False
    for kind, text, start in tokens(chunk):
        if kind == "comment":
            inner = text[4:-3]
            report.comments.append((page, inner.strip()))
            line_start = chunk.rfind("\n", 0, start) + 1
            rest = chunk[start + len(text):].split("\n", 1)[0]
            if chunk[line_start:start].strip() or rest.strip():
                text = "{/*" + inner.replace("*/", "* /") + "*/}"
            else:
                text = ref_comment(inner)
        elif kind == "autolink":
            url = text[1:-1]
            text = f"[{url}]({url if SCHEME.match(url) else 'mailto:' + url})"
            report.escapes["autolink"] += 1
        elif kind == "tag":
            fixed = fix_tag(text)
            report.escapes["tag made valid JSX"] += fixed != text
            text = fixed
        elif kind == "dest":
            text = rewrite_target(tree, page, text, report)
        elif kind == "char":
            if text == "{" and re.match(r"\{#[\w-]+\}[ \t]*(\n|$)", chunk[start:]) and \
                    HEADING.match(chunk[chunk.rfind("\n", 0, start) + 1:].split("\n")[0]):
                in_heading_id = True
            elif text in "{}" and not in_heading_id:
                text = "\\" + text
                report.escapes["brace"] += 1
            elif text == "}":
                in_heading_id = False
            elif text == "<":
                text = "\\<"
                report.escapes["<"] += 1
            elif text == "~" and chunk[start - 1:start] != "~" and chunk[start + 1:start + 2] != "~":
                text = "\\~"
                report.escapes["~"] += 1
        out.append(text)
    result = separate_comments("".join(out))

    def refdef(m):
        return m[1] + rewrite_target(tree, page, m[2], report)

    return REFDEF.sub(refdef, result)


def title_heading(text):
    """The heading that becomes the title: the first thing on the page, an H1,
    or the H2 that Cobra starts its pages with. Returns (level, raw)."""
    front, body = split_frontmatter(text)
    if front is not None:
        return None
    body = re.sub(r"\A" + LEAD, "", body, flags=re.S)
    m = HEADING.match(body.split("\n", 1)[0])
    return (len(m[1]), m[2]) if m and len(m[1]) <= 2 else None


def lead_sentence(page, body):
    """Takes the first paragraph out of the body if it is one plain sentence."""
    m = re.match(r"\A(" + LEAD + r")([^\n]+)\n(\n|\Z)", body, flags=re.S)
    if not m:
        return None, body
    line = m[2].strip()
    generated = page.startswith("reference/cli/")
    if (len(line) > 160 or not re.match(r"[A-Z]", line) or re.search(r"[`*\[\]<>{}|\\_~#]|: *$|\. [A-Z]", line)
            or not (line.endswith(".") or generated)):
        return None, body
    return line, body[:m.start(2)] + body[m.end():]


def convert_page(tree, page, sidebar, report):
    front, body = split_frontmatter(tree.texts[page])
    meta = read_front(front)
    new_front = front
    if front is None:
        head = title_heading(tree.texts[page])
        if head:
            title = plain(head[1])
            body = re.sub(r"\A((?:\s*<!--.*?-->)*\s*)[^\n]*(\n|\Z)", lambda m: m[1], body, count=1, flags=re.S)
            body = re.sub(r"\A((?:\s*<!--.*?-->)*)\n*", lambda m: m[1].strip("\n") + "\n\n" if m[1].strip() else "", body, flags=re.S)
        else:
            title = sidebar or posixpath.basename(page)[:-3]
        lines = [f"title: {json.dumps(title, ensure_ascii=False)}"]
        if sidebar and sidebar != title:
            lines.append(f"sidebarTitle: {json.dumps(sidebar, ensure_ascii=False)}")
        description, body = lead_sentence(page, body)
        if description:
            lines.append(f"description: {json.dumps(description, ensure_ascii=False)}")
            report.moved.append((page, description))
        new_front = "\n".join(lines) + "\n"
    elif sidebar and "sidebarTitle" not in meta and sidebar != meta.get("title"):
        new_front = front + f"sidebarTitle: {json.dumps(sidebar, ensure_ascii=False)}\n"
    body = indented_to_fences(blocks_to_components(body, page, report), page, report.indented)
    out = []
    for kind, text in segments(body):
        out.append(text if kind == "fence" else convert_prose(tree, page, text, report))
    return f"---\n{new_front}---\n\n" + "".join(out).lstrip("\n")


# ---------------------------------------------------------------- navigation

def read_mkdocs_nav(path):
    """The nav of mkdocs.yml as [(title or None, target or [children])]."""
    lines, inside, items = path.read_text().splitlines(), False, []
    for line in lines:
        if line.startswith("nav:"):
            inside = True
        elif inside:
            if line and not line[0].isspace():
                break
            m = re.match(r"^( *)- (.*?)\s*$", line)
            if m:
                items.append((len(m[1]), m[2]))
            elif line.strip() and not line.strip().startswith("#"):
                raise Problem(f"mkdocs.yml: cannot read the nav line {line!r}")

    def scalar(s):
        return json.loads(s) if s.startswith('"') else s.strip("'")

    def build(i, indent):
        out = []
        while i < len(items) and items[i][0] == indent:
            text = items[i][1]
            m = re.match(r'^("[^"]*"|\'[^\']*\'|[^:"\']+?):(?: +(.*))?$', text)
            i += 1
            if not m:
                out.append((None, scalar(text)))
            elif m[2]:
                out.append((scalar(m[1]), scalar(m[2])))
            else:
                children, i = build(i, items[i][0])
                out.append((scalar(m[1]), children))
        return out, i

    return build(0, items[0][0])[0] if items else []


def page_id(name):
    return name[:-3]


def make_docs_json(tree, mkdocs):
    nav = read_mkdocs_nav(mkdocs)
    renamed = {v: k for k, v in tree.renamed.items()}
    names = {tree.new_name(p) for p in tree.pages}
    used, sidebar, external = set(), {}, []

    def resolve(target):
        new = tree.new_name(target)
        if new not in names and posixpath.basename(new) == "README.md":
            new = posixpath.join(posixpath.dirname(new), "index.md")
        if new not in names:
            raise Problem(f"mkdocs.yml lists {target}, which is not in docs/")
        used.add(new)
        return new

    def walk(entries):
        out = []
        for title, target in entries:
            if isinstance(target, list):
                out.append({"group": title, "pages": walk(target)})
            elif SCHEME.match(target):
                external.append((title, target))
            else:
                new = resolve(target)
                if title:
                    sidebar[renamed.get(new, new)] = title
                out.append(page_id(new))
        return out

    main = walk(nav)

    # The generated subcommand pages hang under the page of the root command.
    cli = sorted(n for n in names - used if re.match(r"reference/cli/gocasso_.*\.md$", n))

    def nest(entries):
        for i, e in enumerate(entries):
            if isinstance(e, dict):
                nest(e["pages"])
            elif e == "reference/cli/gocasso" and cli:
                title = sidebar.get("reference/cli/gocasso.md", "Command line")
                entries[i] = {"group": title, "root": e, "pages": [page_id(c) for c in cli]}
                used.update(cli)

    nest(main)
    groups = [("Planning", r"planning/[^/]+$"), ("Planning appendix", r"planning/appendix/"),
              ("Spikes", r"spikes/"), ("Acceptance reports", r"qa/"), ("Releasing", r"releasing\.md$"),
              ("Other pages", r"")]
    history = []
    for title, pattern in groups:
        found = sorted((n for n in names - used if re.match(pattern, n)),
                       key=lambda n: (posixpath.dirname(n), posixpath.basename(n) != "index.md", n))
        if found:
            used.update(found)
            history.append({"group": title, "pages": [page_id(n) for n in found]})
    tabs = [{"tab": "Documentation", "pages": main}]
    tabs += [{"tab": t, "href": h} for t, h in external]
    if history:
        tabs.append({"tab": HISTORY_TAB, "groups": history})
    description = re.search(r"^site_description:\s*(.*)$", mkdocs.read_text(), re.M)
    config = {
        "$schema": "https://mintlify.com/docs.json",
        "theme": "mint",
        "name": "gocasso",
        "description": description[1] if description else "",
        "colors": {"primary": PRIMARY},
        "styling": {"latex": False},
        "navigation": {"tabs": tabs},
        "navbar": {"links": [{"type": "github", "href": REPO_URL}]},
        "footer": {"socials": {"github": REPO_URL}},
    }
    redirects = []
    for new in sorted(names):
        if posixpath.basename(new) == "index.md" and posixpath.dirname(new):
            old = posixpath.join(posixpath.dirname(new), "README")
            redirects.append({"source": "/" + old, "destination": "/" + page_id(new)})
    if redirects:
        config["redirects"] = redirects
    return config, sidebar


def nav_pages(node):
    if isinstance(node, str):
        yield node
        return
    if isinstance(node, list):
        for n in node:
            yield from nav_pages(n)
        return
    if "root" in node:
        yield node["root"]
    for key in ("tabs", "groups", "pages"):
        if key in node:
            yield from nav_pages(node[key])


def convert(tree, mkdocs):
    report = Report()
    if mkdocs.exists():
        config, sidebar = make_docs_json(tree, mkdocs)
    elif "docs.json" in tree.files:
        config, sidebar = json.loads(tree.files["docs.json"]), {}
        listed = set(nav_pages(config["navigation"]))
        for name in sorted(listed - {page_id(tree.new_name(p)) for p in tree.pages}):
            report.broken.append(("docs.json", name, "listed, but there is no such page"))
        missing = sorted(page_id(tree.new_name(p)) for p in tree.pages if page_id(tree.new_name(p)) not in listed)
        if missing:
            history = next(t for t in config["navigation"]["tabs"] if t["tab"] == HISTORY_TAB)
            history["groups"].append({"group": "Unsorted", "pages": missing})
    else:
        raise Problem("neither mkdocs.yml nor docs.json: there is no navigation to use")
    out = {f: data for f, data in tree.files.items() if not f.endswith(".md")}
    for page in tree.pages:
        out[tree.new_name(page)] = convert_page(tree, page, sidebar.get(page), report).encode()
    out["docs.json"] = (json.dumps(config, indent=2, ensure_ascii=False) + "\n").encode()
    if any(f.startswith("requirements.") for f in out):
        out.setdefault(IGNORE_FILE, IGNORE_TEXT.encode())
    return out, config, report


# ---------------------------------------------------------------- checking

def fences(body):
    """(info string, block with the opening fence's indent removed)."""
    out = []
    for kind, text in segments(body):
        if kind == "fence":
            lines = text.split("\n")
            indent = len(lines[0]) - len(lines[0].lstrip(" "))
            text = "\n".join(l[min(indent, len(l) - len(l.lstrip(" "))):] for l in lines).rstrip("\n")
            first = FENCE.match(text.split("\n")[0])
            out.append((first[3].strip() if first else "", text))
    return out


def prose(body):
    return "".join(t for k, t in segments(body) if k == "text")


def tables(body):
    out, current = [], []
    for line in prose(body).split("\n") + [""]:
        s = line.strip()
        if s.startswith("|"):
            cells = [c.strip() for c in re.split(r"(?<!\\)\|", s.strip("|"))]
            cells = [re.sub(r"\]\([^)]*\)", "]", c) for c in cells]
            cells = [re.sub(r"\\([{}<~])", r"\1", c).replace("<br />", "<br>") for c in cells]
            current.append(cells)
        elif current:
            out.append(current)
            current = []
    return out


def links(body):
    """Every link and image target, in order."""
    out = []
    for kind, chunk in segments(body):
        if kind != "text":
            continue
        for k, text, _ in tokens(chunk):
            if k == "dest":
                out.append(text.strip("<>"))
            elif k == "autolink":
                out.append(text[1:-1])
            elif k == "tag":
                out += re.findall(r"(?:href|src)=\"([^\"]*)\"", text)
        out += [m[2].strip("<>") for m in REFDEF.finditer(chunk)]
    return out


def words(body):
    text = prose(body)
    text = COMMENTS.sub(" ", text)
    text = re.sub(r"^(!!!|===)\s+[\w-]*", " ", text, flags=re.M)
    text = re.sub(r"\]\([^)]*\)", "]", text)
    text = re.sub(r"<((?:https?|mailto):[^>]*)>", r"\1", text)
    text = re.sub(r"\[(https?://[^\]]*)\]", r"\1", text)
    text = re.sub(r"</?(?:%s)\b[^>]*>" % "|".join(HTML_TAGS | COMPONENTS), " ", text)
    text = text.replace("\\", "")
    return sum(1 for w in text.split() if re.search(r"\w", w))


def meaning(page, link, files, heads, title_level, repo, styles):
    """What a link points to, independent of how it is written: a file of the
    tree and the number of a heading in it, a file of the repository, or a URL."""
    prefix = re.match(re.escape(REPO_URL) + r"/(?:blob|tree)/" + BRANCH + r"/([^#]*)(#.*)?$", link)
    if prefix and (repo / unquote(prefix[1])).exists():
        return ("repo", posixpath.normpath(unquote(prefix[1])), (prefix[2] or "")[1:])
    if SCHEME.match(link) or link.startswith("//"):
        return ("url", link[7:] if link.startswith("mailto:") else link)
    path, _, anchor = link.partition("#")
    target = page
    if path:
        full = posixpath.normpath(posixpath.join("docs", posixpath.dirname(page), unquote(path)))
        rel = full[5:]
        if not full.startswith("docs") or rel not in files:
            for index in ("index.md", "README.md"):
                if full.startswith("docs") and posixpath.join(rel, index) in files:
                    rel = posixpath.join(rel, index)
        if not full.startswith("docs") or rel not in files or rel.startswith("requirements."):
            return ("repo", full, anchor) if (repo / full).exists() else ("MISSING", full)
        target = rel
    number = None
    if anchor:
        hs = heads[target]
        level = title_level.get(target)
        # number counts from the title heading, which the result keeps in its
        # frontmatter and not in its body.
        for style in styles:
            slugs = anchors(hs, style)
            if unquote(anchor) in slugs:
                number = slugs.index(unquote(anchor)) + (1 if style == "mintlify" and level else 0)
                break
        if number is None:
            number = "MISSING #" + anchor
        if number == 0 and level:
            number = None
    return ("file", target, number)


def comment_texts(body):
    out = []
    for kind, chunk in segments(body):
        if kind != "text":
            continue
        for k, text, _ in tokens(chunk):
            if k == "comment":
                out.append(" ".join(text[4:-3].split()))
            elif k == "mdxcomment":
                out.append(" ".join(text[3:-3].split()))
            elif k == "refcomment":
                out.append(re.sub(r"\\(.)", r"\1", text[text.index("(") + 1:-1]))
    return out


def check(tree, out, config, mkdocs, report):
    """Compares the source tree with the result. Returns (rows, failures)."""
    failures = []
    fail = failures.append
    new_pages = sorted(f for f in out if f.endswith(".md"))
    expected = sorted(tree.new_name(p) for p in tree.pages)
    if new_pages != expected:
        fail(f"page sets differ: {set(expected) ^ set(new_pages)}")
    for f, data in tree.files.items():
        if not f.endswith(".md") and f not in GENERATED_FILES and not f.startswith("requirements.") and out.get(f) != data:
            fail(f"{f}: missing or changed")
    old_of = {tree.new_name(p): p for p in tree.pages}
    src_bodies, dst_bodies, src_heads, dst_heads, titles = {}, {}, {}, {}, {}
    for p in tree.pages:
        front, body = split_frontmatter(tree.texts[p])
        src_bodies[p] = body
        src_heads[p] = headings(body)
        head = title_heading(tree.texts[p])
        if head:
            titles[p] = head[0]
        n = tree.new_name(p)
        if n in out:
            f2, b2 = split_frontmatter(out[n].decode())
            if not DECORATION.search(src_bodies[p]):
                b2 = DECORATION.sub("", b2)
            dst_bodies[p] = (read_front(f2), b2)
            dst_heads[p] = headings(b2)
    src_files = set(tree.files)
    dst_files = {old_of.get(f, f) for f in out}
    totals = collections.Counter()
    rows = []
    for p in tree.pages:
        if p not in dst_bodies:
            continue
        meta, body = dst_bodies[p]
        source = src_bodies[p]
        hs, hd = src_heads[p], dst_heads[p]
        if p in titles:
            if meta.get("title") != plain(hs[0][1]):
                fail(f"{p}: title {meta.get('title')!r} is not the first heading")
            rest = hs[1:]
        else:
            rest = hs
        if not meta.get("title"):
            fail(f"{p}: no title")
        if [(l, plain(r)) for l, r in rest] != [(l, plain(r)) for l, r in hd]:
            fail(f"{p}: headings differ")
        indented = []
        normal = indented_to_fences(blocks_to_components(source, p, Report()), p, indented)
        cs, cd = fences(normal), fences(body)
        # Every line of an indented block is in the result, less one indent.
        for _, block in indented:
            if block not in "\n".join(t for _, t in cd):
                fail(f"{p}: an indented code block changed")
        ds = [hashlib.sha256(t.encode()).hexdigest() for _, t in cs]
        dd = [hashlib.sha256(t.encode()).hexdigest() for _, t in cd]
        if ds != dd or [i for i, _ in cs] != [i for i, _ in cd]:
            fail(f"{p}: code blocks differ ({len(cs)} in, {len(cd)} out)")
        # Also as raw lines, outside admonitions, whose indent goes away.
        if not indented and not re.search(r"^(!!!|===) ", source, re.M):
            raw_s = [t.rstrip("\n") for k, t in segments(source) if k == "fence"]
            raw_d = [t.rstrip("\n") for k, t in segments(body) if k == "fence"]
            if raw_s != raw_d:
                fail(f"{p}: code blocks changed byte for byte")
        ts, td = tables(source), tables(body)
        if [[[c.replace("`", "") for c in r] for r in t] for t in ts] != [[[c.replace("`", "") for c in r] for r in t] for t in td]:
            fail(f"{p}: tables differ")
        ls, ld = links(blocks_to_components(source, p, Report())), links(body)
        if len(ls) != len(ld):
            fail(f"{p}: {len(ls)} links in, {len(ld)} out")
        for a, b in zip(ls, ld):
            styles = ("mintlify",) if split_frontmatter(tree.texts[p])[0] is not None else ("github", "mkdocs", "mintlify")
            x = meaning(p, a, src_files, src_heads, titles, tree.repo, styles)
            back = b
            path, sep, anchor = b.partition("#")
            if path and not SCHEME.match(path):
                full = posixpath.normpath(posixpath.join(posixpath.dirname(p), unquote(path)))
                if full in old_of:
                    back = posixpath.relpath(old_of[full], posixpath.dirname(p) or ".") + sep + anchor
                if not path.startswith(("./", "../")):
                    fail(f"{p}: {b} has no ./ or ../, so Mintlify does not resolve it")
            y = meaning(p, back, dst_files, dst_heads, titles, tree.repo, ("mintlify",))
            if "MISSING" in str(x) or "MISSING" in str(y) or x != y:
                fail(f"{p}: link {a} -> {b}: {x} became {y}")
        images = [u for u in re.findall(r"!\[[^\]]*\]\(([^)\s]+)", prose(body)) if not SCHEME.match(u)]
        for u in images:
            if posixpath.normpath(posixpath.join(posixpath.dirname(p), unquote(u))) not in out:
                fail(f"{p}: image {u} does not resolve")
        images_in = len(re.findall(r"!\[", prose(source)))
        if images_in != len(re.findall(r"!\[", prose(body))):
            fail(f"{p}: the number of images changed")
        ws = words(normal)
        wd = words(body) + words(meta.get("description", "") if "description" not in read_front(split_frontmatter(tree.texts[p])[0]) else "")
        if p in titles:
            ws -= words("# " + hs[0][1])
        if abs(wd - ws) > 0.01 * ws:
            rows.append(("words", p, ws, wd))
        callouts = sum(len(re.findall(r"^<%s\b" % c, prose(body), re.M)) for c in CALLOUTS)
        marks = len(re.findall(r"^(?:!!!|\?\?\?\+?) ", prose(source), re.M))
        marks += sum(len(re.findall(r"^<%s\b" % c, prose(source), re.M)) for c in CALLOUTS)
        if callouts != marks:
            fail(f"{p}: {marks} admonitions, {callouts} callouts")
        tabs_in = len(re.findall(r"^===", prose(source), re.M))
        if tabs_in and tabs_in != len(re.findall(r"^<Tab title", prose(body), re.M)):
            fail(f"{p}: tabs lost")
        if re.search(r"\[\^[^\]]+\]", re.sub(r"`[^`]*`", "", prose(source))):
            fail(f"{p}: footnotes are not handled")
        said, kept = comment_texts(source), comment_texts(body)
        comments_in, comments_out = len(said), len(kept)
        if said != kept:
            fail(f"{p}: comments differ ({comments_in} in, {comments_out} out)")
        totals.update({"indented_in": len(indented), "indented_out": len(indented),
                       "headings_in": len(hs), "headings_out": len(hd) + (p in titles),
                       "code_in": len(cs), "code_out": len(cd), "tables_in": len(ts), "tables_out": len(td),
                       "links_in": len(ls), "links_out": len(ld), "images_in": images_in,
                       "images_out": len(images), "words_in": ws, "words_out": wd,
                       "admonitions_in": marks, "callouts_out": callouts, "comments_in": comments_in,
                       "comments_out": comments_out})
    totals.update({"pages_in": len(tree.pages), "pages_out": len(new_pages),
                   "assets_in": sum(f.endswith(".png") for f in tree.files),
                   "assets_out": sum(f.endswith(".png") for f in out)})
    # Navigation: every page once, and the MkDocs nav as it was.
    listed = list(nav_pages(config["navigation"]))
    wanted = sorted(page_id(f) for f in new_pages)
    if sorted(listed) != wanted:
        fail(f"navigation: missing {set(wanted) - set(listed)}, extra {set(listed) - set(wanted)}, "
             f"twice {[p for p, n in collections.Counter(listed).items() if n > 1]}")
    if mkdocs.exists():
        def title_of(pid):
            meta = read_front(split_frontmatter(out[pid + ".md"].decode())[0])
            return meta.get("sidebarTitle", meta.get("title"))

        def flat_old(entries):
            for title, target in entries:
                if isinstance(target, list):
                    yield ("group", title)
                    yield from flat_old(target)
                    yield ("end", title)
                elif SCHEME.match(target):
                    yield ("external", title, target)
                else:
                    new = tree.new_name(target)
                    if new not in out:
                        new = new.replace("README.md", "index.md")
                    yield ("page", page_id(new), title or title_of(page_id(new)))

        def flat_new(entries):
            for e in entries:
                if isinstance(e, str):
                    yield ("page", e, title_of(e))
                elif "root" in e:
                    yield ("page", e["root"], e["group"])
                else:
                    yield ("group", e["group"])
                    yield from flat_new(e["pages"])
                    yield ("end", e["group"])

        old = list(flat_old(read_mkdocs_nav(mkdocs)))
        new = list(flat_new(config["navigation"]["tabs"][0]["pages"]))
        new += [("external", t["tab"], t["href"]) for t in config["navigation"]["tabs"] if "href" in t]
        if old != new:
            fail(f"navigation differs from mkdocs.yml: {[x for x in old if x not in new]} / {[x for x in new if x not in old]}")
        totals.update({"nav_in": sum(x[0] in ("page", "external") for x in old),
                       "nav_out": sum(x[0] in ("page", "external") for x in new)})
    # Running the converter again must change nothing.
    again = Tree.__new__(Tree)
    again.src, again.repo, again.files, again.renamed, again.cache = tree.src, tree.repo, out, {}, {}
    again.pages = new_pages
    again.texts = {f: out[f].decode() for f in new_pages}
    out2, _, _ = convert(again, mkdocs)
    changed = [f for f in set(out) | set(out2) if out.get(f) != out2.get(f)]
    if changed:
        fail(f"not idempotent: {sorted(changed)[:5]}")
    for page, dest, why in report.broken:
        fail(f"{page}: {dest}: {why}")
    return totals, rows, failures


def print_check(totals, rows, failures):
    print(f"{'compared':<24}{'in':>9}{'out':>9}")
    for key in ("pages", "headings", "code", "indented", "tables", "links", "images", "assets", "words",
                "admonitions", "comments", "nav"):
        out_key = "callouts_out" if key == "admonitions" else key + "_out"
        label = {"code": "code blocks", "indented": "  of them were indented", "assets": "PNG files", "words": "words of prose",
                 "admonitions": "admonitions/callouts", "nav": "mkdocs nav entries"}.get(key, key)
        print(f"{label:<24}{totals[key + '_in']:>9}{totals[out_key]:>9}")
    print(f"pages whose word count differs by more than 1%: {len(rows)}")
    for _, page, a, b in rows:
        print(f"  {page}: {a} -> {b}")
    print(f"failures: {len(failures)}")
    for f in failures[:60]:
        print("  FAIL", f)


def print_report(report, tree):
    print(f"renamed (Mintlify never serves README.md): {tree.renamed}")
    print(f"admonitions: {report.admonitions}")
    print(f"tabs: {report.tabs}")
    print(f"indented code blocks fenced: {len(report.indented)} on {sorted({p for p, _ in report.indented})}")
    print(f"escapes and rewrites: {dict(report.escapes)}")
    print(f"first paragraphs moved to description: {len(report.moved)}")
    kinds = collections.Counter(re.split(r"[:,]| by | from ", c)[0] for _, c in report.comments)
    print(f"HTML comments made MDX comments: {len(report.comments)} {dict(kinds)}")
    print(f"anchors rewritten: {len(report.anchors)}")
    for a in report.anchors:
        print(f"  {a[0]}: {a[1]}: #{a[2]} -> #{a[3]}")
    print(f"links to outside docs/ made repository URLs: {len(report.outside)}")
    for a in report.outside:
        print(f"  {a[0]}: {a[1]} -> {a[2]}")


def lint(tree, mkdocs):
    """Fails if a page has anything that a conversion would change or complain
    of: in a converted tree these are mistakes made by hand."""
    out, _, report = convert(tree, mkdocs)
    found = 0
    for name in sorted(set(tree.files) | set(out)):
        if tree.files.get(name) == out.get(name):
            continue
        found += 1
        old = tree.files.get(name, b"").decode(errors="replace").splitlines()
        new = out.get(name, b"").decode(errors="replace").splitlines()
        print(f"{name}: not as it should be:")
        for line in list(difflib.unified_diff(old, new, "is", "should be", n=0, lineterm=""))[:12]:
            print("  " + line[:200])
    for page, dest, why in report.broken:
        found += 1
        print(f"{page}: {dest}: {why}")
    print(f"{len(tree.pages)} pages, {found} problems")
    return 1 if found else 0


def read_result(root):
    out = {p.relative_to(root).as_posix(): p.read_bytes() for p in sorted(root.rglob("*"))
           if p.is_file() and "__pycache__" not in p.parts and p.name != ".DS_Store"}
    if "docs.json" not in out:
        raise Problem(f"{root} has no docs.json")
    return out


def write(out, root):
    for name, data in out.items():
        path = root / name
        if path.is_file() and path.read_bytes() == data:
            continue
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--src", default="docs", type=Path)
    ap.add_argument("--mkdocs", default="mkdocs.yml", type=Path)
    ap.add_argument("--repo", type=Path, help="repository root (default: the parent of --src)")
    ap.add_argument("--out", type=Path, help="write the project here; the directory is replaced")
    ap.add_argument("--in-place", action="store_true", help="convert --src itself")
    ap.add_argument("--check", action="store_true", help="compare source and result; fail on any loss")
    ap.add_argument("--report", action="store_true", help="list what was rewritten")
    ap.add_argument("--against", type=Path, help="with --check: compare --src with this converted tree")
    ap.add_argument("--lint", action="store_true", help="fail if a converted tree has something that is not as it should be")
    args = ap.parse_args()
    if args.out and args.in_place:
        ap.error("--out and --in-place exclude each other")
    if not (args.out or args.in_place or args.check or args.lint):
        ap.error("give --out, --in-place, --check or --lint")
    if args.against and (not args.check or args.out or args.in_place):
        ap.error("--against goes with --check alone")
    src = args.src.resolve()
    repo = (args.repo or src.parent).resolve()
    if args.out and (args.out.resolve() == src or args.out.resolve() in src.parents or src in args.out.resolve().parents):
        ap.error("--out must not hold, or lie inside, --src")
    try:
        tree = Tree(src, repo)
        if args.lint:
            return lint(tree, args.mkdocs)
        out, config, report = convert(tree, args.mkdocs)
        failures = []
        if args.against:
            out = read_result(args.against.resolve())
            config = json.loads(out["docs.json"])
        if args.check:
            totals, rows, failures = check(tree, out, config, args.mkdocs, report)
            print_check(totals, rows, failures)
        else:
            failures = report.broken
            for b in failures:
                print("broken:", *b, file=sys.stderr)
        if args.report:
            print_report(report, tree)
        if failures:
            return 1
        if args.out:
            if args.out.exists():
                if any(args.out.iterdir()) and not (args.out / "docs.json").exists():
                    raise Problem(f"{args.out} is not empty and is not an earlier result")
                shutil.rmtree(args.out)
            write(out, args.out)
        if args.in_place:
            write(out, src)
            for old in tree.renamed:
                os.remove(src / old)
    except Problem as e:
        print("convert.py:", e, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
