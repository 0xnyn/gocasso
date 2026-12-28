---
title: "Install in runners and containers"
sidebarTitle: "Install in runners"
description: "Pin a version, choose an image, verify the download, and run without a network."
---

Use this when your CI system has no gocasso action. Pin a version: a job that installs whatever is newest can draw a different picture from one day to the next.

<Note>

gocasso has no release yet, so none of these commands works today. See [Install](../../guide/start/install.md).

</Note>

## Install a program

The script downloads a release, checks it and puts it in `~/.local/bin`, on Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/0xnyn/gocasso/main/install.sh | GOCASSO_VERSION=0.1.0-alpha.1 sh
```

[//]: # (from: install.sh; its header lists the variables)

| Variable | Meaning |
|---|---|
| `GOCASSO_VERSION` | Version to install. Without it, the latest stable release |
| `GOCASSO_INSTALL_DIR` | Where to put the program, `~/.local/bin` if not set |
| `GOCASSO_VERIFY` | `checksum` skips the signature check even when cosign is installed |
| `GOCASSO_DOWNLOAD_BASE` | Where releases are downloaded from, for a mirror |

`go install github.com/0xnyn/gocasso/cmd/gocasso@v0.1.0-alpha.1` builds it with Go, and needs access to the Go modules. On GitHub, use the [setup action](./github-actions.md#your-own-steps).

## What is verified

- The archive must match the release's `checksums.txt`. If it does not, nothing is installed.
- If `cosign` is installed, `checksums.txt` must also carry a signature made by the release workflow of this repository. Without cosign the script says that it checked the checksum only.

To verify a download yourself:

[//]: # (from: the release footer in .goreleaser.yaml)

```sh
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/0xnyn/gocasso/.github/workflows/release.yml@refs/tags/v0.1.0-alpha.1 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing checksums.txt
```

`gh attestation verify` with `--repo 0xnyn/gocasso` checks the build provenance of a file.

## Container images

| Image | Has | Use |
|---|---|---|
| `ghcr.io/0xnyn/gocasso:0.1.0-alpha.1` | gocasso only, no shell | `docker run`, for plan files and `.tvg.json` |
| `...:0.1.0-alpha.1-terraform`, `...:0.1.0-alpha.1-tofu` | One pinned engine, Git, a shell | As the image of a CI job, and for folders |

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" ghcr.io/0xnyn/gocasso:0.1.0-alpha.1 \
  draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot --outfile architecture.svg --format svg
```

`--user` lets the container write to your folder. What differs between systems:

| System | |
|---|---|
| GitLab | `entrypoint: [""]`; needs an image with a shell, so `-terraform` or `-tofu` also for plan files |
| Jenkins | `args '--entrypoint='`, because it starts containers with `cat`; set `HOME` |
| CircleCI | `shell: /bin/sh -eo pipefail`, as there is no bash |
| Azure Pipelines | `docker run` in a step; a `container:` job needs bash and glibc |
| Bitbucket | `run-as-user: 0`, to write to the clone |

What is inside, from the Dockerfiles:

- **Slim**: a distroless base, the program and its licences. It runs as a user without rights of its own.
- **`-terraform` and `-tofu`**: Alpine with Terraform 1.17.3 or OpenTofu 1.13.14, Git, an SSH client and a shell, also as a user without rights. The engine's download is verified against the vendor's signature when the image is built.
- **Neither** has Terragrunt or Graphviz, so Terragrunt code and `--layout dot` need an image of your own.
- Neither has system fonts, so characters that the built-in font lacks are drawn as boxes.

Pin an image by its digest if your policy asks for it. The release signs the images with cosign, and the tag `latest` exists from the first stable release on.

## Runners without a network

The icons and the font are inside the program, and drawing from graph files or plan files needs no network, unless the code calls modules that are not on disk. To get there:

- Copy the archive, `checksums.txt` and its signature from a machine that has a network and verify them there, or mirror the releases and set `GOCASSO_DOWNLOAD_BASE`, or `download-base` in the setup action.
- Mirror the image into your registry.
- Planning from a folder needs the providers and modules: use a mirror or `TF_PLUGIN_CACHE_DIR`, or hand over plan files instead.
- `--ai-annotate` calls a model service, so leave it out on such a runner.

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [Install on your machine](../../guide/start/install.md)
