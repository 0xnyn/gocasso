#!/usr/bin/env bash
# Tests the scripts of both actions without GitHub: releases come from a folder,
# and test/bin/gh stands in for the API. Needs git, jq, python3, tar and zip.
#
# usage: integrations/github-action/test/run.sh PATH_OF_GOCASSO
set -euo pipefail

gocasso=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
here=$(cd "$(dirname "$0")" && pwd)
action=$(dirname "$here")
setup=$(dirname "$action")/setup-action
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/home" GIT_CONFIG_NOSYSTEM=1
mkdir -p "$HOME"
git config --global user.name test
git config --global user.email test@example.invalid
git config --global init.defaultBranch main
git config --global protocol.file.allow always
# None of the runner's own settings may leak in.
unset SOURCE_DATE_EPOCH GH_TOKEN GITHUB_TOKEN GITHUB_SHA GITHUB_REF_NAME GITHUB_REF_TYPE GITHUB_EVENT_NAME

checks=0
ok() {
  checks=$((checks + 1))
  echo "ok: $*"
}
fail() {
  echo "FAIL: $*" >&2
  [ ! -f "$tmp/log" ] || cat "$tmp/log" >&2
  exit 1
}
has() { grep -qF -- "$2" "$1" || fail "$1 lacks: $2"; }
lacks() { ! grep -qF -- "$2" "$1" || fail "$1 has: $2"; }

# --- setup-action ------------------------------------------------------------

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1; }

release="$tmp/release/v1.2.3"
mkdir -p "$release" "$tmp/pack"
cp "$gocasso" "$tmp/pack/gocasso"
cp "$gocasso" "$tmp/pack/gocasso.exe"
for os in linux darwin; do
  tar -czf "$release/gocasso_1.2.3_${os}_amd64.tar.gz" -C "$tmp/pack" gocasso
done
(cd "$tmp/pack" && zip -q "$release/gocasso_1.2.3_windows_amd64.zip" gocasso.exe)
for f in "$release"/gocasso_*; do echo "$(sha256 "$f")  $(basename "$f")"; done >"$release/checksums.txt"

run_setup() { # os version command
  : >"$tmp/output"
  : >"$tmp/path"
  RUNNER_OS=$1 RUNNER_ARCH=X64 RUNNER_TEMP="$tmp/runner" INPUT_VERSION=$2 INPUT_VERIFY=${verify:-checksum} \
    INPUT_DOWNLOAD_BASE="file://$tmp/release" GITHUB_OUTPUT="$tmp/output" GITHUB_PATH="$tmp/path" \
    "$setup/install.sh" "$3" >"$tmp/log" 2>&1
}
refuses() { # name message
  if run_setup Linux "${3:-1.2.3}" install; then fail "$1 was accepted"; fi
  has "$tmp/log" "$2"
  [ ! -s "$tmp/path" ] || fail "$1: something was added to PATH"
  ok "setup refuses $1"
}
archive="$tmp/runner/gocasso/archive/1.2.3/gocasso_1.2.3_linux_amd64.tar.gz"

for os in Linux macOS Windows; do
  run_setup $os v1.2.3 names || fail "names for $os"
  has "$tmp/output" "archive=gocasso_1.2.3_"
  run_setup $os v1.2.3 install || fail "install for $os"
  "$(sed -n 's/^path=//p' "$tmp/output")" version >/dev/null || fail "the program for $os does not run"
  has "$tmp/path" "$tmp/runner/gocasso/bin/1.2.3"
  ok "setup installs for $os"
done
mv "$release/gocasso_1.2.3_linux_amd64.tar.gz" "$tmp/kept"
run_setup Linux 1.2.3 install || fail "the archive in the cache is not used"
ok "setup uses the cache"
mv "$tmp/kept" "$release/gocasso_1.2.3_linux_amd64.tar.gz"
echo changed >>"$archive"
run_setup Linux 1.2.3 install || fail "a changed cache"
has "$tmp/log" "not the released one"
[ "$(sha256 "$archive")" = "$(sha256 "$release/gocasso_1.2.3_linux_amd64.tar.gz")" ] || fail "the cache was not repaired"
ok "setup replaces a changed cache"

