# Notes for coding assistants

gocasso is a Go port of TerraVision; see [CREDITS.md](CREDITS.md). The specification is `project/planning/`, with later decisions in part 13; status is `PROGRESS.md`; what differs from TerraVision is `DEVIATIONS.md`. Read the part that covers your task before writing code. The planning, decisions, spikes and QA folders of `project/`, `project/releasing.md` and `PROGRESS.md` are internal: Git ignores them, so a fresh clone lacks them, and committed pages must not link to them.

## Commands

| Task | Command |
|---|---|
| Build | `go build ./...` |
| Test one package | `go test -p 1 -parallel 1 -short ./internal/graph` |
| Packages by cost | `scripts/packages.sh unit`, `parity`, `render` or `app`; all but `unit` are expensive |
| Lint | `golangci-lint run --concurrency 1 ./internal/graph`, with the version in `mise.toml`; everything: `mise run lint` |
| Format | `mise run fmt` |
| Compare with TerraVision's recorded graphs | `mise run parity` |
| Regenerate | `mise run gen`, and the table below |
| Release dry run | `mise run snapshot`; see `project/releasing.md` |
| Check the docs, preview them | `just docs`, `just docs-serve` |
| All of these, with the limits below already set | `just` lists the recipes of the `Justfile`: `just test-pkg internal/graph`, `just lint-pkg internal/graph`, `just parity`, `just check` |

## Resource limits

The development machine is small and shared, and heavy test runs have exhausted its memory twice. The full rules are in `.tools/RESOURCE_LIMITS.md` when it exists; in short:

- `GOMAXPROCS=2 GOFLAGS=-p=1` for every Go command. One package per test command, selected with `-run`.
- No `-race` and no `go test ./...` locally: CI does both. Tests that render or replay every input run in full at most once, at the end.
- One heavy command at a time, nothing in the background.
- One Terraform or OpenTofu process at a time; kill leftover provider processes afterwards.

## Packages

Imports point one way: `cmd/gocasso -> cli -> engine -> stages -> graph`. `graph` imports nothing of ours.

| Package, under `internal/` | Does |
|---|---|
| `cli`, `mcpserver` | The two front ends. Only `cli` prints and decides exit codes |
| `engine` | Runs the stages in order: compile a source to a graph, render a graph |
| `ingest/*` | Run Terraform, OpenTofu, Terragrunt (`tfexec`, `terragrunt`); read plans, DOT and HCL (`plan`, `dot`, `source`) |
| `build` | Plan and source to the base graph |
| `enrich`, `enrich/steps/*` | The eighteen steps ported from TerraVision, and the corrections; `paritytest` compares them with recordings |
| `rules/*`, `icons`, `style` | Tables for each cloud, icons, looks |
| `graph` | The graph, its file format, Python-compatible values |
| `annotate`, `ai`, `overlay`, `validate`, `explain` | Annotations; suggestions of a model; state, plan changes, findings and cost; checks; reasons |
| `scene/*`, `layout/*`, `render/*` | Boxes and text; positions; files |

Each package's `doc.go` lists its allowed imports, and `depguard` in `.golangci.yaml` enforces the same list. If lint rejects an import, do not widen the list to get past it. A new package needs a `doc.go` and a `depguard` rule. No mutable package-level state, no `os.Chdir`.

`tools/` has the generators and development programs, `integrations/` the plugins, actions and CI recipes.

## Generated files

Change the source, then run the command. CI fails if a file is stale.

| File | From | Command |
|---|---|---|
| `docs/reference/cli/`, `internal/cli/notices_gen.md` | Commands; section 1 of `THIRD_PARTY_NOTICES.md` | `go generate ./tools/docgen` |
| `internal/rules/**/tables*_gen.go`, `internal/icons/tables_*_gen.go`, `docs/reference/rules.md` | `testdata/rules/reference` | `go generate ./internal/rules` |
| `assets/icons/manifest.json`, `docs/reference/icons.md` | The tables, `tools/icongen/sources.json` | `go generate ./internal/icons` |
| The skill's `node-types.md` | The tables | `go generate ./tools/skillgen` |
| `integrations/mcpb/`, JSON in `integrations/plugins/` | `integrations/template.json` | `go generate ./tools/manifestgen` |
| `project/type-coverage.md` | The tables | `go generate ./tools/coverage` |
| Versions of gocasso in `integrations/`, `.pre-commit-hooks.yaml`, `examples/12-ci-github-actions/` | `.release-please-manifest.json`, or `initial-version` in `release-please-config.json` | `go generate ./tools/manifestgen` |
| `THIRD_PARTY_NOTICES.md`, section 4 | `go.mod`, `tools/licences/reviews.go` | `go generate ./tools/licences` |
| `docs/examples.md`, `docs/examples/`, their pictures in `docs/img/examples/` | `examples/*/README.md`, `examples/gallery.json` | `go generate ./tools/examplesgen` |
| Tables in `project/parity.md` | A full parity run | `mise run parity` |
| `docs/reference/corrections.md` | `internal/enrich/corrections.go` | `go generate ./tools/docgen` |
| Tables in `project/internals/corrections.md` | The corrections and the golden cases | `mise run corrections` (the table of typed references: `TestTypedReferences` with `GOCASSO_WRITE_CORRECTED=1`) |
| `testdata/golden`, fixtures of the steps | TerraVision itself | `tools/oracle/oracle golden import`, `tools/fixtures/regenerate.sh write` |

`mise run gen` runs all that are `go generate`.

## Documentation

`project/` holds what is about how gocasso is built and checked (specification, internals, reports), in GitHub Markdown; what a user can control belongs in `docs/`. `docs/` is a Mintlify project (`docs/docs.json`); its pages are MDX in `.md` files. A comment is `[//]: # (text)` after a blank line, never `<!-- -->`. Write long options such as `--flag` as code, and relative links with `./` or `../`. Generators write pages with `tools/mdx`. `just docs` checks all of it.

## Golden files

Never regenerate a golden file to make a test pass. If the new output is right, look at it, and say why in the pull request. Files in `testdata/golden` are recordings of TerraVision and are never edited.

## Corrections

Known mistakes of TerraVision (`project/planning/09-known-wrong-behaviour.md`, numbers `KW-..`) are reproduced first and corrected by a switch, never by changing the port. `--compat terravision` has all of them off and must stay byte for byte equal to the 41 golden cases. A new one needs an entry in `internal/enrich/corrections.go`, a case in `testdata/corrections/<ID>`, `mise run corrections`, and an entry in `DEVIATIONS.md`. How each is proven is in `project/internals/corrections.md`.

## Do not

- Write code that pretends to work. Return an error, or leave it out.
- Edit version numbers or `CHANGELOG.md`; release-please does.
- Import from or modify `reference/`: it is the TerraVision checkout, for reading only.
- Put local paths, names, account IDs or tokens into files. Scratch output goes to `.tools/scratch/`.
