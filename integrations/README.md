# Integrations

How assistants find and start gocasso. Everything in `mcpb/` and `plugins/` except `plugins/gemini-extension.md` and `plugins/assets/icon.png` is generated from `template.json`: change that and run `go generate ./tools/manifestgen`. A test fails if a file is out of date.

| File | For |
|---|---|
| `mcpb/manifest.json` | The Claude Desktop bundle, with the program inside |
| `mcpb/server.json` | The entry in the MCP Registry, which points at the bundle |
| `plugins/` | One folder that is a plugin for Claude Code and for Codex, and an extension for Gemini CLI. They start the `gocasso` on PATH |

The version in these files is always `0.0.0-dev`. A release writes copies with the real one, adds the skill, and packs the bundle:

```sh
go run ./tools/manifestgen -version 1.2.3 -date 2026-12-23T00:00:00Z \
  -macos dist/gocasso-universal_darwin_all/gocasso \
  -windows dist/gocasso_windows_amd64_v1/gocasso.exe \
  -out .release/integrations
```

This makes `gocasso.mcpb`, `server.json` with its checksum, `gocasso-cloud-diagrams.zip` (the skill) and `plugins/`. Nothing is published by it.

The recipes in `ci/`, the READMEs and examples of the actions, `.pre-commit-hooks.yaml` and example 12 name a version of gocasso to install. `go generate ./tools/manifestgen` writes it: the version in `.release-please-manifest.json`, or before the first release `initial-version` in `release-please-config.json`. `release-please.yml` runs it on the pull request of a release.