refuses "a version that is none" "must be a full version" "latest"
refuses "a version that does not exist" "was not found" "9.9.9"
verify=signature refuses "a missing cosign" "cosign is not installed"
mkdir "$tmp/cosign"
# shellcheck disable=SC2016 # for the script that this writes
printf '#!/bin/sh\necho "$@" >"%s"\nexit "${COSIGN_STATUS:-0}"\n' "$tmp/cosign.args" >"$tmp/cosign/cosign"
chmod +x "$tmp/cosign/cosign"
verify=auto PATH="$tmp/cosign:$PATH" refuses "a release without a signature" "has no signature"
echo '{}' >"$release/checksums.txt.sigstore.json"
COSIGN_STATUS=1 verify=auto PATH="$tmp/cosign:$PATH" refuses "a wrong signature" "is not valid"
verify=auto PATH="$tmp/cosign:$PATH" run_setup Linux 1.2.3 install || fail "a signed release"
has "$tmp/cosign.args" "--certificate-identity https://github.com/0xnyn/gocasso/.github/workflows/release.yml@refs/tags/v1.2.3"
ok "setup checks the signature with cosign"
rm -rf "$tmp/runner"
echo changed >>"$release/gocasso_1.2.3_linux_amd64.tar.gz"
refuses "a changed archive" "checksum mismatch"
: >"$release/checksums.txt"
refuses "an archive that is not listed" "not listed"

# Stands in for a person in the draw.io editor.
cat >"$tmp/edit.py" <<'PY'
import re, sys
name = sys.argv[1]
text = open(name, encoding="utf-8").read()
new, n = re.subn(r'(<mxCell id="resource:aws_[^"/]*" value=")[^"]*', r"\1Edited by hand", text, count=1)
assert n == 1
open(name, "w", encoding="utf-8").write(new)
PY

# --- diagram action ----------------------------------------------------------

