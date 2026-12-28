# gocasso: everyday commands.
#
#   just            list the recipes
#   just build      build bin/gocasso
#   just test-pkg internal/graph
#   just check      what to run before a pull request
#
# Tool versions are pinned in mise.toml (`mise install`); CI uses the same pins.
# Recipes are careful with memory by default: Go builds one package at a time
# and tests run one at a time. On a large machine raise it for one call:
#
#   just jobs=4 test
#
# See AGENTS.md for the rules behind these commands.

# List the recipes.
help:
    @just --list --unsorted

set shell := ["bash", "-euo", "pipefail", "-c"]
set positional-arguments

# Packages built or tested at once, and tests run at once inside a package.
jobs := env("GOCASSO_JOBS", "1")
# Threads the Go runtime and compiler may use.
procs := env("GOMAXPROCS", "2")

export GOMAXPROCS := procs
export GOFLAGS := "-p=" + jobs

bin := justfile_directory() / "bin" / "gocasso"
# Prefix for the tools pinned in mise.toml; empty without mise, then PATH decides.
pinned := `command -v mise >/dev/null 2>&1 && echo "mise exec --" || true`
# The Mintlify CLI; keep the version equal to the one in mise.toml.
mint := "DO_NOT_TRACK=1 MINTLIFY_TELEMETRY_DISABLED=1 " + pinned + " npx --yes mint@4.3.205"
e2e_packages := "./cmd/gocasso ./internal/ingest/tfexec ./internal/ingest/terragrunt ./internal/build ./internal/stack ./internal/engine"

# List the recipes.
[private]
default:
    @just --list --unsorted

# ---------------------------------------------------------------- build

# Build the binary into bin/.
[group('build')]
build:
    go build -trimpath -o bin/ ./cmd/gocasso

# Build without the embedded icons (-tags noicons).
[group('build')]
build-noicons:
    go build -trimpath -tags noicons -o bin/gocasso-noicons ./cmd/gocasso

# Compile everything, tests included, without running anything.
[group('build')]
compile:
    go build ./...
    go vet ./...

# Compile and vet for every platform a release ships.
[group('build')]
cross:
    #!/usr/bin/env bash
    set -euo pipefail
    for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
      echo "== $target"
      GOOS=${target%/*} GOARCH=${target#*/} go build ./...
      GOOS=${target%/*} GOARCH=${target#*/} go vet ./...
    done

# Run gocasso from source: just run draw --source examples/01-quickstart-graph-file/shop.tvg.json
[group('build')]
run *args:
    go run ./cmd/gocasso "$@"

# Remove bin/ and dist/.
[group('build')]
clean:
    rm -rf bin dist

# ----------------------------------------------------------------- test

# Test one package: just test-pkg internal/graph [-run TestName]
[group('test')]
test-pkg pkg *args:
    go test -parallel {{ jobs }} -short "./{{ trim_start_match(pkg, './') }}" "${@:2}"

# Test the cheap packages (no replay of the recorded cases, no drawing).
[group('test')]
test-unit:
    scripts/packages.sh unit | xargs go test -parallel {{ jobs }}

# Test one group of packages: unit, parity, render or app. All but unit are expensive.
[group('test')]
test-group group:
    scripts/packages.sh {{ group }} | xargs go test -parallel {{ jobs }}

# Test everything, one group after another.
[group('test')]
test: test-unit (test-group "parity") (test-group "render") (test-group "app")

# Test one package with the race detector. Needs several GB for the large packages.
[group('test')]
race pkg *args:
    go test -race -parallel 1 -timeout 30m "./{{ trim_start_match(pkg, './') }}" "${@:2}"

# End-to-end tests with real Terraform, OpenTofu and Terragrunt; no cloud account is used.
[group('test')]
test-e2e:
    go test -tags e2e -p 1 -parallel 1 -timeout 60m {{ e2e_packages }}

# Test the build variants: without icons, and with the optional layout engines.
[group('test')]
test-tags:
    go test -tags noicons ./internal/icons ./internal/cli
    go test -tags elk,graphvizwasm ./internal/layout/... ./internal/engine

