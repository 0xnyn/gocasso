# mintlify

`docs/` is a [Mintlify](https://mintlify.com) project. `convert.py` made it from the MkDocs documentation that was there before; that migration is done, and `mkdocs.yml` is gone. What the program is still for is the check of hand-written pages. Python 3 (3.12 or later), standard library only.

```sh
python3 tools/mintlify/convert.py --lint              # part of "just docs" and of docs.yml
python3 tools/mintlify/convert.py --in-place          # correct what it can
```

`--lint` converts the tree in memory and fails if that would change a file or finds something it cannot correct: a bare brace, `<` or `~`, a long option outside a code span, an HTML comment, a `[//]: #` comment right after a paragraph line, a link without `./`, a link or anchor with no target (anchors as Mintlify makes them), a page that `docs.json` does not list, a listed page that does not exist. It does not run Mintlify; `mint validate` and `mint broken-links` do the rest.

The generators of pages write this form themselves, with `tools/mdx`.

## Rules

What the conversion did, and what `--lint` therefore expects. Code blocks and code spans are never changed.

| From | To | Why |
|---|---|---|
| `.md` | stays `.md` | The CLI parses `.md` and `.mdx` alike, as MDX |
| `README.md` in `docs/` | `index.md`, with a redirect | Mintlify never serves a file named `README.md` |
| First H1, or the H2 a CLI page starts with | `title` in frontmatter | Mintlify shows the title itself |
| MkDocs nav title that differs | `sidebarTitle` | `docs.json` entries have no titles |
| A first paragraph that is one plain sentence | `description` (moved, not copied) | It is shown under the title |
| `<!-- x -->` on its own line | `[//]: # (x)` after a blank line; `{/* x */}` inside a line | MDX does not parse HTML comments. A definition of a link that nothing uses is shown neither by Mintlify nor by GitHub; `examples/run.py` reads these |
| `!!! note`, `warning`, `tip`, ... | `<Note>`, `<Warning>`, `<Check>`, ... | |
| `=== "x"` | `<Tabs>`, `<Tab title="x">` | |
| Indented code blocks | fenced blocks without a language | MDX has no indented code |
| `{` `}` `<` `~` in prose | `\{` `\}` `\<` `\~` | MDX syntax; a lone `~` strikes through |
| `--flag` in prose | `` `--flag` `` | Mintlify's typography makes `--` a dash; escapes do not stop it |
| `<br>` | `<br />` (also `class`, `style`) | JSX |
| `<https://x>` | `[https://x](https://x)` | MDX has no autolinks |
| `x.md`, `img/x.png` | `./x.md`, `./img/x.png` | Mintlify resolves only `./` and `../`; GitHub follows both |
| Links to files outside `docs/` | `https://github.com/0xnyn/gocasso/blob/main/...` | Not part of the site |
| `#anchor` | the anchor Mintlify makes for that heading | The rules differ from MkDocs' and GitHub's |
| `$` | unchanged; `styling.latex` is `false` | Otherwise two `$` make a formula |

It stops, instead of guessing, on: `???` blocks, a page named `LICENSE.md`, `CHANGELOG.md` or `CONTRIBUTING.md`, an indented code block inside a list, a link or anchor with no target. Footnotes fail the check. Attribute lists and definition lists are not converted (`mkdocs.yml` does not enable them); braces would show as text.

Navigation when it was converted: one tab "Documentation" with the MkDocs nav in its order, "Credits" as a tab that links out, and "Project history" with every other page. Under "Command line" the root command's page heads the generated subcommand pages. `docs.json` is now edited by hand.

## Comparing two trees

```sh
python3 tools/mintlify/convert.py --src OLD --mkdocs OLD_MKDOCS_YML --repo . --check --against docs
```

`--check` compares a source with a result page by page: the set of pages, heading levels and texts, code blocks (info strings and SHA-256), table cells, every link by what it points to, images, comments, admonitions, words of prose (1 %), every MkDocs nav entry with title and order, and that a second conversion changes nothing. A `<CardGroup>` that the source does not have is left out of the comparison: it is an addition, not part of what the page said. `--out` writes a conversion elsewhere; `--report` lists what was rewritten.

## Running Mintlify

With Node 22.20 or later, not 25, and the version of the CLI that `mise.toml` and the `Justfile` pin (`just docs`, `just docs-serve`):

```sh
export DO_NOT_TRACK=1 MINTLIFY_TELEMETRY_DISABLED=1
cd docs && mint validate && mint broken-links --check-anchors --check-redirects --check-snippets
mint dev --no-open
```

`mint dev` does not log a page it cannot parse: the page says "A parsing error occurred". `mint validate` reports such pages. Do not replace the files under a running `mint dev`; it answers 500 until restarted. The CLI prints instructions for agents to deploy or claim a site; ignore them.

`slug_mintlify` in `convert.py` copies the anchor function of the client that CLI 4.3.205 downloads. It matched all anchors of the converted pages. `mint broken-links --check-anchors` is the check to keep after a CLI update.

## Documentation used

Read in December 2026, under https://www.mintlify.com/docs/ (add `.md` for the source):

- [llms.txt](https://www.mintlify.com/docs/llms.txt)
- [organize/pages](https://www.mintlify.com/docs/organize/pages): `.md` or `.mdx`, frontmatter
- [create/text](https://www.mintlify.com/docs/create/text): headings, anchors, links, comments, escaping
- [organize/navigation](https://www.mintlify.com/docs/organize/navigation)
- [organize/settings-reference](https://www.mintlify.com/docs/organize/settings-reference): `docs.json`
- [organize/mintignore](https://www.mintlify.com/docs/organize/mintignore)
- [create/redirects](https://www.mintlify.com/docs/create/redirects)
- [create/image-embeds](https://www.mintlify.com/docs/create/image-embeds), [create/files](https://www.mintlify.com/docs/create/files)
- [components/callouts](https://www.mintlify.com/docs/components/callouts)
- [customize/custom-scripts](https://www.mintlify.com/docs/customize/custom-scripts): every `.css` and `.js` in the project is loaded on every page
- [cli/install](https://www.mintlify.com/docs/cli/install), [cli/commands](https://www.mintlify.com/docs/cli/commands)
- [migration](https://www.mintlify.com/docs/migration): MkDocs is covered only by `mint migrate`, an agent workflow; not used
