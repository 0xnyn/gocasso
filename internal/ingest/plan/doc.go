// Package plan loads Terraform plan JSON, what "terraform show -json" prints,
// and checks the inputs of the plan-file mode as the reference's validators.py
// does. The plan is kept as ordered generic values, as the reference has it.
//
// [Redactor] is the seam for hiding secrets in a debug dump; the package itself
// hides nothing.
//
// Allowed imports from this module: graph.
package plan
