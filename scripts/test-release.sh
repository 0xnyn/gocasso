#!/bin/sh
# Checks what GoReleaser made: that nothing is missing from the archives, the
# bundle and the cask, that the checksums are right, that the notices name every
# module in the programs, and that these have not grown beyond the limit.
#
# usage: scripts/test-release.sh DIST_DIR   (after "mise run snapshot")
set -eu

# The programs were 41 to 44 MiB when this was set: about 11 MB of icons and
# fonts, the rest code. Raising it is a reviewed decision.
MAX_BINARY_MB=${MAX_BINARY_MB:-50}

root=$(cd "$(dirname "$0")/.." && pwd)
dist=$(cd "$1" && pwd)
made="$root/.release/integrations"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() {
  echo "FAIL: $*" >&2
  exit 1
}
sum() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1; }

version=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$dist/metadata.json")
[ -n "$version" ] || fail "no version in metadata.json"

# Archives: six, each with the program, the licences, the man pages and the
# completions.
for system in darwin linux windows; do
  for arch in amd64 arm64; do
    if [ "$system" = windows ]; then
      archive="gocasso_${version}_${system}_$arch.zip" program=gocasso.exe
      unzip -Z1 "$dist/$archive" >"$tmp/list"
    else
      archive="gocasso_${version}_${system}_$arch.tar.gz" program=gocasso
      tar -tzf "$dist/$archive" >"$tmp/list"
    fi
    {
      printf '%s\n' "$program" LICENSE NOTICE CREDITS.md THIRD_PARTY_NOTICES.md README.md
      (cd "$root/.release" && find man completions -type f)
    } | sort >"$tmp/want"
    sort "$tmp/list" | diff "$tmp/want" - >&2 || fail "$archive does not have the right files (< missing, > unexpected)"
    [ -s "$dist/$archive.spdx.json" ] || [ -n "${SKIP_SBOM:-}" ] || fail "$archive has no SBOM"
    grep -q " $archive\$" "$dist/checksums.txt" || fail "$archive is not in checksums.txt"
  done
done
echo "ok: archives"

# Everything that is listed has the right checksum.
while read -r want name; do
  file="$dist/$name"
  [ -e "$file" ] || file="$made/$name"
  [ -e "$file" ] || fail "checksums.txt lists $name, which does not exist"
  [ "$(sum "$file")" = "$want" ] || fail "wrong checksum for $name"
done <"$dist/checksums.txt"
for name in gocasso.mcpb gocasso-cloud-diagrams.zip server.json; do
  grep -q " $name\$" "$dist/checksums.txt" || fail "$name is not in checksums.txt"
done
echo "ok: checksums"

# The bundle, and its entry in the registry, which names its checksum.
unzip -Z1 "$made/gocasso.mcpb" | sort >"$tmp/list"
for name in manifest.json server/gocasso server/gocasso.exe LICENSE NOTICE CREDITS.md THIRD_PARTY_NOTICES.md; do
  grep -Fxq "$name" "$tmp/list" || fail "$name is not in gocasso.mcpb"
done
grep -q "\"fileSha256\": \"$(sum "$made/gocasso.mcpb")\"" "$made/server.json" || fail "server.json has another checksum than gocasso.mcpb"
grep -q "/v$version/gocasso.mcpb\"" "$made/server.json" || fail "server.json has another version"
echo "ok: bundle"

# Linux packages.
for format in deb rpm apk; do
  [ "$(find "$dist" -maxdepth 1 -name "gocasso_*.$format" | wc -l)" -eq 2 ] || fail "there are not two .$format packages"
done
echo "ok: packages"

# Homebrew links only the man pages that the cask names.
cask=$(find "$dist" -name gocasso.rb)
for page in "$root"/.release/man/*; do
  grep -q "\"man/$(basename "$page")\"" "$cask" || fail "the cask does not name $(basename "$page"); add it in .goreleaser.yaml"
done
[ "$(grep -c '"man/' "$cask")" -eq "$(find "$root/.release/man" -type f | wc -l)" ] || fail "the cask names a man page that does not exist"
echo "ok: cask"

find "$dist" -type f \( -name gocasso -o -name gocasso.exe \) ! -path '*universal*' >"$tmp/programs"
[ "$(wc -l <"$tmp/programs")" -eq 6 ] || fail "there are not six programs"
while read -r file; do
  mb=$((($(wc -c <"$file") + 1048575) / 1048576))
  echo "size: $mb MiB, $(basename "$(dirname "$file")")"
  [ "$mb" -le "$MAX_BINARY_MB" ] || fail "$file has $mb MiB; the limit is $MAX_BINARY_MB"
  (cd "$root" && go run ./tools/licences -binary "$file") || fail "THIRD_PARTY_NOTICES.md is wrong; run go generate ./tools/licences"
done <"$tmp/programs"
