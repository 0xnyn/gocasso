#!/usr/bin/env bash
# The steps of the setup action. Also used by the diagram action.
#
#   install.sh names     prints the name of the archive, for the cache
#   install.sh install   downloads, verifies and unpacks it, and adds it to PATH
#
# Settings: INPUT_VERSION, INPUT_VERIFY, INPUT_DOWNLOAD_BASE, and the variables
# that GitHub sets on each runner. Only the archive is cached. The checksums and
# their signature are always downloaded, so a changed cache is found.
set -euo pipefail

REPO=0xnyn/gocasso

die() {
  echo "::error title=setup gocasso::$*"
  exit 1
}
have() { command -v "$1" >/dev/null 2>&1; }

unix_path() { if have cygpath; then cygpath -u "$1"; else printf '%s\n' "$1"; fi; }
native_path() { if have cygpath; then cygpath -w "$1"; else printf '%s\n' "$1"; fi; }

fetch() { # url file
  curl --fail --silent --show-error --location --retry 3 --output "$2" "$1"
}

sha256_of() {
  if have sha256sum; then
    sha256sum "$1" | cut -d ' ' -f 1 | tr -d '\134'
  else
    shasum -a 256 "$1" | cut -d ' ' -f 1
  fi
}

names() {
  version=${INPUT_VERSION:-}
  version=${version#v}
  [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] ||
    die "version must be a full version such as 0.1.0, not '${INPUT_VERSION:-}'"
  program=gocasso
  case "${RUNNER_OS:-}" in
    Linux) os=linux ext=tar.gz ;;
    macOS) os=darwin ext=tar.gz ;;
    Windows) os=windows ext=zip program=gocasso.exe ;;
    *) die "there is no build for the system '${RUNNER_OS:-}'" ;;
  esac
  case "${RUNNER_ARCH:-}" in
    X64) arch=amd64 ;;
    ARM64) arch=arm64 ;;
    *) die "there is no build for the processor '${RUNNER_ARCH:-}'" ;;
  esac
  archive="gocasso_${version}_${os}_${arch}.${ext}"
  base_dir="$(unix_path "${RUNNER_TEMP:?}")/gocasso"
  archive_dir="$base_dir/archive/$version"
}

verify_signature() {
  case "${INPUT_VERIFY:-auto}" in
    checksum) return ;;
    signature) have cosign || die "verify is 'signature', but cosign is not installed; add sigstore/cosign-installer before this step" ;;
    auto)
      if ! have cosign; then
        echo "cosign is not installed: checking the checksum, not the signature"
        return
      fi
      ;;
    *) die "verify must be auto, signature or checksum, not '$INPUT_VERIFY'" ;;
  esac
  fetch "$url/checksums.txt.sigstore.json" "$work/checksums.txt.sigstore.json" || die "the release has no signature"
  cosign verify-blob "$work/checksums.txt" \
    --bundle "$work/checksums.txt.sigstore.json" \
    --certificate-identity "https://github.com/$REPO/.github/workflows/release.yml@refs/tags/v$version" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com ||
    die "the signature of checksums.txt is not valid"
}

install() {
  url="${INPUT_DOWNLOAD_BASE:-https://github.com/$REPO/releases/download}/v$version"
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  fetch "$url/checksums.txt" "$work/checksums.txt" || die "version $version was not found at $url"
  verify_signature
  want=$(awk -v f="$archive" '$2 == f { print $1 }' "$work/checksums.txt")
  [ -n "$want" ] || die "$archive is not listed in checksums.txt"

  mkdir -p "$archive_dir"
  file="$archive_dir/$archive"
  if [ -f "$file" ] && [ "$(sha256_of "$file")" != "$want" ]; then
    echo "::warning title=setup gocasso::the archive in the cache is not the released one; downloading it again"
    rm -f "$file"
  fi
  if [ ! -f "$file" ]; then
    fetch "$url/$archive" "$work/$archive" || die "could not download $archive"
    got=$(sha256_of "$work/$archive")
    [ "$got" = "$want" ] || die "checksum mismatch for $archive: want $want, got $got"
    mv "$work/$archive" "$file"
  fi

  bin="$base_dir/bin/$version"
  mkdir -p "$bin"
  if [ "$os" = windows ]; then
    # Not every Windows runner has unzip. The tar of Windows reads zip files; the
    # one of Git, which comes first in the path, does not.
    if have unzip; then
      unzip -q -o "$file" "$program" -d "$bin"
    else
      "$(unix_path "${SYSTEMROOT:?}")/System32/tar.exe" -xf "$(native_path "$file")" -C "$(native_path "$bin")" "$program"
    fi
  else
    tar -xzf "$file" -C "$bin" "$program"
  fi
  chmod +x "$bin/$program"
  "$bin/$program" version
  native_path "$bin" >>"${GITHUB_PATH:?}"
  {
    echo "version=$version"
    echo "path=$(native_path "$bin/$program")"
  } >>"${GITHUB_OUTPUT:?}"
}

names
case "${1:-}" in
  names)
    {
      echo "archive=$archive"
      echo "archive-dir=$(native_path "$archive_dir")"
    } >>"${GITHUB_OUTPUT:?}"
    ;;
  install) install ;;
  *) die "usage: install.sh names|install" ;;
esac
