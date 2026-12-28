#!/usr/bin/env bash
# Runs every command in the READMEs of the examples and in the guides under
# docs/, in a copy of the repository, and checks what they print and write.
#
# usage: examples/test.sh [PATH_OF_GOCASSO] [--no-engine] [--only TEXT] [--verbose]
#
#   --no-engine   leave out what needs Terraform, OpenTofu or Terragrunt
#   --only TEXT   only documents with this in their path, such as 06-
#   --verbose     show each command and what it prints
#
# Cloud credentials are hidden from everything that it runs. Programs that are
# not on PATH can be named: TERRAFORM, TOFU, TERRAGRUNT. The AWS and Google Cloud
# providers are downloaded, once if TF_PLUGIN_CACHE_DIR names a folder.
set -euo pipefail
exec python3 -I "$(dirname "$0")/run.py" "$@"
