// Package units reads how the units of a Terragrunt repository are wired: which
// output of which unit goes into which input variable.
//
//	found, err := units.Discover(root)
//	config, err := units.Read(dir)
//	fed := config.Feed("subnet_id", nil) // dependency "vpc", output "subnet_id"
//
// It takes the structure from the files and evaluates nothing but the paths of
// includes and dependencies, and those only as far as they consist of text and
// of find_in_parent_folders, get_terragrunt_dir and path_relative_to_include.
// What it cannot follow it reports. It never guesses. Package terragrunt has the
// links that the reference guesses, for compatibility.
//
// How Terragrunt itself reads these files was checked with version 1.2.4.
//
// Allowed imports from this module: graph, ingest/source/pyhcl2,
// ingest/terragrunt/hclexpr.
package units