# Compare all eighteen enrichment steps with TerraVision's recorded states (41 cases).
[group('test')]
parity:
    go run ./tools/parity -from 1 -to 18

# The same, and write the result into project/parity.md.
[group('test')]
parity-doc:
    go run ./tools/parity -doc project/parity.md

# Run every command of the examples and tutorials; with --no-engine nothing is planned.
[group('test')]
examples *args: build
    examples/test.sh "$@" {{ bin }}

# Draw the pictures of the examples again: just examples-render [--only 15-]
[group('test')]
examples-render *args: build
    examples/render.sh "$@"

# ---------------------------------------------------------------- check

# Format Go code.
[group('check')]
fmt:
    {{ pinned }} golangci-lint fmt

# Lint one package: just lint-pkg internal/graph
[group('check')]
lint-pkg pkg:
    {{ pinned }} golangci-lint run --concurrency {{ jobs }} "./{{ trim_start_match(pkg, './') }}"

# Lint Go code, workflows and shell scripts.
[group('check')]
lint:
    {{ pinned }} golangci-lint run --concurrency {{ jobs }}
    {{ pinned }} actionlint
    {{ pinned }} shellcheck install.sh docker/*.sh scripts/*.sh

# Check dependencies and the toolchain for known vulnerabilities.
[group('check')]
vuln:
    go tool govulncheck ./...

# go.mod and go.sum are tidy and the modules are unchanged.
[group('check')]
mod:
    go mod tidy -diff
    go mod verify

# What to run before a pull request: compile, lint, cheap tests, parity, modules.
[group('check')]
check: compile lint test-unit parity mod

# Everything CI checks on one platform. Slow: about half an hour.
[group('check')]
ci: check test vuln test-tags docs
    {{ pinned }} goreleaser check

# ------------------------------------------------------------- generate

# Run every generator (CLI reference, rule tables, icon manifest, notices, ...).
[group('generate')]
gen:
    go generate ./...

# Run one generator: just gen-one tools/docgen
[group('generate')]
gen-one dir:
    go generate "./{{ trim_start_match(dir, './') }}"

# Write down again what the corrections change, in project/internals/corrections.md.
[group('generate')]
corrections-doc:
    GOCASSO_WRITE_CORRECTED=1 go test -run TestGoldenChanges ./internal/enrich/steps/pipeline

# List the corrections of TerraVision's mistakes and whether each is on.
[group('generate')]
corrections: build
    {{ bin }} corrections

# ----------------------------------------------------------------- docs

# Check the documentation as CI does: MDX hazards, every flag, variable and key
# documented, the build, links and anchors.
[group('docs')]
docs:
    {{ pinned }} python3 tools/mintlify/convert.py --lint
    {{ pinned }} python3 tools/mintlify/controls.py
    {{ pinned }} python3 tools/mintlify/movecheck.py
    cd docs && {{ mint }} validate
    cd docs && {{ mint }} broken-links --check-anchors --check-redirects --check-snippets

# Preview the documentation at http://localhost:3000, rebuilding on change.
[group('docs')]
docs-serve:
    cd docs && {{ mint }} dev

# -------------------------------------------------------------- release

# Check the release configuration.
[group('release')]
release-check:
    {{ pinned }} goreleaser check

# Build every release artifact into dist/; publishes and signs nothing.
[group('release')]
snapshot:
    {{ pinned }} goreleaser release --snapshot --clean --skip=sign
    scripts/test-release.sh dist

# ---------------------------------------------------------------- setup

# Install the pinned tools and the Git hooks.
[group('setup')]
setup:
    mise install
    mise exec -- lefthook install

# Say what gocasso finds on this machine: engines, Graphviz, formats.
[group('setup')]
doctor: build
    {{ bin }} doctor

# Stop provider processes that a killed Terraform or OpenTofu run left behind.
[group('setup')]
kill-providers:
    -pkill -f 'registry\.[a-z.]*/[^ ]*/terraform-provider-'
