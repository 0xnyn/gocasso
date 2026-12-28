#!/usr/bin/env bash
# Draws all pictures of the examples again: it runs the commands in their
# READMEs here, where test.sh runs them in a copy. The footer has a fixed time
# and paths within the repository, so the same gocasso makes the same files.
#
# usage: examples/render.sh [PATH_OF_GOCASSO] [--no-engine] [--only TEXT]
#
# With --no-engine the pictures that need Terraform, OpenTofu or Terragrunt stay
# as they are.
set -euo pipefail
exec python3 -I "$(dirname "$0")/run.py" --in-place "$@"
