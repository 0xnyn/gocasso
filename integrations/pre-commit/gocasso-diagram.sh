#!/usr/bin/env bash
# The pre-commit hook "gocasso": draws the diagram again and fails if the one in
# the repository was not the same.
#
# usage: gocasso-diagram.sh ARGUMENTS OF gocasso draw
#
# A .drawio file that is there is brought up to date, and what was edited in it
# stays; --update-existing=false among the arguments draws it from scratch.
#
# --outfile must have an extension, because without one gocasso adds the
# provider to the name.
set -euo pipefail

say() { printf 'gocasso: %s\n' "$*" >&2; }
command -v gocasso >/dev/null 2>&1 || {
  say "gocasso is not on PATH; install it, or use the hook gocasso-golang or gocasso-docker"
  exit 1
}

outfile='' formats=''
previous=''
for arg in "$@"; do
  case "$previous" in
    --outfile) outfile=$arg ;;
    --format) formats=$arg ;;
  esac
  case "$arg" in
    --outfile=*) outfile=${arg#*=} ;;
    --format=*) formats=${arg#*=} ;;
  esac
  previous=$arg
done
formats=$(printf '%s' "${formats:-png}" | tr -d '[:space:]' | tr '[:upper:]' '[:lower:]')
extension=${outfile##*.}
case ",$formats," in
  *",$extension,"*) ;;
  *)
    say "give --outfile with the extension of one of the formats, such as --outfile architecture.svg --format svg"
    exit 1
    ;;
esac

files=() before=()
sum() { if [ -f "$1" ]; then git hash-object --no-filters -- "$1"; else echo none; fi; }
IFS=, read -r -a list <<<"$formats"
for f in "${list[@]}"; do
  files+=("${outfile%.*}.$f")
  before+=("$(sum "${outfile%.*}.$f")")
done

export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-0}
log=$(mktemp)
trap 'rm -f "$log"' EXIT
gocasso draw --update-existing "$@" >"$log" 2>&1 || {
  cat "$log" >&2
  exit 1
}

status=0
for i in "${!files[@]}"; do
  file=${files[$i]}
  if [ "$(sum "$file")" != "${before[$i]}" ]; then
    say "$file was out of date and has been drawn again; add it with: git add $file"
    status=1
  elif ! git ls-files --error-unmatch -- "$file" >/dev/null 2>&1; then
    say "$file is not in the repository; add it with: git add $file"
    status=1
  fi
done
exit "$status"
