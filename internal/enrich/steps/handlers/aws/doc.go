// Package awshandlers ports the reference's resource_handlers_aws.py: what step
// 3 and step 16 do for AWS, and the functions that the AWS handler entries of
// step 10 name. [Register] puts them in a registry; nothing else is exported.
//
// Unless a comment says otherwise, a function does what the Python function of
// the same name does, quirks included.
//
// Allowed imports from this module: enrich, enrich/steps/handlers, graph, rules,
// rules/model.
package awshandlers
