---
title: "A Terraform folder"
description: "Draw the code of a root module; gocasso plans it in a private copy."
---

Use this when you have the `.tf` files and Terraform 1.4 or later (or [OpenTofu](./opentofu.md)). `--source` is the current folder if it is not given.

```sh
gocasso draw --source ./infra
```

This writes `architecture-aws.png`, or `-azure` or `-gcp`. The result of [example 02](../../examples/02-terraform-aws.md):

![A web shop on AWS](../../img/examples/02.png)

Variables, the workspace and the engine are on [their own page](./variables.md). Without cloud access, see [without credentials](./mockcreds.md).

## Your files are not changed

The engine runs in a private copy of the folder, and the backend is replaced by an empty local one there, so your state is not read. [How it works](../start/how-it-works.md#your-files-are-not-changed) has the details, and `--in-place` is [for code that is too large to copy](./variables.md#running-in-place).

## Modules

For each `module` block, the first of these that is there:

1. The folder, if `source` starts with a dot.
2. `~/.terraform/modules/<name>`.
3. What `terraform init` has downloaded, by `modules.json`: that of gocasso's own run, else that in the user's `.terraform`. It is copied into the cache.
4. The cache.
5. The network: git, a registry or an archive.

What an address is, its form says, as in Terraform (KW-211). The first that fits counts:

| Form | Is |
|---|---|
| `git::` and any address | Git. `s3::`, `gcs::`, `https::` only with an archive; other prefixes are an error |
| `http://`, `https://` ending in `.zip`, `.tar.gz`, `.tgz` and the like | An archive |
| `http://`, `https://`, `ssh://`, `git://`, `file://` | Git, on any host. Other protocols are an error |
| `user@host:path` | Git over SSH |
| `github.com/`, `gitlab.com/`, `bitbucket.org/` | Git over HTTPS |
| `namespace/name/provider`, or with a host before it that has a dot or a port | A registry. Namespace and name have letters, digits, `-` and `_`, the provider small letters and digits |
| Anything else | An error that says what to write. Nobody is asked |

`//folder` and `?ref=` are taken off first. For `--source`, an address without a host is a folder that is missing, not a module of the public registry.

The cache has one folder per source, version and call, `<source>@<version>;<call>;`. A fixed version, a tag like `v1.2.3` and a commit are kept. Anything else, such as a branch or `~> 5.0`, is fetched again after a day; if that fails, the old one is used, with a warning. With `--correction KW-73=off` a download is never refreshed, and the cache folder has no version in its name.

Git runs with the user's own access. For private registries, `TF_TOKEN_<host>` is used, with dots and dashes as underscores; it is only sent to that host over https. Archives may have 10,000 entries and 1 GiB, and nothing that leads out of their folder. `.tar.xz` needs the `xz` program.

## What is read besides the plan

gocasso takes the resources from the plan. It reads the source as well, for what a plan does not carry: the expressions behind the values, the module calls, variables and locals, and the comments.

| File in a source or module folder | Use |
|---|---|
| `*.tf`, in any case; `*.tf.json`, `*.tofu` and `*.tofu.json` | Blocks `module`, `output`, `variable`, `locals`, `resource`, `data`, `provider`; comments |
| `*auto.tfvars`, and names with `terraform.tfvars` in them | Values of variables |
| `terravision.yml`, `gocasso.yml` | Annotations. Only in the source folder itself |
| `gocasso.ai.yml`, or else `terravision.ai.yml`, here or in the working directory | Annotations by an AI. Not in modules either |

Override files override, as in Terraform. With OpenTofu, `x.tofu` is read in place of `x.tf`. Subfolders that no module call names are not read. With `--correction KW-190=off` only `.tf` files are read, and override files are files like any other.

## What can go wrong

- A file that the source reader cannot parse is [skipped with a warning](../help/troubleshooting.md#files-that-are-skipped).
- A plan needs values for all variables: see [Required variable(s) with no value](../help/troubleshooting.md#required-variables-with-no-value).
- A reusable module by itself often creates nothing: draw a folder that uses it.

## Next

- [Variables, workspaces and engine](./variables.md)
- [How much to show](../shape/detail.md)
- [Annotations](../shape/annotations.md)
- [Modules, count and for_each](../../examples/07-modules-count-foreach.md), and projects on [Google Cloud](../../examples/03-terraform-gcp.md) and [Azure](../../examples/04-terraform-azure.md)
