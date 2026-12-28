# Set up gocasso

Installs a release of gocasso in a GitHub Actions job, on Linux, macOS and Windows.

> gocasso has no release yet. This action works from the first one on.

```yaml
- uses: 0xnyn/gocasso/integrations/setup-action@<commit SHA>
  with:
    version: 0.1.0-alpha.1
- run: gocasso draw --source architecture.tvg.json --outfile architecture.svg
```

| Input | Default | |
|---|---|---|
| `version` | required | A full version. There is no `latest` |
| `verify` | `auto` | `auto`: checksum, and signature if cosign is installed. `signature`: fail without cosign. `checksum`: checksum only |
| `cache` | `true` | Keep the archive in the Actions cache |
| `download-base` | GitHub Releases | For a mirror |

Outputs: `version`, `path`.

It needs no permissions and no token. To check the signature too, install cosign first:

```yaml
- uses: sigstore/cosign-installer@881c63bd87e38389154debd8331404ce7ca8a3ab # v4.1.4
```

Only the archive is cached. The checksums are downloaded in each run and the cached archive is checked against them, so a changed cache is not used.
