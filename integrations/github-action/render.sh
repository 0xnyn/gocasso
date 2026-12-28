#!/usr/bin/env bash
# Draws the diagram of the checkout and, on pull requests, that of the base.
# The inputs of action.yml come as INPUT_ variables; see there.
#
# Never add "set -x" here: FETCH_TOKEN would end up in the log.
set -euo pipefail

die() {
  echo "::error title=gocasso::$*"
  exit 1
}
warn() { echo "::warning title=gocasso::$*"; }
unix_path() { if command -v cygpath >/dev/null 2>&1; then cygpath -u "$1"; else printf '%s\n' "$1"; fi; }
native_path() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi; }
absolute() { case "$1" in "" | /* | [A-Za-z]:*) printf '%s\n' "$1" ;; *) printf '%s\n' "$PWD/$1" ;; esac; }

gocasso=$(unix_path "$(absolute "${GOCASSO:?}")")
work="$(unix_path "${RUNNER_TEMP:?}")/gocasso/diagram"
rm -rf "$work"
mkdir -p "$work/out" "$work/base"

# "both" is what TerraVision's action calls png and svg.
IFS=, read -r -a formats <<<"$(printf '%s' "${INPUT_FORMAT:-svg}" | tr -d '[:space:]' | tr '[:upper:]' '[:lower:]')"
[ "${formats[*]}" != both ] || formats=(png svg)
[ ${#formats[@]} -gt 0 ] || die "format is empty"
for f in "${formats[@]}"; do
  [[ $f =~ ^[a-z]+$ ]] || die "format must be names separated by commas, not '$INPUT_FORMAT'"
done
outfile=${INPUT_OUTFILE:-architecture}
case "$outfile" in
  /* | [A-Za-z]:* | .. | ../* | */../* | */..) die "outfile must be inside the repository, not '$outfile'" ;;
  */) die "outfile must be the name of a file, not '$outfile'" ;;
esac
outfile=${outfile#./}
for f in "${formats[@]}"; do outfile=${outfile%".$f"}; done

git_here() { git rev-parse --verify --quiet HEAD >/dev/null 2>&1; }

if [ -n "${INPUT_SOURCE_DATE_EPOCH:-}" ]; then
  export SOURCE_DATE_EPOCH=$INPUT_SOURCE_DATE_EPOCH
elif [ -z "${SOURCE_DATE_EPOCH:-}" ]; then
  if [ "${INPUT_COMMIT:-}" = true ] || ! git_here; then
    export SOURCE_DATE_EPOCH=0
  else
    SOURCE_DATE_EPOCH=$(git log -1 --format=%ct)
    export SOURCE_DATE_EPOCH
  fi
fi

# What extra-args says about updating a draw.io file is kept apart, because the
# picture of the base is drawn with another file, or none.
extra=() update_extra=() update='' previous=''
while IFS= read -r line; do
  line=${line%$'\r'}
  if [ "$previous" = --update ]; then
    update=$line previous=''
    continue
  fi
  previous=$line
  case "$line" in
    "" | --update | --update-existing | --update-existing=*) ;;
    --update=*) update=${line#*=} ;;
    --keep-removed* | --restore-deleted* | --update-force* | --ignore-settings*) update_extra+=("$line") ;;
    *) extra+=("$line") ;;
  esac
done <<<"${INPUT_EXTRA_ARGS:-}"
[ "$previous" != --update ] || die "extra-args has --update without a file"

# A .drawio file that is there may have been edited, so it is updated and not
# replaced, unless overwrite-drawio says so.
if [ "${INPUT_OVERWRITE_DRAWIO:-false}" = true ]; then
  [ -z "$update" ] || die "overwrite-drawio and --update in extra-args exclude each other"
elif [[ ",$(IFS=, && printf '%s' "${formats[*]}")," == *,drawio,* ]] && [ -z "$update" ] && [ -f "$outfile.drawio" ]; then
  update=$outfile.drawio
fi

