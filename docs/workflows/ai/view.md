---
title: "The view inside the chat"
description: "What an app with MCP Apps shows after a diagram, and what other apps do."
---

Use this page when you want to know what appears in the conversation after `render_graph` or `generate_diagram`.

## The diagram in the chat

Apps that support [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview) show the diagram in the conversation, with zoom, full screen and the buttons **Open image**, **Edit in draw.io**, **Show in folder** and **Source**. According to their documentation these are Claude Desktop, VS Code, Cursor, Goose Desktop and others. In all other apps, such as Claude Code, the assistant shows the preview image or opens the file.

| Button | Does |
|---|---|
| Open image | Opens the file in your image viewer |
| Edit in draw.io | Opens the `.drawio` file in the app that you have for it |
| Show in folder | Shows the output folder |
| Source | Shows the graph JSON and, if there is one, the annotation file, with a **Copy** button |

The buttons run `open_diagram_file`, and the view gets file contents from [`diagram_file`](./tools.md#diagram_file). Both refuse files that gocasso did not make.

## Which apps show it

The view needs a client that supports MCP Apps. The [MCP project's list](https://modelcontextprotocol.io/extensions/apps/overview#client-support) names Claude, Claude Desktop, VS Code with GitHub Copilot, Goose and others, and [Cursor's documentation](https://cursor.com/docs/mcp) says that it supports MCP Apps. Of these, only apps that can start a program on your computer can use gocasso.

In any other app the tool still returns the paths of the files and a small preview picture, and the result tells the assistant to show it or to open the file with `open_diagram_file`. Nothing is lost.

## What it loads

The page is part of gocasso. It loads nothing from the network and asks only for permission to write to the clipboard.

## Try it

It has been tried in the reference host of the MCP Apps project, **not yet in any chat app**. To check it in yours:

1. Set the server up as above and restart the app.
2. Ask: "Use gocasso render_graph to draw aws_alb.web connected to aws_lambda_function.api, titled Orders."
3. Allow the tool. The chat should show a view titled "Orders", with "AWS · 2 nodes".
4. Zoom in: the picture should stay sharp. That shows that the view can reach gocasso.
5. Click Open image, Edit in draw.io, Show in folder, Source, Copy and full screen. VS Code has no full screen.
6. Ask which gocasso tools the assistant has. It should not name `diagram_file`.
7. Draw a second diagram, then use the buttons of the first. If the app connects only the newest view, a message says so after 15 seconds.
8. Restart the app and open the conversation again. The buttons should still work.

Step 1 is described in [Set up the MCP server](./mcp-server.md#set-up-your-app). If nothing appears, look for errors about the content security policy in the app's developer tools (in Claude Desktop: Help > Troubleshooting > Enable Developer Mode), and see the [open report about Claude Desktop](https://github.com/modelcontextprotocol/ext-apps/issues/671).
