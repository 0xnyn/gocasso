# Oracle

Runs the pinned TerraVision reference in-process, replays a `*-tfdata.json` debug dump, and records the state after every enrichment step. A development tool, not part of the product.

## Run it

Needs [uv](https://docs.astral.sh/uv/) and a reference checkout under `reference/` (git-ignored). It does not need Terraform, Graphviz, credentials or a network, apart from uv's first download.

```sh
tools/oracle/oracle replay <case>-tfdata.json -o out/        # one fixture
tools/oracle/oracle all -o out/                              # every fixture the reference ships
tools/oracle/oracle base <case>-tfdata.json -o out/          # recorded and rebuilt base graph only
tools/oracle/oracle steps                                    # the reference's step list
tools/oracle/oracle --reference reference/terravision all -o out/   # v0.56.4

tools/oracle/oracle golden import    # rewrite testdata/golden and testdata/plans (25 s)
tools/oracle/oracle golden probe     # order-sensitivity probe (5 min); run after import
tools/oracle/oracle golden check     # re-run every imported case; exit 1 on drift (30 s)
```

`import` clears the probe results in `case.yaml`, so run `probe` after it.

Options for `replay` and `all`: `--base rebuilt` starts from the base graph current code builds from the plan; `--shuffle keys|lists|graph|meta|all --seed N` reorders the base graph; `--unalias` loads as a live run would (see Limits).

## Get the reference

```sh
cd reference/terravision
git fetch https://github.com/patrickchugh/terravision.git refs/heads/release/v0.60.0:refs/heads/release/v0.60.0
git worktree add --detach ../terravision-0.60 5294043ca489edf389c8f680ecc9d75632bf7396
```

## What it writes

| File | Content |
|---|---|
| `steps/00-loaded.json` | State before the first step |
| `steps/NN-<step>.json` | State after step NN: `{step, changed, removed, state}` |
| `steps/19-sort_graphdict.json` | After the final sort (not in the step list; `compile_tfdata` does it) |
| `oracle-final.json` | Byte for byte what `terravision graphdata` writes |
| `manifest.json` | Reference version and commit, Python and python-hcl2 versions, input hash, step list with node and edge counts and hashes, warnings |

- `state` always holds `graphdict`. Any other key (`meta_data`, `consolidated_into`, `resource_name_map`, `bidirectional_edges`, `node_list`, `all_resource`...) appears only when the step changed it, content or order. To get the full state after step N, overlay files 00 to N on the input file, dropping what `removed` lists.
- Object key order and list order are the reference's own. Do not sort when reading.
- Python sets have no order, so they are written sorted as `{"$set": [...]}`.

## How it works

`oracle.py` reads the step list from the reference's `_enrich_graph_data` source, wraps each step function from outside, and calls the real `compile_tfdata`. Each replay runs in its own interpreter, because the reference keeps global state, with `PYTHONHASHSEED=0`. Bytecode writing is off, so the checkout stays clean.

The environments live in `.tools/oracle-060` and `.tools/oracle-056`. Versions are the reference's own `poetry.lock` pins, locked in `uv.lock`. The two differ only in python-hcl2 (8.2.0 and 4.3.0); a mismatch is refused.

## Limits

- Python's hash seed changes the *order* inside intermediate graphs in 14 of 41 cases, never the content and never the final graph. Compare step graphs by content.
- The reference's replay loader copies only the outer dict, so in a replay `original_graphdict` shares its lists with the graph being edited. A live run does not. `--unalias` shows no difference in any final graph.
- A Terraform directory is not accepted as input yet. Run `terravision graphdata --debug` on it and replay the `tfdata.json` it writes.
