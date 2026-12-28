# Security policy

No version of gocasso has been released yet.

## Reporting a vulnerability

Report privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability**. Do not open a public issue.

Include the version (`gocasso version`), what an attacker could do, and steps to reproduce. Remove credentials, account IDs and other real data from plans and debug files first.

We will acknowledge the report, agree a disclosure date with you, and credit you in the advisory unless you prefer otherwise.

## Supported versions

Before 1.0, only the latest release gets security fixes.

## What to know when using gocasso

- **Terraform code is run.** For a folder or Git address, gocasso runs `init` and `plan` of Terraform, OpenTofu or Terragrunt. That downloads and runs the providers and external programs that the code names, with your credentials. Nothing is applied. Do not point gocasso at code you would not run yourself: make the plan in a sandbox, and draw that file.
- **Plan files and state files contain secrets in clear.** Treat them like credentials. The `tfdata.json` that `--debug` writes has those hidden that can be recognised, and with `--debug-unredacted` none. Interactive pages hide what is recognised as a secret, which cannot be complete: look before you share one, or use `--redact strict`, which shows no texts from the plan or the code but names and a few kinds of values.
- **Diagrams name things**: resources, networks, and the source they were made from.
- **AI suggestions are off** unless you ask for them. They then send the names of all resources, and parts of the README, comments and tags, to the service you choose; see [AI suggestions](https://gocasso.mintlify.site/workflows/ai/suggestions).
- **The MCP server** acts on what a model asks for. What it can read, write and start is in [MCP server](https://gocasso.mintlify.site/workflows/ai/mcp-server#security).

## How releases are protected

Each release will have a `checksums.txt` signed by the release workflow, and build provenance for every file listed in it and for every image. [Verify a release](#verify-a-release) has the commands to check them. The only stored credentials are the key of an app that can write to the Homebrew tap and the Scoop bucket and nothing else, and an optional token for winget. Only the release job can read them, after approval; third-party actions are pinned by commit, base images by digest, and the Terraform and OpenTofu in the images are checked against the vendors' signing keys.

## Verify a release

```sh
gh release download v<version> --repo 0xnyn/gocasso

# 1. The checksums were signed by the release workflow of this repository, for this tag
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/0xnyn/gocasso/.github/workflows/release.yml@refs/tags/v<version> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com

# 2. The files have these checksums
sha256sum --check --ignore-missing checksums.txt      # macOS: shasum -a 256 --check --ignore-missing

# 3. Where they were built, from which commit
gh attestation verify gocasso_<version>_linux_amd64.tar.gz --repo 0xnyn/gocasso
gh attestation verify oci://ghcr.io/0xnyn/gocasso:<version> --repo 0xnyn/gocasso

# Images are signed as well
cosign verify ghcr.io/0xnyn/gocasso:<version> \
  --certificate-identity https://github.com/0xnyn/gocasso/.github/workflows/release.yml@refs/tags/v<version> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

`install.sh` does 2 always and 1 if cosign is installed.
