#!/usr/bin/env bash
# Tests the pre-commit hooks in a new repository: the script by itself and, if
# pre-commit is installed, all hooks of .pre-commit-hooks.yaml. The Go build and
# Docker are replaced by stand-ins that run the given gocasso.
#
# usage: integrations/pre-commit/test.sh PATH_OF_GOCASSO
set -euo pipefail

gocasso=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
root=$(cd "$(dirname "$0")/../.." && pwd)
data=$root/integrations/github-action/testdata
tmp=$(mktemp -d)
trap 'chmod -R u+w "$tmp"; rm -rf "$tmp"' EXIT
unset SOURCE_DATE_EPOCH
mkdir "$tmp/bin"
ln -s "$gocasso" "$tmp/bin/gocasso"
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid
export GIT_CONFIG_GLOBAL=/dev/null

ok() { echo "ok: $*"; }
fail() {
  echo "FAIL: $*" >&2
  cat "$tmp/log" >&2
  exit 1
}
new_repository() {
  rm -rf "$tmp/work"
  git init -q "$tmp/work"
  cd "$tmp/work"
  mkdir infra
  cp "$data"/base/* infra/
  git add .
  git commit -qm base
}
args=(--source infra --planfile infra/plan.json --graphfile infra/graph.dot --outfile architecture.svg --format 'svg,drawio')
hook() { PATH="$tmp/bin:$PATH" "$root/integrations/pre-commit/gocasso-diagram.sh" "$@" >"$tmp/log" 2>&1; }
says() { grep -qF -- "$1" "$tmp/log" || fail "the message lacks: $1"; }

new_repository
if hook "${args[@]}"; then fail "a missing diagram passes"; fi
says "architecture.svg was out of date"
says "architecture.drawio was out of date"
if hook "${args[@]}"; then fail "a diagram that is not in the repository passes"; fi
says "architecture.svg is not in the repository"
git add . && git commit -qm diagram
hook "${args[@]}" || fail "a current diagram fails"
sleep 1 # a time in the file would show
hook "${args[@]}" || fail "the diagram depends on the time"
[ -z "$(git status --porcelain)" ] || fail "the hook changed something"
cp "$data"/head/* infra/
git add .
if hook "${args[@]}"; then fail "an old diagram passes"; fi
git add .
hook "${args[@]}" || fail "the new diagram fails"
if hook "${args[@]/architecture.svg/architecture}"; then fail "a name without extension passes"; fi
says "with the extension"
if hook --source nowhere --outfile a.svg --format svg; then fail "an error of gocasso passes"; fi
says "Error:"
if PATH=/usr/bin:/bin "$root/integrations/pre-commit/gocasso-diagram.sh" "${args[@]}" >"$tmp/log" 2>&1; then fail "without gocasso it passes"; fi
says "not on PATH"
ok "the script"

# What was edited in draw.io stays, unless the arguments say otherwise.
new_repository
hook "${args[@]}" || true
sed -i.bak 's/id="title" value="[^"]*"/id="title" value="By hand"/' architecture.drawio && rm architecture.drawio.bak
git add . && git commit -qm "edited"
hook "${args[@]}" || true # records the edit
git add . && git commit -q --allow-empty -m "recorded"
sleep 1
SOURCE_DATE_EPOCH=9 hook "${args[@]}" --format drawio --outfile architecture.drawio || fail "an edited diagram that is current fails"
cp "$data"/head/* infra/
if hook "${args[@]}"; then fail "an old edited diagram passes"; fi
grep -q 'value="By hand"' architecture.drawio || fail "the edit is lost"
hook "${args[@]}" --update-existing=false || true
if grep -q 'value="By hand"' architecture.drawio; then fail "--update-existing=false keeps the edit"; fi
ok "edits in draw.io"

check() { PATH="$tmp/bin:$PATH" "$root/integrations/pre-commit/gocasso-validate.sh" "$@" >"$tmp/log" 2>&1; }
cat >good.tvg.json <<'JSON'
{"aws_lambda_function.api": ["aws_dynamodb_table.orders"]}
JSON
printf 'title: Orders\n' >gocasso.yml
printf 'title: Orders\n' >good.annotations.yml
printf 'title: Orders\nadd:\n  aws_sqs_queue.x: {}\n' >other.yml
echo '{"aws_lambda_function.api": "no list"}' >bad.tvg.json
printf 'nonsense: 1\n' >bad.yml
check good.tvg.json gocasso.yml good.annotations.yml other.yml || fail "good files do not pass"
if check good.tvg.json bad.tvg.json gocasso.yml; then fail "a bad graph passes"; fi
says "bad.tvg.json is not a valid graph"
if check bad.yml good.tvg.json; then fail "a bad annotation file passes"; fi
if check --graph=good.tvg.json other.yml; then fail "the graph is not used"; fi
cp other.yml good.annotations.yml
if check good.annotations.yml; then fail "the graph beside the file is not used"; fi
if PATH=/usr/bin:/bin "$root/integrations/pre-commit/gocasso-validate.sh" good.tvg.json >"$tmp/log" 2>&1; then fail "validate: without gocasso it passes"; fi
says "not on PATH"
ok "gocasso-validate.sh"

# What the hooks look at.
python3 - "$root/.pre-commit-hooks.yaml" <<'PY' >"$tmp/log" 2>&1 || fail "the patterns"
import re, sys
draw, check = re.findall(r"^  files: (?:&files )?'(.*)'$", open(sys.argv[1]).read(), re.M)
def test(pattern, yes, no):
    for name in yes + no:
        assert bool(re.search(pattern, name)) == (name in yes), name
code = ["main.tf", "infra/main.tofu", "a/b.tf.json", "b.tofu.json", "prod.tfvars", "x.auto.tfvars.json", "live/terragrunt.hcl",
        "terragrunt.hcl.json", "plan.json", "infra/graph.dot", "tfdata.json", "stack.yml"]
graphs = ["shop.tvg.json", "docs/shop.annotations.yml", "shop.annotations.yaml"]
own = ["gocasso.yml", "infra/gocasso.yaml", "terravision.yml", "a/terravision.yaml"]
other = ["README.md", "notes.yml", "package.json", "mygocasso.yml", "a.tf.bak", "docs/a.drawio", "a.svg", "my-plan.json"]
test(draw, code + graphs + own, other)
test(check, graphs + own, code + other)
PY
ok "the patterns of the hooks"

if ! command -v pre-commit >/dev/null; then
  echo "pre-commit is not installed: the definitions of the hooks were not tested"
  exit 0
fi

# The repository of the hooks, with little in it.
hooks=$tmp/hooks
mkdir -p "$hooks/integrations/pre-commit" "$hooks/cmd/gocasso"
cp "$root/.pre-commit-hooks.yaml" "$hooks/"
pre-commit validate-manifest "$root/.pre-commit-hooks.yaml" >"$tmp/log" 2>&1 || fail "the manifest"
cp "$root"/integrations/pre-commit/gocasso-{diagram,validate}.sh "$hooks/integrations/pre-commit/"
printf 'module example.invalid/hooks\n\ngo 1.21\n' >"$hooks/go.mod"
cat >"$hooks/cmd/gocasso/main.go" <<GO
package main

import (
	"os"
	"os/exec"
)

func main() {
	c := exec.Command("$gocasso", os.Args[1:]...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if c.Run() != nil {
		os.Exit(1)
	}
}
GO
git init -q "$hooks"
git -C "$hooks" add . && git -C "$hooks" commit -qm hooks
# docker run ... IMAGE COMMAND, in the folder that --volume mounts.
cat >"$tmp/bin/docker" <<'SH'
#!/usr/bin/env bash
# pre-commit asks this if it runs in a container itself: what is mounted there.
[ "$1" != inspect ] || { echo '[{"Mounts": []}]'; exit 0; }
[ "$1" = run ] || { echo '{"SecurityOptions": []}'; exit 0; } # docker system info
echo "$*" >>"$DOCKER_LOG"
shift
while [ $# -gt 0 ]; do
  case "$1" in
    -e) export "${2?}"; shift 2 ;;
    ghcr.io/0xnyn/gocasso:*) shift; exec gocasso "$@" ;;
    *) shift ;;
  esac
done
exit 1
SH
chmod +x "$tmp/bin/docker"
export PRE_COMMIT_HOME="$tmp/cache" DOCKER_LOG="$tmp/docker.log"
hash=$(git -C "$hooks" rev-parse HEAD)
run() { PATH="$tmp/bin:$PATH" pre-commit run --color never >"$tmp/log" 2>&1; }

for id in gocasso gocasso-golang gocasso-docker; do
  if [ "$id" = gocasso-golang ] && ! command -v go >/dev/null; then
    echo "Go is not installed: $id was not tested"
    continue
  fi
  new_repository
  list=$(printf '", "%s' "${args[@]}")
  printf 'repos:\n  - repo: %s\n    rev: %s\n    hooks:\n      - id: %s\n        args: [%s"]\n' \
    "$hooks" "$hash" "$id" "${list#'", '}" >.pre-commit-config.yaml
  hook "${args[@]}" || true
  git add . && git commit -qm "with hook"
  echo note >notes.txt && git add notes.txt
  run || fail "$id: a change to other files fails"
  says "(no files to check)Skipped"
  echo "# comment" >>infra/main.tf && git add .
  run || fail "$id: a current diagram fails"
  says Passed
  cp "$data"/head/* infra/ && git add .
  if run; then fail "$id: an old diagram passes"; fi
  says "files were modified by this hook"
  git add .
  run || fail "$id: the new diagram fails"
  ok "$id with $(pre-commit --version)"
done

new_repository
printf 'repos:\n  - repo: %s\n    rev: %s\n    hooks:\n      - id: gocasso-validate\n' "$hooks" "$hash" >.pre-commit-config.yaml
echo '{"aws_lambda_function.api": ["aws_dynamodb_table.orders"]}' >"with space.tvg.json"
printf 'title: Orders\n' >gocasso.yml
git add .
run || fail "gocasso-validate: good files fail"
says Passed
echo '{"aws_lambda_function.api": "no list"}' >shop.tvg.json
git add .
if run; then fail "gocasso-validate: a bad graph passes"; fi
says "shop.tvg.json is not a valid graph"
ok "gocasso-validate with $(pre-commit --version)"
grep -q -- '--rm' "$DOCKER_LOG" || fail "docker was not called"
