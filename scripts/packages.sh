#!/bin/sh
# Prints the Go packages of one group, so that CI can test the expensive ones in
# jobs of their own. A new package is in "unit" until it is named here.
#
# usage: scripts/packages.sh parity|render|app|unit
set -eu
cd "$(dirname "$0")/.."

module=$(go list -m)
parity="^$module/(internal/(enrich|build)|tools/parity)(/|\$)"       # replay the golden cases
render="^$module/internal/(render|scene|layout|bench)(/|\$)"         # draw
app="^$module/(cmd|internal/(engine|cli|mcpserver|explain))(/|\$)"   # do both

packages=$(go list ./...)
case "${1-}" in
  parity) printf '%s\n' "$packages" | grep -E "$parity" ;;
  render) printf '%s\n' "$packages" | grep -E "$render" ;;
  app) printf '%s\n' "$packages" | grep -E "$app" ;;
  unit) printf '%s\n' "$packages" | grep -vE "$parity|$render|$app" ;;
  *)
    echo "usage: $0 parity|render|app|unit" >&2
    exit 2
    ;;
esac
