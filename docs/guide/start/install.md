---
title: "Installation"
sidebarTitle: "Install"
description: "Build gocasso, check what it needs, and remove it again."
---

You need this page once. There is no release yet, so you build the program from the source.

## Today: build it

No release has been published. You need [Go](https://go.dev/dl/) 1.21 or later, which downloads the exact version that gocasso is built with, and a copy of the repository:

```sh
git clone https://github.com/0xnyn/gocasso
cd gocasso
go build -o bin/ ./cmd/gocasso
./bin/gocasso version
```

`bin/gocasso` is the whole program, icons and fonts included. Put it in a folder of your `PATH`.

`go build -tags noicons -o bin/ ./cmd/gocasso` leaves the vendors' icons out; resources are then drawn without pictures. `gocasso icons licenses` prints the terms of the icons.

### Other layout engines

The program draws with its own layout engine. Two others can be compiled in:

| Tag | Adds | Licence of what it adds |
|---|---|---|
| `elk` | `--layout elk`: [elk-go](https://github.com/d2lang/elk-go), a port of the Eclipse Layout Kernel | EPL-2.0 |
| `graphvizwasm` | `--layout graphviz`: Graphviz 12.1.2 as WebAssembly, through [go-graphviz](https://github.com/goccy/go-graphviz) | EPL-1.0; go-graphviz itself MIT |

```sh
go build -tags elk,graphvizwasm -o bin/ ./cmd/gocasso
```

Such a program combines code under the EPL with gocasso's, which is under the AGPL-3.0. The default build has no code under the EPL. [THIRD_PARTY_NOTICES.md](https://github.com/0xnyn/gocasso/blob/main/THIRD_PARTY_NOTICES.md), section 4.3, lists what the tags add. `--layout dot` needs no tag: it runs the Graphviz that is installed.

## After the first release

**None of these works yet.** This is what the first release brings:

| Channel | Command | From |
|---|---|---|
| Homebrew | `brew install --cask 0xnyn/tap/gocasso` | First pre-release |
| Script, checksum-verified | `curl -fsSL https://raw.githubusercontent.com/0xnyn/gocasso/main/install.sh \| sh` | First stable release; before, set `GOCASSO_VERSION` |
| Go | `go install github.com/0xnyn/gocasso/cmd/gocasso@latest` | First pre-release |
| Container, for plan and graph files | `ghcr.io/0xnyn/gocasso:<version>` | First pre-release; `latest` with the first stable one |
| Container with Terraform or OpenTofu, and Git | `ghcr.io/0xnyn/gocasso:<version>-terraform` or `-tofu` | The same |
| Archives, deb, rpm, apk | GitHub Releases | First pre-release |
| Claude Desktop | `gocasso.mcpb` from GitHub Releases | First pre-release |
| Scoop | From the bucket `0xnyn/scoop-bucket` | First stable release |
| winget | Not available | Not decided |

The containers run as a user without rights of its own. For files that it can write to a folder of yours, run it as yourself:

```sh
docker run --rm --user "$(id -u):$(id -g)" --volume "$PWD:/work" \
  ghcr.io/0xnyn/gocasso:<version> draw --source . --planfile plan.json --graphfile graph.dot
```

## What else you need

| For | Program |
|---|---|
| Graph files, `tfdata.json`, plan files | Nothing |
| Terraform code | Terraform 1.4 or later, or OpenTofu |
| Terragrunt code | Also Terragrunt 0.50 or later |
| Sources and modules in Git repositories | Git |
| `html --security` | Checkov or Trivy |
| `--layout dot` | Graphviz |

No cloud account is needed: AWS, Google Cloud and Azure code can be [planned with placeholder credentials](../inputs/mockcreds.md), unless it looks up existing resources. For Azure, gocasso answers the provider's sign-in itself, on 127.0.0.1 and only while it plans; a firewall that blocks connections within the machine stops that. The azurerm provider that `init` downloads takes 220 to 430 MB on disk, depending on its version.

`gocasso doctor` shows what is there and what gocasso would use:

```sh
gocasso doctor
```

It exits with 1 only if something is wrong, such as an engine that you asked for and that is missing. A missing optional program is no error.

`gocasso version` has the version, and `gocasso version --json` has the version, the build tags and the layout engines for scripts.

## Shell completion

```sh
gocasso completion zsh > "${fpath[1]}/_gocasso"
gocasso completion bash > /etc/bash_completion.d/gocasso
gocasso completion fish > ~/.config/fish/completions/gocasso.fish
```

`gocasso completion powershell` prints the script for PowerShell. `--no-descriptions` leaves the descriptions out of a completion script.

## Systems

gocasso is developed and tested by hand on macOS. Its tests also pass on Linux for arm64. It compiles for Linux on amd64 and for Windows, but has not been tried there. On Windows, planning Terraform code needs the right to make symbolic links.

## Remove it

Delete the program and its cache: `~/Library/Caches/gocasso` on macOS, `~/.cache/gocasso` on Linux, `%LocalAppData%\gocasso` on Windows.

## Next

- [Your first diagram](./first-diagram.md)
- [Which input do I have?](../inputs/index.md)
- [Troubleshooting](../help/troubleshooting.md)
- [Install in runners and containers](../../workflows/ci/runners.md)
