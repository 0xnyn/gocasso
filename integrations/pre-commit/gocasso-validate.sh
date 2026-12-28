#!/usr/bin/env bash
# The pre-commit hook "gocasso-validate": checks graph and annotation files, each
# with "gocasso validate", and fails if one has errors.
#
# usage: gocasso-validate.sh [--graph=FILE] FILES...
#
# Annotation files are checked against the graph file that --graph names, or else
# NAME.annotations.yml against NAME.tvg.json if that is there.
set -euo pipefail

command -v gocasso >/dev/null 2>&1 || {
  echo "gocasso: gocasso is not on PATH; install it" >&2
  exit 1
}

graph=''
status=0
for arg in "$@"; do
  args=("$arg")
  case "$arg" in
    --graph=*)
      graph=${arg#*=}
      continue
      ;;
    *.yml | *.yaml)
      if [ -n "$graph" ]; then
        args+=(--graph "$graph")
      elif [[ $arg == *.annotations.y*ml ]] && [ -f "${arg%.annotations.y*ml}.tvg.json" ]; then
        args+=(--graph "${arg%.annotations.y*ml}.tvg.json")
      fi
      ;;
  esac
  echo "$arg"
  gocasso validate "${args[@]}" 2>&1 || status=1
done
exit "$status"
