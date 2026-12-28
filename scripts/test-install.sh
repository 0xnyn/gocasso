#!/bin/sh
# Tests install.sh against locally built archives. Needs curl.
#
# usage: scripts/test-install.sh DIST_DIR   (after "mise run snapshot")
set -eu

dist=$(cd "$1" && pwd)
root=$(cd "$(dirname "$0")/.." && pwd)
version=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$dist/metadata.json")
[ -n "$version" ] || {
  echo "no version in $dist/metadata.json" >&2
  exit 1
}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

release="$tmp/release/v$version"
mkdir -p "$release"
cp "$dist"/gocasso_*.tar.gz "$dist/checksums.txt" "$release/"

run_install() { # target directory
  GOCASSO_VERSION=$version GOCASSO_INSTALL_DIR=$1 GOCASSO_VERIFY=checksum \
    GOCASSO_DOWNLOAD_BASE="file://$tmp/release" sh "$root/install.sh"
}
must_refuse() { # name
  if run_install "$tmp/$1" 2>"$tmp/$1.log"; then
    echo "FAIL: $1: install.sh succeeded" >&2
    exit 1
  fi
  if [ -e "$tmp/$1/gocasso" ]; then
    echo "FAIL: $1: a binary was installed" >&2
    exit 1
  fi
  grep -q "$2" "$tmp/$1.log" || {
    echo "FAIL: $1: unexpected message:" >&2
    cat "$tmp/$1.log" >&2
    exit 1
  }
  echo "ok: $1"
}

run_install "$tmp/good"
"$tmp/good/gocasso" version | grep -q "^gocasso $version\$"
echo "ok: good release"

for f in "$release"/*.tar.gz; do printf x >>"$f"; done
must_refuse tampered-archive "checksum mismatch"

: >"$release/checksums.txt"
must_refuse unlisted-archive "not listed"

rm "$release/checksums.txt"
must_refuse missing-checksums "not found"
