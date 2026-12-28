#!/usr/bin/env bash
# Does on this machine what the workflows do on GitHub, with the gocasso on PATH:
# makes a repository with a pull request in it, draws before and after with the
# script of the diagram action, and runs the pre-commit hook. It needs git and
# jq. Nothing is sent anywhere.
#
# usage: examples/12-ci-github-actions/try-locally.sh FOLDER_FOR_PICTURES
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
out=$(cd "$1" && pwd)
before=$root/examples/12-ci-github-actions/base
after=$root/examples/05-plan-file-ci/infra
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=example GIT_AUTHOR_EMAIL=example@example.invalid
export GIT_COMMITTER_NAME=example GIT_COMMITTER_EMAIL=example@example.invalid

git init -q "$work/repository"
cd "$work/repository"
mkdir -p infra docs
cp "$before"/* infra/
git add . && git commit -qm "The main branch"
base=$(git rev-parse HEAD)
cp "$after"/* infra/
git add . && git commit -qm "The pull request"

echo "== The diagram action"
mkdir "$work/runner"
printf '{"pull_request": {"base": {"sha": "%s"}}}' "$base" >"$work/event.json"
GOCASSO=$(command -v gocasso) RUNNER_TEMP="$work/runner" GITHUB_OUTPUT="$work/outputs" \
  GITHUB_EVENT_NAME=pull_request GITHUB_EVENT_PATH="$work/event.json" \
  INPUT_SOURCE=infra INPUT_PLANFILE=infra/plan.json INPUT_GRAPHFILE=infra/graph.dot \
  INPUT_OUTFILE=docs/architecture INPUT_FORMAT=svg INPUT_EXTRA_ARGS=$'--scale\n1' \
  "$root/integrations/github-action/render.sh"
grep '^changed=' "$work/outputs"
cp "$work/runner/gocasso/diagram/upload/"{before,after}.png "$out/"

echo "== The pre-commit hook"
rm docs/architecture.svg
hook() {
  "$root/integrations/pre-commit/gocasso-diagram.sh" --source infra --planfile infra/plan.json \
    --graphfile infra/graph.dot --outfile docs/architecture.svg --format svg 2>&1
}
echo "Without a diagram in the repository:"
if hook; then exit 1; fi
git add docs && git commit -qm "The diagram"
echo "With the current one:"
hook
echo "it passes"
