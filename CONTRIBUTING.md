# Contributing

Pull requests are open to everyone. For anything larger than a fix, open an issue first.

## Set up

Install [mise](https://mise.jdx.dev), then:

```sh
mise install     # every tool, at the version CI uses
mise run hooks   # Git hooks: formatting on commit, lint and quick tests on push
go build ./...
```

The everyday commands are in the [Justfile](Justfile): `just` lists them, `just check` is what to run before a pull request, and `just test-pkg internal/graph` tests one package. It builds and tests one package at a time, so it is safe on a small machine; `just jobs=4 test` uses more. `mise tasks` lists the same tasks for CI. Without mise, Go alone is enough to build and test. Linting needs the golangci-lint version pinned in `mise.toml`: a build made with an older Go refuses this module.

## Test

All tests together replay and draw every golden case, which takes a lot of time and memory. Test the package you change:

```sh
go test -short ./internal/graph                       # one package, without its longest tests
go test -p 2 $(scripts/packages.sh unit)              # all that are quick
mise run parity                                       # are the graphs still TerraVision's?
mise run check                                        # everything but the race detector
```

CI runs all of it on Linux, a shorter set on macOS and Windows, and the race detector. The label `e2e` on a pull request adds tests with real Terraform, OpenTofu and Terragrunt; they use no cloud account. Tests get engines only from `internal/ingest/tfexec/tfexectest`, which hides your credentials from them.

## Rules

- **Package boundaries are enforced.** Each package's `doc.go` states what it does and what it may import; `depguard` in `.golangci.yaml` holds the same list. A new package needs both.
- **Only `internal/cli` prints.** Data goes to stdout, everything else to stderr. Libraries return errors.
- **No mutable package-level variables.** Read-only rule tables live in `internal/rules/<provider>/tables*.go`.
- **Wrap errors with context**, and let the message say what to do next.
- **Exported identifiers have doc comments**, even under `internal/`.
- **Generated files are committed**, and CI fails if they are stale. `mise run gen` makes most of them; [AGENTS.md](AGENTS.md#generated-files) lists all, with their sources.
- **A new dependency** needs `go generate ./tools/licences`. It stops if the licence is not a plain permissive one: read it, and describe what you found in `tools/licences/reviews.go`.

## Documentation

`docs/` is a [Mintlify](https://mintlify.com) project; `docs/docs.json` holds the navigation, and a new page has to be listed there. `just docs-serve` previews it and `just docs` checks it as CI does; both need Node, at the version in `mise.toml`, and Python 3.12 or later for the check.

Pages are parsed as MDX. Write `title` in the frontmatter instead of a first heading, start relative links with `./` or `../`, put braces, `<` and long options such as `--source` into code spans, and write comments as `[//]: # (text)` after a blank line, not as HTML comments. `python3 tools/mintlify/convert.py --lint` says what is wrong, and `--in-place` corrects most of it.

## Golden files

Golden files record what gocasso is expected to produce. Do not regenerate one to make a test pass. A change to a golden file is a behaviour change: explain it in the pull request, and if the fixture came from TerraVision, add or update an entry in [DEVIATIONS.md](DEVIATIONS.md). Files in `testdata/golden` are recordings of TerraVision and are never edited.

## Correcting TerraVision's mistakes

gocasso can still draw exactly TerraVision's graph (`--compat terravision`), so a mistake of TerraVision is not corrected in the port, but by a switch with a number, its own example and a list of the diagrams it changes. [project/internals/corrections.md](project/internals/corrections.md) says how. A mistake that only gocasso makes is an ordinary bug.

## Pull requests

Titles follow [Conventional Commits](https://www.conventionalcommits.org), for example `feat: read plan files` or `fix(cli): keep usage off stdout`. Pull requests are squash-merged, the title becomes the commit, and the changelog and next version number are derived from it. Besides the usual types there is `diagram:`, for changes to the graph drawn for a given plan; they get their own changelog heading. A change to flags, exit codes, file formats or MCP tools is breaking: mark it with `!`.

## Licence of contributions

gocasso is licensed under AGPL-3.0-only. By submitting a contribution you confirm that you have the right to submit it and that you license it under the same terms. There is no separate agreement to sign. You keep your copyright.

Say where copied or adapted material comes from. Anything that is not from TerraVision or yours needs an entry in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and a line in [CREDITS.md](CREDITS.md). Do not copy from Terraform 1.6 or later, or from projects that did: that code is under the Business Source License.
