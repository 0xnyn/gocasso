#!/usr/bin/env bash
# Runs the gocasso commands of all recipes with a local program. Those that draw
# from plan files are run on the test data. Those that plan are run only with
# --with-terraform, which needs Terraform and downloads the AWS provider; without
# it their flags are checked.
#
# It does not test the CI systems, nor the container images.
#
# usage: integrations/ci/test.sh PATH_OF_GOCASSO [--with-terraform]
set -euo pipefail

gocasso=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() {
  echo "FAIL: $*" >&2
  [ ! -f "$tmp/log" ] || cat "$tmp/log" >&2
  exit 1
}

for file in "$here"/*.yml; do
  if command -v ruby >/dev/null; then
    ruby -ryaml -e 'YAML.load_file(ARGV[0]).is_a?(Hash) or abort "not a mapping"' "$file" || fail "$file is not YAML"
  else
    python3 -c 'import sys, yaml; yaml.safe_load(open(sys.argv[1]))' "$file" || fail "$file is not YAML"
  fi
done

# The agents of Azure have Docker, but no Terraform. So the step that plans is run
# without one, and with a docker that has it: it runs the command of the container
# here, with programs that replay a plan.
mkdir -p "$tmp/agent" "$tmp/image" "$tmp/azure"
cp -R "$here/../github-action/testdata/head" "$tmp/azure/infra"
mkdir "$tmp/recorded" && mv "$tmp/azure/infra/plan.json" "$tmp/azure/infra/graph.dot" "$tmp/recorded/"
cat >"$tmp/agent/docker" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
folder='' entry=''
[ "$1" = run ] && shift
while :; do
  case "$1" in
    --rm) shift ;;
    --user | -e) shift 2 ;;
    -v) [ "$2" = "$PWD:/work" ] && shift 2 ;;
    -w) folder=${2#/work/} && shift 2 ;;
    --entrypoint) entry=$2 && shift 2 ;;
    *) break ;;
  esac
done
[[ $1 =~ ^ghcr\.io/.*-terraform$ ]] || exit 1
shift
cd "$folder" && PATH="$IMAGE:$PATH" exec "$entry" "$@"
SH
cat >"$tmp/image/terraform" <<'SH'
#!/bin/sh
case "$1" in
  init) ;;
  plan) : >tfplan ;;
  show) [ -f tfplan ] && cat "$RECORDED/plan.json" ;;
  graph) cat "$RECORDED/graph.dot" ;;
  *) exit 1 ;;
esac
SH
printf '#!/bin/sh\necho "terraform is not on the agent" >&2\nexit 127\n' >"$tmp/agent/terraform"
chmod +x "$tmp/agent/"* "$tmp/image/terraform"
python3 - "$here/azure-pipelines.yml" >"$tmp/plan.sh" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
version = re.search(r"gocassoImage: (\S+)", text)[1]
step = re.search(r"- script: \|\n((?: {10}.*\n)+) {8}displayName: Plan\n(?! {8}workingDirectory)", text)[1]
print(re.sub(r"^ {10}", "", step, flags=re.M).replace("$(gocassoImage)", version))
PY
(cd "$tmp/azure" && PATH="$tmp/agent:$PATH" IMAGE="$tmp/image" RECORDED="$tmp/recorded" bash --noprofile --norc "$tmp/plan.sh") >"$tmp/log" 2>&1 ||
  fail "azure-pipelines.yml: the step that plans"
for f in plan.json graph.dot; do
  cmp -s "$tmp/azure/infra/$f" "$tmp/recorded/$f" || fail "azure-pipelines.yml: the step that plans leaves no $f"
done
echo "ok: azure-pipelines.yml plans in the image"

for file in "$here"/*.yml "$here/Jenkinsfile"; do
  name=$(basename "$file")
  plans=0 sources=0
  while IFS= read -r line; do
    # The arguments after "gocasso draw", or after the image in "docker run".
    read -r -a args <<<"$(sed -E "s/^.*(gocasso|gocassoImage\)(-terraform)?) draw /draw /; s/'\$//" <<<"$line")"
    rm -rf "$tmp/work" && mkdir -p "$tmp/work"
    cp -R "$here/../github-action/testdata/head" "$tmp/work/infra"
    cd "$tmp/work"
    case "$line" in
      *--planfile*) plans=$((plans + 1)) ;;
      *)
        sources=$((sources + 1))
        "$gocasso" "${args[@]}" --help >"$tmp/log" 2>&1 || fail "$name: ${args[*]}"
        [ "${2:-}" = --with-terraform ] || continue
        rm infra/plan.json infra/graph.dot
        ;;
    esac
    "$gocasso" "${args[@]}" >"$tmp/log" 2>&1 || fail "$name: ${args[*]}"
    for output in architecture.svg architecture.png; do
      [ -s "$output" ] || fail "$name: $output was not written, only $(ls)"
      grep -qF "$output" <<<"$(grep -vE 'gocasso|docker run' "$file")" || fail "$name does not keep $output"
    done
  done < <(grep -E "(gocasso|gocassoImage\)(-terraform)?) draw " "$file")
  [ "$plans" -gt 0 ] && [ "$sources" -gt 0 ] || fail "$name: found $plans and $sources commands"
  echo "ok: $name"
done
