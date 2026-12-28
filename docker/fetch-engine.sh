#!/bin/sh
# Downloads one engine release and verifies it before unpacking:
#
#   1. the signing key in docker/keys has the fingerprint written below;
#   2. the vendor's checksum file is signed by that key;
#   3. the archive matches the checksum file.
#
# usage: fetch-engine.sh terraform|tofu VERSION ARCH KEY_DIR OUT_DIR
set -eu

engine=$1 version=$2 arch=$3 keys=$4 out=$5

case "$engine" in
  terraform)
    base="https://releases.hashicorp.com/terraform/${version}"
    sig_suffix=sig
    key="$keys/hashicorp.asc"
    # https://www.hashicorp.com/trust/security
    fingerprint=C874011F0AB405110D02105534365D9472D7468F
    ;;
  tofu)
    base="https://github.com/opentofu/opentofu/releases/download/v${version}"
    sig_suffix=gpgsig
    key="$keys/opentofu.asc"
    # https://opentofu.org/docs/intro/install/standalone/
    fingerprint=E3E6E43D84CB852EADB0051D0C0AF313E5FD9F80
    ;;
  *)
    echo "fetch-engine: unknown engine: $engine" >&2
    exit 1
    ;;
esac

archive="${engine}_${version}_linux_${arch}.zip"
sums="${engine}_${version}_SHA256SUMS"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
GNUPGHOME="$work/gnupg"
export GNUPGHOME
mkdir -m 700 "$GNUPGHOME"

for file in "$archive" "$sums" "$sums.$sig_suffix"; do
  curl --fail --silent --show-error --location --proto '=https' --retry 3 \
    --output "$work/$file" "$base/$file"
done

gpg --batch --quiet --import "$key"
# VALIDSIG ends with the fingerprint of the primary key, whichever subkey signed.
gpg --batch --status-fd 1 --verify "$work/$sums.$sig_suffix" "$work/$sums" >"$work/status"
grep -q "^\[GNUPG:\] VALIDSIG .* ${fingerprint}\$" "$work/status" || {
  echo "fetch-engine: $sums is not signed by $fingerprint" >&2
  exit 1
}

# Exactly one line must name the archive.
awk -v f="$archive" '$2 == f' "$work/$sums" >"$work/expected"
[ "$(wc -l <"$work/expected")" -eq 1 ] || {
  echo "fetch-engine: $archive is not listed in $sums" >&2
  exit 1
}
(cd "$work" && sha256sum -c expected)

mkdir -p "$out/bin" "$out/doc/$engine"
unzip -q "$work/$archive" -d "$work/unpacked"
install -m 755 "$work/unpacked/$engine" "$out/bin/$engine"
# The engine keeps its own licence: BUSL-1.1 for Terraform, MPL-2.0 for OpenTofu.
find "$work/unpacked" -maxdepth 1 -name 'LICENSE*' -exec cp {} "$out/doc/$engine/" \;
[ -n "$(ls "$out/doc/$engine")" ] || {
  echo "fetch-engine: no licence file in $archive" >&2
  exit 1
}
