# Credits

Who and what gocasso is built on. This is the one place for attribution; the licence texts and terms that have to accompany the program are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## TerraVision

gocasso is a Go port of [TerraVision](https://github.com/patrickchugh/terravision) 0.60, by Patrick Chugh and the TerraVision contributors. The idea, the pipeline and the large body of rules for each cloud are theirs. gocasso is a derivative work of TerraVision, changed and extended since December 2026.

> Copyright (C) Patrick Chugh and the TerraVision contributors
>
> Copyright (C) 2026 the gocasso contributors, for the port and the changes

TerraVision is licensed under the GNU Affero General Public License, version 3 only (AGPL-3.0-only). gocasso is distributed under the same licence; its full text is in [LICENSE](LICENSE). There is no warranty, as sections 15 and 16 of it say.

| Ported or taken from TerraVision | Where it is in gocasso |
|---|---|
| The enrichment steps, from the plan to the finished graph | `internal/enrich/` |
| The rule tables of each cloud | `internal/rules/`, `internal/icons/` |
| Graph format and validator | `internal/graph/`, `internal/validate/` |
| Annotation files and what they do | `internal/enrich/steps/annot/`, `internal/annotate/` |
| Reading of Terraform code and modules | `internal/ingest/` |
| Rules for what is drawn, in which box, with which label | `internal/scene/` |
| Design of the MCP tools, and the view inside the chat | `internal/mcpserver/` |
| The skill for AI assistants | `assets/skill/` |
| Template, styles and script of the interactive page | `internal/render/html/` |
| Recorded projects, plans and scans for tests | `testdata/` |
| 59 gallery designs and 26 patterns, with their annotations | `testdata/graphs/`, `testdata/render/annotations/` |

What gocasso does otherwise is in [DEVIATIONS.md](DEVIATIONS.md) and in the [corrections](docs/reference/corrections.md).

gocasso is an independent project. It is not affiliated with or endorsed by TerraVision, HashiCorp, the OpenTofu project, Amazon Web Services, Microsoft or Google.

## Other projects whose work is in gocasso

Their licence texts are in [section 2 of the notices](THIRD_PARTY_NOTICES.md#2-adapted-source-material), that of Diagrams in [section 1.4](THIRD_PARTY_NOTICES.md#14-mingrammerdiagrams).

| Project | What gocasso has of it | Licence |
|---|---|---|
| [PyYAML](https://github.com/yaml/pyyaml), by Kirill Simonov and Ingy döt Net | The YAML scanner and its rules for values, ported to Go | MIT |
| [python-hcl2](https://github.com/amplify-education/python-hcl2), by Amplify Education | The grammar and lexer rules for Terraform code, ported to Go | MIT |
| [Lark](https://github.com/lark-parser/lark), by Erez Shinan | The parse tables that it makes of that grammar, and the way they are run | MIT |
| [Diagrams](https://github.com/mingrammer/diagrams), by MinJae Kwon | 21 images. TerraVision's drawing layer, whose tables of types and boxes were ported, descends from it | MIT |
| [D3](https://github.com/d3/d3), by Mike Bostock | Unmodified, in every interactive page | ISC |
| [draw.io](https://github.com/jgraph/drawio), by JGraph | Names, sizes and colours of its shapes, through TerraVision; no images | Apache-2.0, with terms of its own for the shape libraries |

## Icons and fonts

| What | Owner and source |
|---|---|
| AWS Architecture Icons | Amazon Web Services, <https://aws.amazon.com/architecture/icons/> |
| Azure architecture icons | Microsoft, <https://learn.microsoft.com/en-us/azure/architecture/icons/> |
| Google Cloud icons | Google, <https://cloud.google.com/icons> |
| AWS AgentCore icons | <https://github.com/mauliksoni/aws-agentcore-icons> |
| Liberation Sans 2.1.5 | The [Liberation Fonts](https://github.com/liberationfonts/liberation-fonts) project, under the SIL Open Font License 1.1 |

The icons belong to their vendors and are not covered by gocasso's licence. [Section 1 of the notices](THIRD_PARTY_NOTICES.md#1-images-and-fonts-in-the-binary) has the terms, the changes, the images of unknown origin and the questions that are open. `gocasso icons licenses` prints it.

## Go modules

The modules that are linked into the program are listed with their versions, licences and notices in [section 4 of the notices](THIRD_PARTY_NOTICES.md#4-go-modules-linked-into-the-binary), which is generated from the build. One of them asks to be named in the documentation: portions of this software are copyright © 2010 The FreeType Project (<https://www.freetype.org>). All rights reserved.

## Artwork

The gocasso mascot and banner are in [`media/`](media/). They are based on the Go gopher, which was designed by [Renee French](https://go.dev/blog/gopher) and is licensed under the [Creative Commons Attribution 4.0](https://creativecommons.org/licenses/by/4.0/) licence.

## Thanks

To Patrick Chugh and everybody who contributed to TerraVision, for building it and for making it free software: without that, there would be nothing to port. To the authors of the projects above. And to those behind Terraform, OpenTofu, Terragrunt and Graphviz, which gocasso runs or was compared with.
