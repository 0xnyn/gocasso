# Reading Terraform source: internals

What a user needs is in [a Terraform folder](../../docs/guide/inputs/terraform-folder.md) and the [configuration file](../../docs/reference/configuration.md).

The code is `internal/ingest/source`. It is a port of TerraVision's `fileparser.py` and `gitlibs.py`, and of the HCL parser they use, python-hcl2 8.2.0.

## What is read

The result has the keys of TerraVision's `tfdata`: `module_source_dict`, `all_module`, `all_output`, `all_variable`, `all_locals`, `all_resource`, `all_data`, `all_provider`, `varfile_list`, `varfile_values`, `annotations`, `ai_annotations`, `tf_comments` and `tf_unattached_comments`. Each `all_` key maps a file to its list of blocks, and is absent if there are no such blocks.

## The form of values

| HCL | Kept as |
|---|---|
| Block `resource "a" "b" { ... }` | `{"a": {"b": {...}}}`, one item in the list of its type |
| `"text"` | `text`, with escapes resolved |
| `"a-${var.b}"` | `a-${var.b}`; the expression is spaced anew |
| `5`, `1.50`, `true`, `null` | `5`, `1.5`, `True`, `None` |
| `1e5` | `${1e5}` |
| `[...]`, `{...}` | A list, a dict |
| Any other expression | Its text in `${...}`: `${merge(var.a, {b = "c"})}` |
| A bare name, as in `type = string` | `string` |
| Heredoc | Its lines, without the last newline |
| Comment | Nothing; they are collected separately |

Inside an expression, strings keep quotes and escapes, lists are `[a, b]`, objects `{a = b, c = d}`, operators have one space on each side, and newlines and comments are gone.

These quirks of python-hcl2 are kept, because later steps search the texts:

- `a = b` and `a = "b"` are the same.
- `("a")` is `${(a)}`, and `(true)` is `${(True)}`.
- `1.50` in an expression is `1.5`, and `007` is `7`.
- In `<<-` heredocs quotes and backslashes get another backslash. In `<<` they do not.
- Escapes between `%{ if }` and `%{ endif }` stay.
- A comment line right before an operator that continues an expression becomes part of its text.
- A newline or comment between a block's labels and its `{` counts as a label.

By default these are as in Terraform. TerraVision has other rules, which come back if the correction is switched off, or with `--compat terravision`:

| | By default | In TerraVision |
|---|---|---|
| Kind of an address (KW-211) | By its form | Git only if the host contains `.com`, `.net`, `.org`, `.io` or `.biz`; anything else is looked up in the public registry |
| Registry module without a version (KW-186) | The latest release; `!=` is understood | The default branch; `!=` is not understood |
| A module within a module (KW-191) | Found where `init` put it | `modules.json` is searched for the bare name of the call, so it is not found, or taken for one of the same name in the root |
| `--varfile` and `terraform.tfvars` (KW-69) | `--varfile` wins | `terraform.tfvars` wins |
| `terravision.yml` in a module (KW-41) | Not used | Replaces the one given with `--annotate` |
| No variable files (KW-189) | There are none | The `.tf` files with `variable` blocks are taken for them |

## Differences from TerraVision

| gocasso | TerraVision |
|---|---|
| Files are read in the order of their names | In the order of the file system |
| Annotations do not stay for the next run in one process | They do |
| `modules.json` wins over the cache | The cache wins |
| A registry is only asked if the module is not there | Always, so runs without network fail |
| A path that does not exist is an error | The public registry is asked for it |
| All of a package is copied from `.terraform` | Only the subfolder, so `../` in it fails |
| Private registry with a `//subfolder`, `X-Terraform-Get` with `git::` or a relative URL, a commit as `?ref=` | An error |
| A failed download leaves nothing in the cache | It can leave half a module |
| Any depth of nesting | About 240 brackets or 480 operators in a row are too deep, and the file is skipped |

## How it is checked

The parser runs on the tables that Lark generates from python-hcl2's grammar, so it accepts and rejects the same texts. The tests compare with recorded output:

| File in `testdata/hcl` | Content |
|---|---|
| `files.jsonl.gz` | The HCL files in TerraVision's repository and in ours |
| `snippets.jsonl.gz` | Every form of expression, in nine places each |
| `random.jsonl.gz` | Random HCL, and damaged HCL |
| `projects.jsonl.gz` | Whole projects, and for golden cases the state after two enrichment steps |

To record again, or after an update of python-hcl2:

```sh
tools/fixtures/run source/tables.py            # the parser's tables
tools/fixtures/run source/corpus.py record
tools/fixtures/run source/projects.py record
tools/fixtures/run source/getter.py
```

With the reference at hand, `go test -tags pyoracle -run TestLive ./internal/ingest/source/pyhcl2` compares on new random texts. For more, record first and then compare, one after the other:

```sh
tools/fixtures/run source/corpus.py live /tmp/c.jsonl.gz SEED COUNT
GOCASSO_HCL_RECORDED=/tmp/c.jsonl.gz go test -tags pyoracle -run TestLive ./internal/ingest/source/pyhcl2
tools/fixtures/run source/projects.py live /tmp/p.jsonl.gz STORE DIR...
GOCASSO_TF_RECORDED=/tmp/p.jsonl.gz GOCASSO_TF_STORE=STORE go test -tags pyoracle -run TestLive ./internal/ingest/source/sourcetest
```

`STORE` is a folder with a copy of each git repository that modules come from, by its name. Nothing is fetched.

## Wording before the site was reorganised

These passages were reworded or cut on the site. They are kept here as they were.

(`getter/classify.go`, KW-211)

With `--correction KW-73=off` it is as in TerraVision: never refreshed, and without the version in the name.

This page says what is read, in which form it is kept, and where that differs from TerraVision 0.60.

With `--correction KW-190=off` it is as in TerraVision: only

, by TerraVision.

[Usage](../../docs/guide/help/../inputs/git.md#addresses)

Switching the corrections off gives TerraVision's rules, in which

A file that python-hcl2 cannot read is skipped with a warning.