# draw OUT FORMATS PLANFILE GRAPHFILE UPDATE: draws the source below the current
# folder, and brings the draw.io file UPDATE up to date unless it is empty.
draw() {
  local args=(draw --source "${INPUT_SOURCE:-.}" --outfile "$(native_path "$1")" --format "$2") line
  [ -z "$3" ] || args+=(--planfile "$3")
  [ -z "$4" ] || args+=(--graphfile "$4")
  while IFS= read -r line; do
    line=${line%$'\r'}
    [ -z "$line" ] || args+=(--varfile "$line")
  done <<<"${INPUT_VARFILE:-}"
  [ -z "${INPUT_ANNOTATE:-}" ] || args+=(--annotate "$INPUT_ANNOTATE")
  [ ${#extra[@]} -eq 0 ] || args+=("${extra[@]}")
  if [ -n "$5" ]; then
    args+=(--update "$5")
    [ ${#update_extra[@]} -eq 0 ] || args+=("${update_extra[@]}")
  fi
  # The token is only for fetching the base commit.
  env -u FETCH_TOKEN "$gocasso" "${args[@]}"
}

# The pictures of comments are PNG, whatever was asked for.
wanted=$(IFS=, && printf '%s' "${formats[*]}")
all=$wanted
[[ ",$all," == *,png,* ]] || all=$all,png
name=$(basename "$outfile")
echo "::group::Draw ${INPUT_SOURCE:-.}"
draw "$work/out/$name.${formats[0]}" "$all" "$(absolute "${INPUT_PLANFILE:-}")" "$(absolute "${INPUT_GRAPHFILE:-}")" "$update" ||
  die "the diagram of '${INPUT_SOURCE:-.}' could not be drawn; see the log above"
echo "::endgroup::"

mkdir -p "$(dirname "$outfile")"
files=()
for f in "${formats[@]}"; do
  cp "$work/out/$name.$f" "$outfile.$f"
  files+=("$outfile.$f")
done
mv "$work/out/$name.png" "$work/after.png"
mkdir "$work/upload"
for f in "${formats[@]}"; do cp "$outfile.$f" "$work/upload/"; done
cp "$work/after.png" "$work/upload/after.png"

fetch() { # commit depth
  export GIT_TERMINAL_PROMPT=0
  git fetch --quiet --no-tags --depth="$2" origin "$1" 2>/dev/null && return
  # The checkout did not keep its credentials. They go in through the
  # environment, because arguments are visible to other processes.
  [ -n "${FETCH_TOKEN:-}" ] || return 1
  GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="http.${GITHUB_SERVER_URL:-https://github.com}/.extraheader" \
    GIT_CONFIG_VALUE_0="AUTHORIZATION: basic $(printf 'x-access-token:%s' "$FETCH_TOKEN" | base64 | tr -d '\r\n')" \
    git fetch --quiet --no-tags --depth="$2" origin "$1"
}

# base_commit prints what the pull request is compared with. GitHub checks out
# a merge of the pull request; its first parent is the base with everything
# that others have merged since.
base_commit() {
  local head base
  head=$(git rev-parse HEAD)
  if [ "$head" = "${GITHUB_SHA:-}" ] && fetch "$head" 2 >&2 && git rev-parse --verify --quiet 'HEAD^2' >/dev/null; then
    git rev-parse 'HEAD^1'
    return
  fi
  base=$(jq -r '.pull_request.base.sha // empty' "${GITHUB_EVENT_PATH:?}")
  [ -n "$base" ] || return 1
  git cat-file -e "$base^{commit}" 2>/dev/null || fetch "$base" 1 >&2 || return 1
  printf '%s\n' "$base"
}

draw_base() {
  local base plan graph root prefix wants=png was=''
  base=$(base_commit) || {
    warn "the base commit could not be fetched; there is no picture of before"
    return 1
  }
  root="$work/base/tree"
  git worktree prune
  git worktree add --quiet --detach "$root" "$base" || return 1
  prefix=$(git rev-parse --show-prefix)
  plan=$(absolute "${INPUT_BASE_PLANFILE:-}") graph=$(absolute "${INPUT_BASE_GRAPHFILE:-}")
  if [ -n "${INPUT_PLANFILE:-}" ] && [ -z "$plan" ]; then
    if [ ! -f "$root/$prefix$INPUT_PLANFILE" ] || [ ! -f "$root/$prefix${INPUT_GRAPHFILE:-}" ]; then
      echo "::notice title=gocasso::There is no picture of before: set base-planfile and base-graphfile to the plan of the base branch."
      return 1
    fi
    plan=$INPUT_PLANFILE graph=${INPUT_GRAPHFILE:-}
  fi
  if ! (cd "$root/$prefix" 2>/dev/null && [ -e "${INPUT_SOURCE:-.}" ]); then
    echo "'${INPUT_SOURCE:-.}' is new in this pull request"
    return 1
  fi
  # A draw.io file remembers its title and other settings. If they shaped the
  # picture of after, those of the base have to shape the picture of before.
  if [ -n "$update" ] && [ "$(absolute "$update")" != "$update" ] && [ -f "$root/$prefix$update" ]; then
    was=$update wants=drawio,png
  fi
  (cd "$root/$prefix" && draw "$work/before.png" "$wants" "$plan" "$graph" "$was") || {
    warn "the base commit $base could not be drawn; there is no picture of before"
    return 1
  }
}

changed=
case "${GITHUB_EVENT_NAME:-}" in
  pull_request | pull_request_target)
    if [ "${INPUT_COMPARE:-true}" = true ]; then
      echo "::group::Draw the base"
      if draw_base; then
        cp "$work/before.png" "$work/upload/before.png"
        if cmp -s "$work/before.png" "$work/after.png"; then changed=false; else changed=true; fi
      fi
      git worktree remove --force "$work/base/tree" 2>/dev/null || true
      echo "::endgroup::"
    fi
    ;;
esac

{
  echo "dir=$(native_path "$work/upload")"
  echo "changed=$changed"
  echo "files<<gocasso-end-of-files"
  printf '%s\n' "${files[@]}"
  echo "gocasso-end-of-files"
} >>"${GITHUB_OUTPUT:?}"
