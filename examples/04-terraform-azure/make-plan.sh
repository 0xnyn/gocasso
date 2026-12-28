#!/usr/bin/env bash
# Makes plan.json and graph.dot of infra/ again, without an Azure login.
#
# "terraform plan" with the azurerm provider wants a login. "terraform test" can
# replace the provider by a mock that knows its schema and asks nobody, and
# prints its plan in the same form. What Azure would fill in stays "known after
# apply". It needs Terraform 1.7 or later and jq, and downloads the provider.
#
# usage: examples/04-terraform-azure/make-plan.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$here"/infra/*.tf "$work"
cat >"$work/plan.tftest.hcl" <<'HCL'
mock_provider "azurerm" {}

run "plan" {
  command = plan
}
HCL

cd "$work"
terraform init -input=false -no-color >/dev/null
terraform test -verbose -json >test.json
jq 'select(.type == "test_plan").test_plan
  | {format_version: .plan_format_version, resource_changes}' test.json >"$here/infra/plan.json"
terraform graph >"$here/infra/graph.dot"
echo "wrote infra/plan.json and infra/graph.dot"
