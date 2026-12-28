#!/usr/bin/env bash
# Makes the plans of this example again: plans/<unit>/tfplan.json, and plan.json
# in the two folders of remote-state/.
#
# It works in a copy with placeholder credentials, so it needs Terragrunt 1.0 or
# later, Terraform, jq and the network, but no AWS account. With your own units,
# leave the placeholders out: then it is the one terragrunt command below.
#
# usage: examples/16-multi-unit-stack/make-plans.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$here/live" "$here/modules" "$here/remote-state" "$work"

placeholders() {
  cat >"$1/placeholder_override.tf" <<'TF'
provider "aws" {
  access_key                  = "placeholder"
  secret_key                  = "placeholder"
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
}

terraform {
  backend "local" {}
}
TF
}

# Without the time and what this machine is called.
clean() {
  jq -c 'del(.timestamp)' "$1" >"$2"
}

for unit in "$work"/live/*/; do
  placeholders "$unit"
done
(cd "$work/live" && terragrunt run --all --non-interactive --log-level error --parallelism 1 \
  --json-out-dir "$work/plans" plan -- -input=false -refresh=false >/dev/null)
for unit in "$work"/live/*/; do
  name=$(basename "$unit")
  mkdir -p "$here/plans/$name"
  clean "$work/plans/$name/tfplan.json" "$here/plans/$name/tfplan.json"
done

# app reads the state of network, which nobody has applied here. A small state
# with a made-up ID takes its place, only for the plan.
cat >"$work/network.tfstate" <<'JSON'
{"version": 4, "terraform_version": "1.4.0", "serial": 1, "lineage": "example",
 "outputs": {"app_subnet_id": {"value": "subnet-0aaaaaaaaaaaaaaaa", "type": "string"}}, "resources": []}
JSON
cat >"$work/remote-state/app/state_override.tf" <<TF
data "terraform_remote_state" "base" {
  backend = "local"
  config  = { path = "$work/network.tfstate" }
}
TF
for unit in network app; do
  dir=$work/remote-state/$unit
  placeholders "$dir"
  (cd "$dir" && terraform init -input=false -no-color >/dev/null &&
    terraform plan -input=false -lock=false -refresh=false -no-color -out=tfplan >/dev/null &&
    terraform show -json tfplan >"$dir/shown.json")
  clean "$dir/shown.json" "$here/remote-state/$unit/plan.json"
done
sed -i.bak "s#$work#/tmp/example#g" "$here/remote-state/app/plan.json" && rm "$here/remote-state/app/plan.json.bak"
echo "wrote plans/*/tfplan.json and remote-state/*/plan.json"
