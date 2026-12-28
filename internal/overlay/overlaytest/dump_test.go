package overlaytest_test

import (
	"os"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/overlaytest"
)

// Every value with "leak" in its name is a secret; the rest has to stay.
//
//nolint:gosec // G101: none of these is a real secret
const secretDump = `{
 "codepath": "/src",
 "plandata": {
  "format_version": "1.2",
  "variables": {"pin": {"value": 4711}, "db_password": {"value": "leak-variable"}, "size": {"value": "keep-size"}},
  "planned_values": {
   "outputs": {"url": {"sensitive": true, "value": "leak-output"}, "name": {"sensitive": false, "value": "keep-output"}},
   "root_module": {"child_modules": [{"address": "module.a", "resources": [{"address": "module.a.aws_x.y", "type": "aws_x",
     "values": {"content": "leak-nested", "size": "keep-nested"}, "sensitive_values": {"content": true}}]}]}
  },
  "resource_changes": [{"address": "aws_db_instance.main", "type": "aws_db_instance", "change": {"actions": ["update"],
    "before": {"content": "leak-before", "name": "keep-before"}, "before_sensitive": {"content": true},
    "after": {"content": "leak-after", "pin": 4711, "name": "keep-after", "password": "leak-unmarked",
     "subnet_ids": ["subnet-1"]}, "after_sensitive": {"content": true, "pin": true}}}],
  "output_changes": {"url": {"actions": ["create"], "before": null, "after": "leak-output-change", "after_sensitive": true}},
  "prior_state": {"values": {"root_module": {"resources": [{"address": "aws_db_instance.main",
    "values": {"content": "leak-prior"}, "sensitive_values": {"content": true}}]}}},
  "configuration": {"root_module": {
    "variables": {"pin": {"sensitive": true, "default": 4711}, "db_password": {"default": "leak-default"}, "size": {}},
    "outputs": {"admin_password": {"expression": {"constant_value": "leak-output-constant", "references": ["aws_x.kept"]}}},
    "resources": [{"address": "aws_db_instance.main", "expressions": {
      "password": {"constant_value": "leak-constant"}, "master_password": {"references": ["random_password.kept.result", "random_password.kept"]},
      "name": {"constant_value": "keep-constant"}}}]}}
 },
 "tf_resources_created": [{"address": "aws_db_instance.main", "change": {"after": {"content": "leak-created"}, "after_sensitive": {"content": true}}}],
 "tfgraph": {}, "node_list": [], "hidden": {}, "annotations": {}, "all_output": {}, "module_source_dict": {},
 "original_graphdict": {"aws_db_instance.main": [], "aws_secretsmanager_secret.db": []},
 "original_metadata": {"aws_db_instance.main": {"content": "leak-metadata", "pin": 4711, "name": "keep-metadata"}},
 "all_resource": {"/src/main.tf": [
   {"aws_db_instance": {"main": {"password": "leak-source", "master_password": "leak-prefix-${random_password.source.result}",
     "content": "${var.db_password}", "user_data": "${base64encode(\"#!/bin/sh leak-script ${aws_x.inner.name} leak-end\")}", "secret_token": "${coalesce(var.token, \"leak-inner\", aws_x.y[\"key\"].id)}"}}},
   {"aws_secretsmanager_secret": {"db": {"name": "keep-secret-name"}}}]},
 "all_module": {"/src/main.tf": [{"secrets": {"source": "./keep-source", "admin_password": "leak-argument"}}]},
 "all_variable": {"/src/main.tf": [{"api_token": {"type": "keep-type", "default": "leak-variable-default"}}, {"pin": {"sensitive": true, "default": 4711}}]},
 "all_locals": {"/src/main.tf": [{"db_secret": "leak-local", "zone": "keep-local"}]},
 "varfile_values": {"pin": 4711, "db_password": "leak-varfile", "size": "keep-varfile"}
}`

func TestDumpHasNoSecrets(t *testing.T) {
	t.Parallel()
	d, err := overlaytest.Decode([]byte(secretDump))
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromReplay(d)
	if err != nil {
		t.Fatal(err)
	}
	before := string(build.EncodeDump(st, nil))
	clean := string(build.EncodeDump(st, overlay.NewDumpRedactor(st)))
	for _, word := range strings.FieldsFunc(clean, func(r rune) bool { return strings.ContainsRune("\" \n,", r) }) {
		if strings.Contains(word, "leak") || strings.Contains(word, "4711") {
			t.Errorf("the dump has %s", word)
		}
	}
	for _, keep := range []string{
		"keep-size", "keep-output", "keep-nested", "keep-before", "keep-after", "keep-constant", "keep-metadata", "keep-secret-name",
		"./keep-source", "keep-type", "keep-local", "keep-varfile", "subnet-1", "random_password.kept.result", "aws_x.kept",
		"${random_password.source.result}", "${var.db_password}", "${aws_x.inner.name}", `aws_x.y[\"key\"].id`, "aws_secretsmanager_secret.db",
	} {
		if !strings.Contains(clean, keep) {
			t.Errorf("the dump lost %s", keep)
		}
	}
	if after := string(build.EncodeDump(st, nil)); after != before {
		t.Error("the state itself changed")
	}
	if !strings.Contains(before, "leak-after") {
		t.Error("without a redactor nothing is to be hidden")
	}
}

// What is hidden makes no difference to the graph.
func TestDumpReplaysToTheSameGraph(t *testing.T) {
	names := []string{"aws/eks-self-managed", "aws/secretsmanager-rds", "aws/bastion", "aws/wordpress", "azure/azure-vm-vmss", "gcp/gcp-us2-igm"}
	if os.Getenv("GOCASSO_ALL_DUMPS") != "" {
		cases, err := paritytest.Cases()
		if err != nil {
			t.Fatal(err)
		}
		names = nil
		for _, c := range cases {
			names = append(names, c.Name)
		}
	}
	for _, name := range names {
		c, err := overlaytest.Case(name)
		if err != nil {
			t.Fatal(err)
		}
		dump, err := c.Dump()
		if err != nil {
			t.Fatal(err)
		}
		st, err := enrich.FromReplay(dump)
		if err != nil {
			t.Fatal(err)
		}
		clean := overlay.NewDumpRedactor(st).Redact(dump)
		for profile, set := range map[string]enrich.Corrections{"compat": enrich.CompatCorrections(), "default": enrich.DefaultCorrections()} {
			export := func(d *graph.Dict) string {
				st, err := paritytest.Load(d.DeepCopy())
				if err != nil {
					t.Fatal(err)
				}
				run, err := paritytest.RunCorrected(t.Context(), st, set)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return string(run.Export)
			}
			if export(clean) != export(dump) {
				t.Errorf("%s, %s: the redacted dump gives another graph", name, profile)
			}
		}
	}
}
