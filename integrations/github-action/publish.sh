#!/usr/bin/env bash
# Commits the diagrams and comments on the pull request, through GitHub's API:
# no Git credentials are needed, and commits are signed by GitHub.
#
# Never add "set -x" here: gh resolves a token.
set -euo pipefail

repo=${GITHUB_REPOSITORY:?}
server=${GITHUB_SERVER_URL:-https://github.com}
event=${GITHUB_EVENT_PATH:?}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dir=$DIR
if command -v cygpath >/dev/null 2>&1; then dir=$(cygpath -u "$DIR"); fi

notice() { echo "::notice title=gocasso::$*"; }
warn() { echo "::warning title=gocasso::$*"; }
output() { echo "$1=$2" >>"${GITHUB_OUTPUT:?}"; }
from_event() { jq -r "$1 // empty" "$event"; }
escape_path() { jq -rn --arg p "$1" '$p | split("/") | map(@uri) | join("/")'; }

# api METHOD PATH [JSON FILE]: calls the API and prints the answer.
api() {
  local args=(--method "$1" "repos/$repo/$2")
  [ $# -lt 3 ] || args+=(--input "$3")
  gh api "${args[@]}"
}

# commit_files BRANCH MESSAGE new|existing PATH=FILE...: adds files to a branch
# and prints its commit. Without a difference there is no new commit. "new"
# makes a branch that does not exist, without the history of the repository.
commit_files() {
  local branch=$1 message=$2 mode=$3 pair try parent tree new sha ref status
  shift 3
  : >"$work/entries"
  for pair in "$@"; do
    base64 <"${pair#*=}" | tr -d '\r\n' >"$work/base64"
    jq -n --rawfile c "$work/base64" '{content: $c, encoding: "base64"}' >"$work/blob.json"
    sha=$(api POST git/blobs "$work/blob.json" | jq -r .sha) || return 1
    jq -n --arg p "${pair%%=*}" --arg s "$sha" '{path: $p, mode: "100644", type: "blob", sha: $s}' >>"$work/entries"
  done
  ref=heads/$(escape_path "$branch")
  for try in 1 2 3 4 5; do
    parent='' tree='' status=0
    api GET "git/ref/$ref" >"$work/ref.json" 2>"$work/ref.err" || status=$?
    if [ "$status" = 0 ]; then
      parent=$(jq -r .object.sha "$work/ref.json")
      tree=$(api GET "git/commits/$parent" | jq -r .tree.sha) || return 1
    elif [ "$mode" != new ] || ! grep -q 'HTTP 404' "$work/ref.err"; then
      cat "$work/ref.err" >&2
      return 1
    fi
    jq -s --arg t "$tree" '{tree: .} + (if $t == "" then {} else {base_tree: $t} end)' "$work/entries" >"$work/tree.json"
    new=$(api POST git/trees "$work/tree.json" | jq -r .sha) || return 1
    if [ "$new" = "$tree" ]; then
      printf '%s\n' "$parent"
      return
    fi
    jq -n --arg m "$message" --arg t "$new" --arg p "$parent" \
      '{message: $m, tree: $t, parents: (if $p == "" then [] else [$p] end)}' >"$work/commit.json"
    sha=$(api POST git/commits "$work/commit.json" | jq -r .sha) || return 1
    # Another run may have been faster; then this fails and is tried again.
    if [ -n "$parent" ]; then
      jq -n --arg s "$sha" '{sha: $s, force: false}' >"$work/update.json"
      api PATCH "git/refs/$ref" "$work/update.json" >/dev/null 2>"$work/ref.err" && { printf '%s\n' "$sha"; return; }
    else
      jq -n --arg r "refs/heads/$branch" --arg s "$sha" '{ref: $r, sha: $s}' >"$work/update.json"
      api POST git/refs "$work/update.json" >/dev/null 2>"$work/ref.err" && { printf '%s\n' "$sha"; return; }
    fi
    sleep "${GOCASSO_RETRY_SECONDS:-$try}"
  done
  cat "$work/ref.err" >&2
  return 1
}

number=$(from_event .pull_request.number)
fork=false
if [ -n "$number" ] && [ "$(from_event .pull_request.head.repo.full_name)" != "$repo" ]; then fork=true; fi

if [ "${INPUT_COMMIT:-}" = true ]; then
  branch=''
  if [ -n "$number" ]; then
    branch=$(from_event .pull_request.head.ref)
  elif [ "${GITHUB_REF_TYPE:-}" = branch ]; then
    branch=${GITHUB_REF_NAME:-}
  fi
  if [ "$fork" = true ]; then
    notice "The diagram is not committed: the pull request comes from another repository."
  elif [ -z "$branch" ]; then
    notice "The diagram is not committed: this run is not for a branch."
  else
    pairs=()
    prefix=$(git rev-parse --show-prefix)
    while IFS= read -r file; do
      [ -z "$file" ] || pairs+=("$prefix$file=$file")
    done <<<"$FILES"
    before=$(api GET "git/ref/heads/$(escape_path "$branch")" | jq -r .object.sha)
    commit=$(commit_files "$branch" "$INPUT_COMMIT_MESSAGE" existing "${pairs[@]}") || {
      echo "::error title=gocasso::The diagram could not be committed to '$branch'. The job needs 'contents: write', and the branch must allow it."
      exit 1
    }
    if [ "$commit" = "$before" ]; then
      echo "The diagram in '$branch' is current."
    else
      echo "Committed the diagram to '$branch' as $commit."
      output commit "$commit"
    fi
  fi
fi

[ -n "$number" ] && [ "${INPUT_COMMENT:-}" = true ] || exit 0

# image TITLE FILE: a picture for a comment, or nothing.
commit=''
if [ "$fork" = false ] && [ "${INPUT_IMAGES:-branch}" = branch ] && [ "$CHANGED" != false ]; then
  folder="pr-$number/$(printf '%s' "$INPUT_ID" | tr -c 'A-Za-z0-9._-' '-')"
  pairs=("$folder/after.png=$dir/after.png")
  [ ! -f "$dir/before.png" ] || pairs+=("$folder/before.png=$dir/before.png")
  commit=$(commit_files "${INPUT_IMAGES_BRANCH:?}" "Diagrams of pull request $number" new "${pairs[@]}") || {
    commit=''
    warn "The pictures could not be committed to '$INPUT_IMAGES_BRANCH', so the comment only has a link. The job needs 'contents: write'; or set images to link."
  }
fi
image() { printf '<img alt="%s" src="%s/%s/raw/%s/%s/%s">' "$1" "$server" "$repo" "$commit" "$folder" "$2"; }

marker="<!-- gocasso-diagram: $(printf '%s' "$INPUT_ID" | tr -c 'A-Za-z0-9._-' '-') -->"
{
  echo "$marker"
  echo "### Architecture diagram"
  echo
  if [ "$CHANGED" = false ]; then
    echo "This pull request does not change the diagram."
  elif [ -n "$commit" ] && [ -f "$dir/before.png" ]; then
    printf '| Before | After |\n|---|---|\n| %s | %s |\n' "$(image Before before.png)" "$(image After after.png)"
  elif [ -n "$commit" ]; then
    image Diagram after.png
    echo
  elif [ -f "$dir/before.png" ]; then
    echo "This pull request changes the diagram."
  else
    echo "The diagram was drawn. There is nothing to compare it with."
  fi
  echo
  if [ -n "${ARTIFACT_URL:-}" ]; then echo "[Download the diagrams]($ARTIFACT_URL)"; fi
  sha=$(from_event .pull_request.head.sha)
  echo
  echo "<sub>Commit ${sha:0:12}, [run]($server/$repo/actions/runs/${GITHUB_RUN_ID:-})</sub>"
} >"$work/comment.md"
grep -v '^<!--' "$work/comment.md" >>"${GITHUB_STEP_SUMMARY:-/dev/null}"

if [ "$fork" = true ]; then
  notice "There is no comment, because the pull request comes from another repository and its token may only read. The diagrams are in the artifact and the summary."
  exit 0
fi

jq -n --rawfile b "$work/comment.md" '{body: $b}' >"$work/comment.json"
gh api --paginate "repos/$repo/issues/$number/comments?per_page=100" >"$work/comments.json" || {
  echo "::error title=gocasso::The comments could not be read. The job needs 'pull-requests: write'."
  exit 1
}
id=$(jq -rs --arg m "$marker" '[.[][] | select(.body | startswith($m))][0].id // empty' "$work/comments.json")
if [ -n "$id" ]; then
  answer=$(api PATCH "issues/comments/$id" "$work/comment.json")
elif [ "$CHANGED" = false ]; then
  echo "The diagram did not change, and there is no comment to update."
  exit 0
else
  answer=$(api POST "issues/$number/comments" "$work/comment.json")
fi
output comment-url "$(jq -r .html_url <<<"$answer")"
