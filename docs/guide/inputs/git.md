---
title: "A Git repository"
description: "Draw code straight from a repository, on any host."
---

Use this when the code is in a repository that you have not cloned. gocasso clones it with your own `git` and its access, and plans it.

```sh
gocasso draw --source 'https://github.com/org/repo//folder?ref=v1.2'
```

## Addresses

These are told apart by their form, as Terraform does it, and work the same for `--source` and for the `source` of a module:

| Address | |
|---|---|
| `https://git.company.dev/team/infra`, `http://`, `ssh://git@host/path`, `git://`, `file:///srv/git/infra.git` | A Git repository on any host |
| `git@git.company.dev:team/infra.git` | The same, over SSH |
| `git::https://host/path`, `git::ssh://git@host/path`, `git::file:///srv/git/infra.git` | The same, said explicitly. Needed if the address ends like an archive, in `.zip` or `.tar.gz` |
| `github.com/org/repo`, also `gitlab.com` and `bitbucket.org` | A repository there |
| `/srv/git/infra.git`, `../infra.git` | A bare repository on this machine, for `--source` |
| `https://host/modules.zip` | An archive |
| `registry.company.dev/team/vpc/aws` | A module of a private registry. Without the host, for modules only, one of the public registry |

`//folder` and `?ref=v1.2`, a branch, a tag or a commit, can follow each of the Git forms:

```sh
gocasso draw --source 'https://git.company.dev/team/infra//environments/prod?ref=v1.2'
gocasso draw --source 'git::ssh://git@git.company.dev/team/infra.git//environments/prod'
```

gocasso runs your `git`, with your access. No path and no URL is ever sent to the public registry; what has none of these forms is an error.

Private registries of modules use `TF_TOKEN_<host>`; see [modules](./terraform-folder.md#modules).

## What can go wrong

- Private repositories: check that `git clone` works with the same address.
- A plan runs the providers and programs that the code names, with your rights: for code that you do not trust, use [plan files](./plan-file.md).
- A branch or `~>` version is fetched again only after a day. `--upgrade`, or deleting the cache folder that `gocasso doctor` names, gets newer ones.

## Next

- [Plan files](./plan-file.md)
- [Variables, workspaces and engine](./variables.md)
