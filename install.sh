#!/bin/sh
# Installs a released gocasso binary on Linux or macOS, after verifying it.
#
#   curl -fsSL https://raw.githubusercontent.com/0xnyn/gocasso/main/install.sh | sh
#
# Settings, as environment variables:
#
#   GOCASSO_VERSION        version to install, e.g. 0.1.0 (default: latest stable)
#   GOCASSO_INSTALL_DIR    where to put the binary (default: ~/.local/bin)
#   GOCASSO_VERIFY         "checksum" skips the signature check even when cosign
#                          is installed (default: check it when cosign is there)
#   GOCASSO_DOWNLOAD_BASE  where releases are downloaded from (for mirrors and tests)
#
# The archive must match the release's checksums.txt. When cosign is installed,
# checksums.txt must also carry a signature made by the release workflow of this
# repository. If anything does not match, nothing is installed.
set -eu

REPO=0xnyn/gocasso

say() { printf '%s\n' "gocasso: $*" >&2; }
die() {
  say "error: $*"
  exit 1
}
have() { command -v "$1" >/dev/null 2>&1; }

fetch() { # url file
  if have curl; then
    curl --fail --silent --show-error --location --retry 3 --output "$2" "$1"
  elif have wget; then
    wget --quiet --output-document="$2" "$1"
  else
    die "curl or wget is required"
  fi
}

latest_version() {
  fetch "https://api.github.com/repos/$REPO/releases/latest" "$tmp/latest.json" ||
    die "no stable release found; set GOCASSO_VERSION to install a pre-release"
  sed -n 's/.*"tag_name": *"v\([^"]*\)".*/\1/p' "$tmp/latest.json" | head -n 1
}

sha256_of() {
  if have sha256sum; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif have shasum; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    die "sha256sum or shasum is required to verify the download"
  fi
}

verify_signature() {
  if [ "${GOCASSO_VERIFY:-}" = checksum ]; then
    say "signature check skipped on request"
    return
  fi
  if ! have cosign; then
    say "cosign is not installed: checking the checksum, not the signature"
    return
  fi
  fetch "$base/checksums.txt.sigstore.json" "$tmp/checksums.txt.sigstore.json" ||
    die "the release has no signature"
  cosign verify-blob "$tmp/checksums.txt" \
    --bundle "$tmp/checksums.txt.sigstore.json" \
    --certificate-identity "https://github.com/$REPO/.github/workflows/release.yml@refs/tags/v$version" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com >&2 ||
    die "the signature of checksums.txt is not valid"
}

main() {
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) die "this script supports Linux and macOS; for Windows see https://github.com/$REPO/releases" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die "no build for $(uname -m)" ;;
  esac

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  version=${GOCASSO_VERSION:-}
  [ -n "$version" ] || version=$(latest_version)
  version=${version#v}
  [ -n "$version" ] || die "could not find out the latest version"

  base="${GOCASSO_DOWNLOAD_BASE:-https://github.com/$REPO/releases/download}/v$version"
  archive="gocasso_${version}_${os}_${arch}.tar.gz"
  say "downloading $archive"
  fetch "$base/checksums.txt" "$tmp/checksums.txt" || die "version $version not found"
  fetch "$base/$archive" "$tmp/$archive" || die "could not download $archive"

  verify_signature
  want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
  [ -n "$want" ] || die "$archive is not listed in checksums.txt"
  got=$(sha256_of "$tmp/$archive")
  [ "$got" = "$want" ] || die "checksum mismatch for $archive: want $want, got $got"

  tar -xzf "$tmp/$archive" -C "$tmp" gocasso
  dir=${GOCASSO_INSTALL_DIR:-$HOME/.local/bin}
  mkdir -p "$dir"
  # Copy next to the target, then rename, so a running gocasso is not damaged.
  cp "$tmp/gocasso" "$dir/.gocasso.new"
  chmod 755 "$dir/.gocasso.new"
  mv -f "$dir/.gocasso.new" "$dir/gocasso"

  say "installed $("$dir/gocasso" version | head -n 1) to $dir/gocasso"
  case ":$PATH:" in
    *":$dir:"*) ;;
    *) say "add $dir to your PATH to run it by name" ;;
  esac
}

# Called last, so a partly downloaded script does nothing.
main
