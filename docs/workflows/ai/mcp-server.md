---
title: "MCP server"
sidebarTitle: "Set up the MCP server"
description: "Configure your app to draw through gocasso, with flags, limits and troubleshooting."
---

`gocasso mcp` lets AI assistants draw architecture diagrams through the [Model Context Protocol](https://modelcontextprotocol.io). It is part of the one gocasso program. Drawing from a description needs nothing else; drawing from Terraform code also needs Terraform or OpenTofu.

[Use gocasso with AI assistants](./assistants.md) shows what to ask for.

You need an app that speaks MCP and can start a program on your computer. A chat in a web browser cannot start a program on your computer, so it cannot use gocasso.

## Get the program

[Install gocasso](../../guide/start/install.md). There is no release yet, so you build it from the source, and then find where it is:

```sh
which gocasso
```

Use that full path in the configuration wherever an app does not know your terminal's `PATH`. To draw Terraform code, install Terraform or OpenTofu as well.

## Set up your app

The app starts the server as a program of its own and talks to it on standard input and output. It listens on no port. Every app needs the same two things:

| | |
|---|---|
| Command | `gocasso`, or its full path (`which gocasso`) |
| Arguments | `mcp`, and `--output-dir <folder>` for where diagrams go |

The configuration formats below are those that each app documented in December 2026. The server has passed protocol tests; it has not yet been tried inside these apps, so tell us if one of them does not work.

<Tabs>
<Tab title="Claude Code">

**Claude Code**

```sh
claude mcp add gocasso -- gocasso mcp --output-dir ./diagrams
```

This adds the server for you, in this project. `--scope user` before the name adds it for all your projects, and `--scope project` writes a `.mcp.json` file that you can commit. `claude mcp list` shows whether it connects. ([Claude Code's documentation](https://code.claude.com/docs/en/mcp))

</Tab>
<Tab title="Claude Desktop">

**Claude Desktop**: open Settings > Developer > Edit Config, add this and restart the app. Use full paths, because the app does not know your terminal's PATH.

```json
{
  "mcpServers": {
    "gocasso": {
      "command": "/opt/homebrew/bin/gocasso",
      "args": ["mcp", "--output-dir", "/Users/you/Documents/gocasso"]
    }
  }
}
```

The file is `~/Library/Application Support/Claude/claude_desktop_config.json` on macOS and `%APPDATA%\Claude\claude_desktop_config.json` on Windows. Logs are in `~/Library/Logs/Claude` and `%APPDATA%\Claude\logs`. ([The MCP project's guide](https://modelcontextprotocol.io/docs/develop/connect-local-servers))

From the first release there will also be a bundle, `gocasso.mcpb`, which you open with a double click and which has the program inside. You can then also drag it into the window, or choose it under Settings > Extensions > Advanced settings > Install Extension. It asks for the diagram folder. The bundle is for macOS and Windows. ([Claude's documentation of bundles](https://claude.com/docs/connectors/building/mcpb))

</Tab>
<Tab title="VS Code">

**VS Code** (GitHub Copilot), in `.vscode/mcp.json`:

```json
{
  "servers": {
    "gocasso": {
      "type": "stdio",
      "command": "gocasso",
      "args": ["mcp", "--output-dir", "${workspaceFolder}/diagrams"]
    }
  }
}
```

VS Code calls this format deprecated and says that it goes away in February 2027. Its newer format is a `.mcp.json` file in the root of the workspace, or `~/.copilot/mcp-config.json` for all workspaces:

```json
{
  "mcpServers": {
    "gocasso": {
      "type": "stdio",
      "command": "gocasso",
      "args": ["mcp", "--output-dir", "./diagrams"],
      "tools": ["*"]
    }
  }
}
```

Accept the trust request when VS Code asks. **MCP: List Servers** in the command palette shows the server. ([VS Code's reference](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration))

</Tab>
<Tab title="Cursor">

**Cursor**, in `~/.cursor/mcp.json`: as for Claude Desktop.

```json
{
  "mcpServers": {
    "gocasso": {
      "type": "stdio",
      "command": "/opt/homebrew/bin/gocasso",
      "args": ["mcp", "--output-dir", "/Users/you/Documents/gocasso"]
    }
  }
}
```

For one project, use `.cursor/mcp.json` in it, and `${workspaceFolder}/diagrams` as the folder. Cursor's logs are in the Output panel under **MCP Logs**. ([Cursor's documentation](https://cursor.com/docs/mcp))

</Tab>
<Tab title="Codex CLI">

**Codex CLI**, in `~/.codex/config.toml`:

```toml
[mcp_servers.gocasso]
command = "gocasso"
args = ["mcp", "--output-dir", "./diagrams"]
```

Codex ends a tool call after 60 seconds unless you say otherwise, and a plan of Terraform code can take longer. Add `tool_timeout_sec = 1200` to the table. `codex mcp add gocasso -- gocasso mcp --output-dir ./diagrams` writes the entry for you. ([Codex's documentation](https://learn.chatgpt.com/docs/extend/mcp))

</Tab>
<Tab title="Gemini CLI">

In `~/.gemini/settings.json`, or `.gemini/settings.json` in a project:

```json
{
  "mcpServers": {
    "gocasso": {
      "command": "gocasso",
      "args": ["mcp", "--output-dir", "./diagrams"]
    }
  }
}
```

`timeout`, in milliseconds, changes how long a call may take; it is 10 minutes if not set. ([Gemini CLI's documentation](https://geminicli.com/docs/tools/mcp-server/))

</Tab>
<Tab title="Goose">

**Goose Desktop**: add an extension of type Standard IO with the command `gocasso mcp --output-dir /path/for/diagrams`.

For the command line, in `~/.config/goose/config.yaml`:

```yaml
extensions:
  gocasso:
    name: gocasso
    cmd: gocasso
    args: [mcp, --output-dir, /path/for/diagrams]
    enabled: true
    type: stdio
    timeout: 1200
```

([Goose's documentation](https://goose-docs.ai/docs/getting-started/using-extensions))

</Tab>
</Tabs>

Other apps that speak MCP over stdio work the same way; their documentation says where the configuration goes.

There are also [plugin files](https://github.com/0xnyn/gocasso/tree/main/integrations) for Claude Code, Codex and Gemini CLI. They are not published yet. They add the server and the [skill](./skill.md) together.

## Flags and where files go

| Flag | Meaning |
|---|---|
| `--output-dir <folder>` | Where diagrams are written. It is made if it does not exist |
| `--transport` | How to talk to the app. Only `stdio`, which is the default |

`--transport` has one value, `stdio`, which is the default. Without `--output-dir`, diagrams go to the folder in which the app starts the server. Two cases are different, as nothing useful could be written there: an app that starts programs in the root folder `/`, and an `--output-dir` that is empty or a setting the app did not fill in (`${...}`). Then the folder is `Documents/gocasso` in your home folder. With a folder of your own, nothing is written anywhere else.

Apart from diagrams, gocasso keeps a small list of the files that it wrote in your cache folder (`gocasso/mcp`). A relative `--output-dir`, and relative paths of code, plans and other input in requests, start from the folder in which the app started the server. `diagram_file` and `open_diagram_file` take the path of a diagram: a relative one, such as `orders.svg`, starts from the output folder, and a full one must be in it. Both refuse files that gocasso did not write, and links.

A line on standard input that is not JSON gets the JSON-RPC error -32700, and one that is no JSON-RPC message -32600. The server goes on after both.

## Check that it works

Restart the app, then ask:

> Use gocasso render_graph to draw aws_alb.web connected to aws_lambda_function.api, titled Orders.

Allow the tool. You should get the paths of a PNG, an SVG, a draw.io file and a `.tvg.json` graph in your output folder, and see the picture or be offered to open it. Asked which gocasso tools it has, the assistant names [the tools](./tools.md).

To check the server without an app, run the script of [example 11](https://github.com/0xnyn/gocasso/tree/main/examples/11-mcp-assistant) from the top folder of the repository, with `gocasso` on your `PATH`:

```sh
folder=$(mktemp -d)
python3 examples/11-mcp-assistant/session.py "$folder"
```

```text
initialize: gocasso
...
render_graph:
  7 nodes, 7 edges
...
```

## Environment

The server reads the variables of the process that starts it, so set them in the app's configuration (`env`), not only in your terminal. Terraform that it starts gets them too, including your cloud credentials. These matter most here; [all variables](../../reference/environment.md) are in the reference.

| Variable | Meaning |
|---|---|
| `GOCASSO_TIMEOUT_MINUTES` | Longest time for one request; 20 if not set, 0 for no limit |
| `GOCASSO_MAX_NODES`, `GOCASSO_MAX_EDGES` | Most nodes and links in a graph; 10000 and 100000 |
| `GOCASSO_MAX_DEPTH`, `GOCASSO_MAX_ADDRESS` | Most containers inside each other, and longest address in bytes; 100 and 2048 |
| `GOCASSO_MAX_INPUT_MB` | Largest input file, in MB; 256 |
| `GOCASSO_ENGINE` | `terraform` or `tofu`, as `--engine` |
| `GOCASSO_COMPAT`, `GOCASSO_CORRECTIONS` | As `--compat` and `--correction` |
| `GOCASSO_REDACT` | `strict` hides all values of Terraform code but a few kinds, for every request, as `gocasso mcp --redact strict` does; see [below](#strict-redaction) |
| `SOURCE_DATE_EPOCH` | Time in the footer, in seconds since 1970 |

## Strict redaction

What a tool returns goes to the app's model. Started with `gocasso mcp --redact strict`, the server shows it and writes into its files only names from the code, sizes, places, address ranges, ports and versions, and `key-1` in place of a `for_each` key. A request can ask for this with `redact`, but cannot turn it off. [What strict mode shows](../../guide/overlays/secrets.md#what-strict-mode-shows) has the list. It is about Terraform code, plans and recorded runs; a graph that the assistant writes itself is drawn as it is.

## Limits

- Two diagrams are drawn at a time; more requests wait.
- A request ends after 20 minutes. `GOCASSO_TIMEOUT_MINUTES` in the server's environment changes that; 0 is no limit.
- A graph may have 10,000 nodes, 100,000 links, 100 containers inside each other and addresses of 2,048 bytes, and a file 256 MB. `GOCASSO_MAX_NODES`, `GOCASSO_MAX_EDGES`, `GOCASSO_MAX_DEPTH`, `GOCASSO_MAX_ADDRESS` and `GOCASSO_MAX_INPUT_MB` in the server's environment change that. What is over a limit is refused with a message that names the variable.
- Requests can be cancelled, which also stops Terraform. Apps that ask for progress get it.

## Security

The arguments of a tool come from a model, which may have read text by strangers.

- **Terraform runs.** For a folder or URL, `terraform init` downloads providers and modules, and `terraform plan` runs them with your credentials. Point the assistant only at code you trust. Nothing is ever applied. With `planfile` and `graphfile` nothing runs.
- **Reading.** `source` and the other file arguments can name any file that you can read, as on the command line. What is not a graph, a plan or Terraform code gives an error.
- **Writing** happens only in the output folder. Of a path in `outfile` only the last part is used. Links are not followed.
- **`diagram_file` and `open_diagram_file`** accept only files that gocasso wrote, or drew from, in this output folder. The list is kept in your cache folder (`gocasso/mcp`), out of reach of the project you work in. Deleting it does no harm; older diagrams then cannot be opened from the chat.
- **Between requests nothing is shared**: no title, size or annotation of one diagram can appear in another.
- **Secrets** in Terraform attributes are hidden in the interactive page as far as they can be recognised. The other diagrams show names and connections. User names and passwords in a Git URL are left out of the footer.
- gocasso sends nothing anywhere by itself. The app sends the results, including the preview image, to its model. See [what is sent](./privacy.md).

## The diagram in the chat

Apps that support MCP Apps show the diagram in the conversation. See [the view inside the chat](./view.md).

## Troubleshooting

**The server is not listed, or has no tools.** Restart the app completely; most read the configuration only at start. Check the file for a JSON error. Then read the app's MCP log.

**The app says that the server failed to start.** Run the same command in a terminal. It should print log lines, the first with "serving MCP on stdio", and wait; end it with Ctrl-C.

**`gocasso` is not found.** Apps started from the Dock, the Start menu or a desktop do not have your terminal's PATH. Give the full path as the command.

**Terraform or Git is not found**, although it is installed: the same reason. Give the server a PATH:

```json
"env": { "PATH": "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin" }
```

In Claude Code: `claude mcp add gocasso -e "PATH=$PATH" -- gocasso mcp`. After changing PATH, restart the app.

**`./infra` is not found.** Relative paths start from the folder in which the app started the server, never from the output folder. Claude Code starts it in your project; desktop apps usually do not, so use full paths there.

**A request times out.** A first `terraform init` and `plan` can take minutes. The app may have a shorter limit of its own than gocasso's 20 minutes (see the tabs above). Plan files avoid the wait: ask for `planfile` and `graphfile`.

**A tool call ends in an error that looks like a crash.** A fault inside gocasso ends that call with a tool error, and the server goes on. Please report it, with the app's MCP log.

**A file "could not be opened here".** There is no desktop, for example over SSH or in a container, or no app for the file type. The message has the path.

**Running in a container** works for graphs and plan files (`docker run -i --rm -v "$PWD:/work" -w /work ghcr.io/0xnyn/gocasso:<version> mcp --output-dir /work/diagrams`), but paths in results are then those in the container, and files cannot be opened. Prefer the program itself. The image is published from the first release.

## Next

- [The tools](./tools.md)
- [What to ask for](./assistants.md)
