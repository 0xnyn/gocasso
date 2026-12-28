---
title: "Secrets and redaction"
description: "What is hidden in pages, debug files and prompts, what is not, and the mode that guarantees it."
---

Read this before you publish a page, share a debug file or send a prompt to a model.

There are two modes. `--redact` chooses, for `draw`, `html`, `graph` and `explain`:

| Mode | Hides | Can you rely on it? |
|---|---|---|
| `standard`, the default | What Terraform marks as sensitive, and what looks like a secret | For what is marked, yes. For the rest it is a good guess, not a promise |
| `strict` | Every text of the plan and the code, except for names in the code and a short list of kinds of values | Yes: what is not on [the list](#what-strict-mode-shows) is not shown |

```sh
example=examples/08-interactive-html-overlays
gocasso html --source $example/infra \
  --planfile $example/infra/plan.json --graphfile $example/infra/graph.dot \
  --outfile page.html --redact strict
```

## Always hidden

Values that Terraform marks are replaced with `(sensitive)` in both modes, in plan values, attributes, deployed values and findings alike: `after_sensitive`, `sensitive_values`, `sensitive_attributes`, sensitive variables and outputs. In enriched attributes, whose shape differs, one marked part hides the whole attribute.

Copies of these values are hidden too, anywhere, also in JSON, base64 and gzip. From six characters on; shorter ones only if they are the whole value.

## Strict mode

Use it for a page or a file that leaves your team, and for prompts about confidential systems.

### What strict mode shows

| Shown | Examples |
|---|---|
| Names in the code: types, resources, modules, variables, outputs, attributes | `aws_db_instance.main`, `module.network`, `var.region` |
| Numbers, `true`, `false`, and what is only known after apply | `5432` |
| Region, zone, location | `eu-west-1a`, `West Europe` |
| Address ranges | `10.0.0.0/16` |
| Sizes and SKUs | `t3.micro`, `Standard_D2s_v3` |
| Engine and version | `postgres`, `16.3` |
| Ports and protocols | `443`, `tcp` |
| References to resources and variables, also in place of an ID or ARN of a resource in the plan | `${aws_vpc.main.id}` |
| Your annotations: title, labels, flows | |

A value has to be in an attribute for that kind, such as `instance_type`, **and** have the form of that kind. So a password in `region` is hidden, and so is a region in `description`.

### What strict mode hides

Everything else: names that resources get in the cloud, tags with their keys, descriptions, start-up scripts, container definitions, policies, environments, URLs, email addresses, the README and comments.

The keys of `for_each` become `key-1`, `key-2` and so on, in addresses and in labels. The same key has the same number in all outputs, as long as the set of keys stays the same. `gocasso explain 'aws_s3_bucket.store["key-1"]'` finds the resource, in both modes. A name that gocasso makes from a value, as for a box of an unusual zone, becomes `name-1`.

### What it costs

- The page has few attributes to read, and labels are made of type and name only, also with `--use-resource-names`.
- A model gets names and links, no README, comments or tags, so its suggestions are vaguer.
- `tfdata.json` has names and links. It can be drawn again, but the diagram can differ in what depends on values.
- `--drift` compares only the values that are shown and lists the others as not compared.
- Of costs only the amounts for each resource are left, and of findings the ID, the severity and the link.

### Where it does not reach

- **Your own words**: annotations, `--title`, the names of units of a stack, and the path of the source in the footer.
- **Names in the code.** If the name of a resource, module or variable is confidential, change it.
- **Numbers.** A PIN that is a number and not marked is shown.
- **`tfdata.json` has the paths of files** on your machine.
- **Messages in the terminal** have placeholders for keys, but can quote a value, as in an error from Terraform.

### Choosing it for good

| Where | How |
|---|---|
| For one run | `--redact strict` |
| For a project | `redact: strict` in the `gocasso.yml` of the [source folder](../../reference/configuration.md) |
| For all runs | `GOCASSO_REDACT=strict` |
| For an [MCP server](../../workflows/ai/mcp-server.md) | `gocasso mcp --redact strict`; an assistant cannot turn it off |

The flag wins over the variable, and that over the file. A draw.io file remembers the mode for `--update`.

## Standard mode

Besides what is marked, this is recognised:

1. **Attributes with telling names**: password, secret, token, API, access and private keys, credentials, connection strings, kubeconfig and similar, with all that is in them. The same for `{name: DB_PASSWORD, value: ...}`. Kept are `true` and `false`, empty values, references, ARNs, and names such as `password_policy` or `token_ttl`.
2. **Start-up scripts as a whole**: `user_data`, `custom_data`, `startup-script` and similar. They are not decoded.
3. **Settings inside any text**: `PASSWORD=x`, `password: x`, `password => "x"`, `"token": "x"`, `connection_string = x`, `PGPASSWORD=x`, `Pwd=x;`, also with escaped quotes, over several lines of YAML, or without an end.
4. **Options of programs**: `--password x`, `["--password", "x"]`, `--token=x`, `curl -u name:x`, and `-p x` for `mysql`, `mariadb`, `mongo`, `sshpass` and `docker login`.
5. **Headers, markup and addresses**: `Authorization: x`, `Bearer x`, `<password>x</password>`, `<add key="Password" value="x"/>`, `postgres://app:x@db`.
6. **Things with a form of their own**: private keys, and tokens of GitHub, GitLab, Slack and JWT.
7. **All of these in other encodings**: base64 and gzip, also in lines or behind a path, URL encoding and HTML entities, up to eight layers deep. What is deeper or unpacks to more than 4 MB is hidden without a look.
8. **Copies** of what was found, elsewhere. As a name is a weaker sign than a mark, some are left out: common words, words of letters alone below eight, short numbers, regions, versions and address ranges, and what an attribute such as `secret_id` or `token_url` only refers to.

A secret is also hidden where it is a key, such as that of a tag or in a nested map; several in one map become `(sensitive)`, `(sensitive 2)` and so on. Keys that are only names, such as `password`, stay, and so do keys that merely contain a common word.

### What it cannot promise

**A secret that nothing marks, and whose name and form say nothing, stays visible.** Such as:

- a sentence like "the launch code is tangerine-42", or a tag `note = "tangerine-42"`
- `-p x` for a program that is not named above: mostly it is a port, a path or a profile
- a secret as a key of `for_each`, which is part of the address and shown with it (Terraform itself refuses keys that are marked)
- an encoding that is not in the list, such as hexadecimal, or a text that is encrypted
- a password with `;name=` in it in a text without quotes: that is read as the next setting

And a weak secret such as `password` hides that word wherever it occurs in a value.

If one of these would hurt, use [strict mode](#strict-mode).

## Turning it off

`--show-sensitive` turns all hiding on the page off, decodes `user_data`, puts a red notice on the page and makes the file readable by its owner only. With `--redact strict` it is refused.

Pictures have names, labels, address ranges and arrows. The interactive page has attributes. **`plan.json` has everything in clear**, whatever the mode. In standard mode, look at a page before you share it.

## Debug files

`--debug` writes `tfdata.json`. In standard mode, secrets in it are hidden as described above, and what a replay needs stays, so it gives the same graph. Do not share it without a look inside all the same, or write it with `--redact strict`. The file is only readable by its owner (mode 0600). `--debug-unredacted` leaves **all values in clear, passwords and keys included**; with `--redact strict` it is refused.

## Next

- [The interactive page](../output/html.md)
- [What leaves your machine with AI](../../workflows/ai/privacy.md)
