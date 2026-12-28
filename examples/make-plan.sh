#!/usr/bin/env bash
# Makes the plan files of an example again: plan.json and graph.dot in its folder.
#
# It plans a copy of the code with placeholder credentials, so it needs Terraform
# and the network, for the provider, but no AWS account. With your own code you
# leave the placeholders out and run the four terraform commands below yourself.
#
# usage: examples/make-plan.sh FOLDER [STATE]
#   FOLDER  a folder with Terraform code for AWS that looks nothing up
#   STATE   a state to plan against, so that the plan has more than "create"
set -euo pipefail

[ $# -ge 1 ] || {
  sed -n '2,/^set /p' "$0" | sed '$d' | cut -c3- >&2
  exit 2
}
folder=$(cd "$1" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$folder"/. "$work"
[ $# -lt 2 ] || cp "$2" "$work/terraform.tfstate"

cat >"$work/placeholder_override.tf" <<'TF'
provider "aws" {
  access_key                  = "placeholder"
  secret_key                  = "placeholder"
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
}
TF

cd "$work"
terraform init -input=false -no-color >/dev/null
terraform plan -input=false -lock=false -refresh=false -no-color -out=tfplan >/dev/null
terraform show -json tfplan >"$folder/plan.json"
terraform graph >"$folder/graph.dot"
echo "wrote $1/plan.json and $1/graph.dot"