# A repository with a pull request, cloned as actions/checkout does it.
git init -q "$tmp/origin"
(
  cd "$tmp/origin"
  mkdir -p infra
  cp "$action"/testdata/base/* infra/
  git add . && git commit -qm base
  git checkout -qb feature/x
  cp "$action"/testdata/head/* infra/
  git add . && git commit -qm change
  git checkout -q main
  echo unrelated >README.md && git add . && git commit -qm "merged in the meantime"
  git checkout -q --detach
  git merge -q --no-ff -m merge feature/x
  git update-ref refs/pull/7/merge HEAD
  git checkout -q --detach main
  echo more >NOTES.md && git add . && git commit -qm "nothing about infrastructure"
  notes=$(git rev-parse HEAD)
  git checkout -q --detach main
  git merge -q --no-ff -m merge "$notes"
  git update-ref refs/pull/8/merge HEAD
  git checkout -q main
  git config uploadpack.allowAnySHA1InWant true
)
base=$(git -C "$tmp/origin" rev-parse 'main~1')
merged=$(git -C "$tmp/origin" rev-parse refs/pull/7/merge)
head=$(git -C "$tmp/origin" rev-parse feature/x)
event() { # repository of the head
  jq -n --arg b "$base" --arg h "$head" --arg r "$1" \
    '{pull_request: {number: 7, base: {sha: $b}, head: {sha: $h, ref: "feature/x", repo: {full_name: $r}}}}'
}
event octo/infra >"$tmp/event.json"
event stranger/infra >"$tmp/fork.json"

checkout() {
  rm -rf "$tmp/checkout" && mkdir "$tmp/checkout"
  git -C "$tmp/checkout" init -q
  git -C "$tmp/checkout" remote add origin "file://$tmp/origin"
  git -C "$tmp/checkout" fetch -q --depth=1 origin "refs/pull/${1:-7}/merge"
  git -C "$tmp/checkout" checkout -q --detach FETCH_HEAD
}
render() {
  : >"$tmp/output"
  (cd "$tmp/checkout" && env RUNNER_TEMP="$tmp/runner" GITHUB_OUTPUT="$tmp/output" GITHUB_EVENT_PATH="$tmp/event.json" \
    GITHUB_EVENT_NAME=pull_request GITHUB_SHA="$merged" GOCASSO="$gocasso" FETCH_TOKEN=secret-token \
    INPUT_SOURCE=infra INPUT_PLANFILE=infra/plan.json INPUT_GRAPHFILE=infra/graph.dot "$@" "$action/render.sh") >"$tmp/log" 2>&1
}
out() { sed -n "s/^$1=//p" "$tmp/output"; }
export FAKE_GH="$tmp/gh.json"
publish() {
  DIR=$dir FILES=$files CHANGED=${changed-true}
  export DIR FILES CHANGED
  : >"$tmp/output"
  : >"$tmp/summary"
  (cd "$tmp/checkout" && env PATH="$here/bin:$PATH" GOCASSO_RETRY_SECONDS=0 GH_TOKEN=secret-token GITHUB_REPOSITORY=octo/infra \
    GITHUB_SERVER_URL=https://github.test GITHUB_EVENT_PATH="$tmp/event.json" GITHUB_OUTPUT="$tmp/output" \
    GITHUB_STEP_SUMMARY="$tmp/summary" GITHUB_RUN_ID=99 INPUT_COMMENT=true INPUT_COMMIT=false INPUT_COMMIT_MESSAGE="new diagram" \
    INPUT_IMAGES=branch INPUT_IMAGES_BRANCH=gocasso-diagrams INPUT_ID=architecture-diagram ARTIFACT_URL=https://github.test/artifact/1 \
    "$@" "$action/publish.sh") >"$tmp/log" 2>&1
}
db() { jq -r "$1" "$FAKE_GH"; }

checkout
render INPUT_FORMAT=both INPUT_OUTFILE=docs/arch || fail "render"
[ -f "$tmp/checkout/docs/arch.png" ] && [ -f "$tmp/checkout/docs/arch.svg" ] || fail "the diagrams are not where outfile says"
dir=$(out dir)
files=$(printf 'docs/arch.png\ndocs/arch.svg')
[ "$(sed -n '/^files<</,$p' "$tmp/output" | sed '1d;$d')" = "$files" ] || fail "output files"
[ "$(out changed)" = true ] || fail "changed is '$(out changed)'"
[ "$(cd "$dir" && echo *)" = "after.png arch.png arch.svg before.png" ] || fail "the artifact has $(ls "$dir")"
lacks "$tmp/log" secret-token
[ "$(git -C "$tmp/checkout" worktree list | wc -l)" -eq 1 ] || fail "a worktree is left"
[ "$(git -C "$tmp/checkout" status --porcelain)" = "?? docs/" ] || fail "the checkout has other changes"
ok "render draws head and base"

cp "$dir/before.png" "$tmp/before.png"
(cd "$tmp/origin/infra" && git show "$base:infra/plan.json" >"$tmp/plan.json" && git show "$base:infra/graph.dot" >"$tmp/graph.dot")
render INPUT_BASE_PLANFILE="$tmp/plan.json" INPUT_BASE_GRAPHFILE="$tmp/graph.dot" || fail "render with base plan"
cmp -s "$dir/before.png" "$tmp/before.png" || fail "the base plan gives another picture"
ok "render takes the plan of the base"

checkout 8
render GITHUB_SHA="$(git -C "$tmp/origin" rev-parse refs/pull/8/merge)" || fail "render without a change"
[ "$(out changed)" = false ] || fail "changed is '$(out changed)' for the same diagram"
ok "render sees that nothing changed"
checkout
render INPUT_SOURCE_DATE_EPOCH=0 INPUT_COMPARE=false || fail "render without compare"
[ -z "$(out changed)" ] && [ ! -f "$dir/before.png" ] || fail "the base was drawn although compare is false"
ok "render without the base"

# A pull request that only edits the draw.io file, which has a title of its own.
(
  cd "$tmp/origin"
  git checkout -q --detach main
  mkdir docs
  SOURCE_DATE_EPOCH=5 "$gocasso" draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot \
    --title "From the file" --outfile docs/arch.drawio 2>/dev/null
  git add . && git commit -qm "a draw.io file"
  drawing=$(git rev-parse HEAD)
  python3 "$tmp/edit.py" docs/arch.drawio
  git add . && git commit -qm "arranged by hand"
  edited=$(git rev-parse HEAD)
  git checkout -q --detach "$drawing"
  git merge -q --no-ff -m merge "$edited"
  git update-ref refs/pull/9/merge HEAD
  git checkout -q main
)
drawio() {
  render GITHUB_SHA="$(git -C "$tmp/origin" rev-parse refs/pull/9/merge)" INPUT_FORMAT=svg,drawio INPUT_OUTFILE=docs/arch "$@"
}
arch=$tmp/checkout/docs/arch
checkout 9
drawio || fail "render an edited draw.io file"
has "$arch.drawio" 'value="Edited by hand"'
has "$arch.svg" "From the file"
[ "$(out changed)" = false ] || fail "changed is '$(out changed)', although only the arrangement is another"
cp "$arch.drawio" "$tmp/first.drawio"
drawio INPUT_COMMIT=true || fail "render it again"
cmp -s "$arch.drawio" "$tmp/first.drawio" || fail "the draw.io file is not the same in the second run"
ok "render keeps what was edited in draw.io, and before and after can be compared"
drawio INPUT_EXTRA_ARGS=$'--update\ndocs/arch.drawio\n--restore-deleted' || fail "render with --update in extra-args"
[ "$(out changed)" = false ] || fail "changed is '$(out changed)' with --update in extra-args"
drawio INPUT_EXTRA_ARGS=--update=docs/arch.drawio || fail "render with --update= in extra-args"
[ "$(out changed)" = false ] || fail "changed is '$(out changed)' with --update= in extra-args"
lacks "$tmp/log" "::warning"
ok "render draws the base although extra-args has --update"
cp "$tmp/origin/infra/main.tf" "$tmp/checkout/infra/main.tf"
cp "$action"/testdata/head/* "$tmp/checkout/infra/"
drawio || fail "render another plan"
[ "$(out changed)" = true ] || fail "changed is '$(out changed)' for another plan"
has "$arch.drawio" 'value="Edited by hand"'
ok "render sees a change with a draw.io file"
drawio INPUT_OVERWRITE_DRAWIO=true || fail "render with overwrite-drawio"
lacks "$arch.drawio" "Edited by hand"
if drawio INPUT_OVERWRITE_DRAWIO=true INPUT_EXTRA_ARGS=--update=x.drawio; then fail "two contrary inputs were accepted"; fi
if drawio INPUT_EXTRA_ARGS=--update; then fail "--update without a file was accepted"; fi
ok "render replaces the draw.io file with overwrite-drawio"
echo '<mxfile><diagram id="x"/></mxfile>' >"$arch.drawio"
if drawio; then fail "a draw.io file of somebody else was replaced"; fi
has "$tmp/log" "not made by gocasso"
ok "render does not replace a draw.io file that is not gocasso's"
checkout

if render INPUT_SOURCE=nowhere; then fail "a missing source was accepted"; fi
has "$tmp/log" "::error"
for bad in /etc/x ../x docs/; do
  if render INPUT_OUTFILE=$bad; then fail "outfile $bad was accepted"; fi
done
ok "render refuses bad inputs"

checkout
render INPUT_FORMAT=both INPUT_OUTFILE=docs/arch || fail "render again"
publish || fail "publish"
[ "$(db '.comments | length')" = 1 ] || fail "no comment"
db '.comments[0].body' >"$tmp/body"
pictures=$(db '.refs["heads/gocasso-diagrams"]')
has "$tmp/body" "<!-- gocasso-diagram: architecture-diagram -->"
has "$tmp/body" "https://github.test/octo/infra/raw/$pictures/pr-7/architecture-diagram/before.png"
has "$tmp/body" "https://github.test/octo/infra/raw/$pictures/pr-7/architecture-diagram/after.png"
has "$tmp/body" "(https://github.test/artifact/1)"
has "$tmp/output" "comment-url=https://github.test/pull/7#issuecomment-1"
has "$tmp/summary" "Architecture diagram"
db '.blobs[.trees[.commits[.refs["heads/gocasso-diagrams"]].tree]["pr-7/architecture-diagram/after.png"]]' |
  python3 -c 'import base64,sys; sys.stdout.buffer.write(base64.b64decode(sys.stdin.read()))' | cmp -s - "$dir/after.png" ||
  fail "the picture on the branch is another one"
ok "publish comments with pictures on a new branch"

publish || fail "publish again"
[ "$(db '.comments | length')" = 1 ] && [ "$(db '.refs["heads/gocasso-diagrams"]')" = "$pictures" ] || fail "the second run is not the same"
ok "publish updates one comment, without an empty commit"

changed=false publish || fail "publish without a change"
db '.comments[0].body' >"$tmp/body"
has "$tmp/body" "does not change the diagram"
publish INPUT_ID=other || fail "publish another diagram"
[ "$(db '.comments | length')" = 2 ] || fail "two diagrams share a comment"
ok "publish tells diagrams apart"

cp "$dir/before.png" "$dir/after.png"
publish FAKE_GH_RACE=2 || fail "publish during another run"
[ "$(db '.races["heads/gocasso-diagrams"]')" = 2 ] || fail "there was no race"
has "$FAKE_GH" "other run 2"
ok "publish tries again if another run was faster"

rm "$FAKE_GH"
changed=false publish || fail "publish with nothing to say"
[ "$(db '.comments | length')" = 0 ] || fail "a comment that says nothing"
publish FAKE_GH_DENY=contents || fail "publish without contents"
has "$tmp/log" "::warning"
db '.comments[0].body' >"$tmp/body"
lacks "$tmp/body" "<img"
has "$tmp/body" "Download the diagrams"
publish INPUT_IMAGES=link || fail "publish links"
[ "$(db '.refs | length')" = 0 ] || fail "images=link made a branch"
ok "publish links to the artifact"

if publish FAKE_GH_DENY=pull-requests; then fail "a missing permission is not reported"; fi
rm "$FAKE_GH"
publish GITHUB_EVENT_PATH="$tmp/fork.json" INPUT_COMMIT=true || fail "publish for a fork"
[ ! -f "$FAKE_GH" ] || fail "something was written for a fork"
has "$tmp/log" "comes from another repository"
ok "publish writes nothing for forks"

# The branch of the pull request, as the stand-in knows it.
python3 - "$FAKE_GH" <<'PY'
import json, sys
json.dump({"trees": {"t": {"README.md": "r"}}, "commits": {"c": {"tree": "t", "parents": []}}, "refs": {"heads/feature/x": "c"}}, open(sys.argv[1], "w"))
PY
publish INPUT_COMMIT=true INPUT_COMMENT=false || fail "publish a commit"
commit=$(db '.refs["heads/feature/x"]')
has "$tmp/output" "commit=$commit"
[ "$(db ".trees[.commits[\"$commit\"].tree] | keys | join(\" \")")" = "README.md docs/arch.png docs/arch.svg" ] || fail "the commit has other files"
[ "$(db ".commits[\"$commit\"].message")" = "new diagram" ] || fail "the message"
publish INPUT_COMMIT=true INPUT_COMMENT=false || fail "publish the same commit"
[ "$(db '.refs["heads/feature/x"]')" = "$commit" ] && [ ! -s "$tmp/output" ] || fail "an empty commit"
if publish INPUT_COMMIT=true FAKE_GH_DENY=contents; then fail "a commit that was refused is not reported"; fi
echo '{"ref": "refs/heads/feature/x"}' >"$tmp/push.json"
publish INPUT_COMMIT=true GITHUB_EVENT_PATH="$tmp/push.json" GITHUB_REF_TYPE=branch GITHUB_REF_NAME=feature/x || fail "publish after a push"
ok "publish commits the diagram to the branch"

echo "all $checks checks passed"
