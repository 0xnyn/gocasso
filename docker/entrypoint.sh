#!/bin/sh
# Makes one image serve two uses:
#
#   docker run IMAGE draw ...     runs gocasso
#   docker run IMAGE sh -c ...    runs a shell, which is how CI systems start jobs
#
# Only the programs listed here are passed through, so a gocasso command can
# never be shadowed by something that happens to be on PATH.
set -eu

case "${1-}" in
  sh | bash | ash | git | terraform | tofu | gocasso | /*) exec "$@" ;;
  *) exec /usr/bin/gocasso "$@" ;;
esac
