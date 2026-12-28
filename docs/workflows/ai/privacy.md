---
title: "What is sent and what is not"
description: "What leaves your machine in each of the three ways, and how to check it."
---

Read this before you use AI with code or diagrams that are confidential.

## The three ways

| Way | What gocasso sends | Who else sends what |
|---|---|---|
| [MCP server](./mcp-server.md) | Nothing. It talks to the app on your machine | The app sends its model what you write and what the tools return |
| [Skill](./skill.md) or [graph file](./graph-file.md) | Nothing | Your assistant sends its model what you give it and what it reads |
| [AI suggestions](./suggestions.md) | One prompt, to the backend that you name | The backend's terms apply to it |

Terraform, which gocasso starts for code, does use the network: it downloads providers and modules and asks your cloud. Graph files and plan files need none of it.

## MCP server

gocasso listens on no port and calls no model. What a tool returns goes to the app, and the app sends it to its model:

- the paths of the files, which can hold your user name and project names
- the graph with every resource address, from `generate_architecture_graph`, and the preview picture, which shows names, labels and the source in the footer
- warnings and error messages, which can name files and resources
- what `diagram_guide` returns, which is the same for everyone, plus whether Git and Terraform are installed

Attribute values, state and plans are not returned. With `gocasso mcp --redact strict`, the keys of `for_each` in addresses are not either: they become `key-1` and so on. An assistant that has its own tools can read your files by itself; that is the app's setting, not gocasso's. User names and passwords in a Git URL are left out of the footer.

## Skill and graph files

A graph file holds only addresses, which become the labels. If names are confidential, use neutral ones and put the real labels into an [annotation file](../../guide/shape/annotations.md) that you keep to yourself. Do not paste a state file or a plan into a chat: they can hold secrets.

## AI suggestions

With `--ai-annotate`, one prompt is sent to the backend you choose. It contains:

| Content | Changed before it is sent? |
|---|---|
| **The full name of every resource in the diagram**, with module names and `for_each` keys, and every link between them | **No.** The reply has to use the same names. With `--redact strict`, keys become `key-1` and so on |
| The start of the README in the source folder | Secrets removed |
| Comments in the Terraform code, up to 200 on resources and 100 others | Secrets removed |
| Tags: names and values, of up to 200 resources | Secrets removed |

README, comments and tags together have at most 8,000 characters. Your Terraform code, other attributes, variable values, the plan and the state are not sent.

For a graph file, only the names and links are sent: no README is read.

**With `--redact strict`, only the names and links are sent for any source**: no README, comments or tags, and no `for_each` keys. This is the only way to be sure that no secret is in the prompt. The names in the reply are translated back, so the suggestions land on the right resources.

### What is hidden

"Secrets removed" means that these are replaced by `(sensitive)`: values that Terraform marks as sensitive, wherever they appear; tags and settings with names such as `password` or `api_key`; passwords in URLs; private keys; tokens with a known form, such as GitHub's. **This cannot find a secret that nothing marks as one**, nor names, customers or hosts that you consider confidential. To be sure, use `--redact strict`, and look at the output of `--ai-preview`: its first line says which mode is in force.

### Where the prompt goes

| Backend | Destination |
|---|---|
| `ollama` | The Ollama server you set, by default on this machine. With a host elsewhere, the prompt goes there, over plain HTTP unless the address starts with `https://` |
| `restapi` | The address in `GOCASSO_RESTAPI_URL`, with your key. The terms of whoever runs it apply |
| `bedrock` | AWS Bedrock in your account, in the region you set. The default model is a `us.` inference profile, which AWS may run in any of several US regions |

Before that, a check sees whether the backend can be reached. It sends nothing about your project: a request without content to Ollama or the REST address, and `sts:GetCallerIdentity` to AWS. If the server redirects the prompt to another address, gocasso stops and tells you, rather than follow.

If the model refuses a setting, the same prompt is sent again without that setting, at most twice. The AWS SDK also repeats requests that fail for a passing reason.

## See it for yourself

Try it on a copy of [example 05](https://github.com/0xnyn/gocasso/tree/main/examples/05-plan-file-ci), with a README that has things to hide and one that nothing marks as secret. From the top folder of the repository:

```sh
mkdir -p privacy-demo
cp examples/05-plan-file-ci/infra/main.tf examples/05-plan-file-ci/infra/plan.json examples/05-plan-file-ci/infra/graph.dot privacy-demo/
```

[//]: # (file: privacy-demo/README.md)

```markdown
# Orders

The password = example-value-only
Database: postgres://app:example-value@db.example.com/orders
The launch code is tangerine-42.
```

```sh
gocasso draw --source privacy-demo --planfile privacy-demo/plan.json --graphfile privacy-demo/graph.dot \
  --ai-annotate ollama --ai-preview
```

[//]: # (output)

```text
...
Redaction: standard (secrets that are marked or can be recognised are hidden; others are sent)
Backend:  ollama
Model:    llama3
Endpoint: http://localhost:11434/api/chat
...
The password = (sensitive)
Database: postgres://app:(sensitive)@db.example.com/orders
The launch code is tangerine-42.
...
```

The password and the one in the address are hidden. The last line is sent as it is. With `--redact strict` nothing of the README is sent.

## Keep everything local

For what gocasso hides in pages and debug files, see [Secrets and redaction](../../guide/overlays/secrets.md).

- **For a prompt without any texts, add `--redact strict`.**
- **Do not pass `--ai-annotate`.** Without it gocasso asks no model. A saved `gocasso.ai.yml` is used without one.
- **For suggestions, use Ollama on this machine**, the default address. Check that `GOCASSO_OLLAMA_HOST` and `OLLAMA_HOST` do not point elsewhere: the preview shows the endpoint.
- **For assistants, the model decides.** With MCP or the skill, what stays local depends on the app and its model, not on gocasso.
- **For Terraform,** make plan files where the credentials are and draw from them: nothing is planned then.
