#!/usr/bin/env python3
"""Talks to "gocasso mcp" as an assistant's app does, and shows both sides.

usage: session.py FOLDER_FOR_DIAGRAMS

The server reads one JSON message per line on standard input and answers on
standard output. It needs Python 3 and the gocasso on PATH.
"""

import json
import subprocess
import sys

GRAPH = {
    "tv_aws_users.customers": ["aws_alb.web"],
    "aws_vpc.main": ["aws_subnet.public", "aws_subnet.private"],
    "aws_subnet.public": ["aws_alb.web"],
    "aws_subnet.private": ["aws_lambda_function.orders"],
    "aws_alb.web": ["aws_lambda_function.orders"],
    "aws_lambda_function.orders": ["aws_dynamodb_table.orders"],
}

server = subprocess.Popen(
    ["gocasso", "mcp", "--output-dir", sys.argv[1]],
    stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
)


def send(message):
    server.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
    server.stdin.flush()


def ask(number, method, params):
    """Sends a request and waits for its answer."""
    send({"id": number, "method": method, "params": params})
    for line in server.stdout:
        answer = json.loads(line)
        if answer.get("id") == number:
            if "error" in answer:
                sys.exit(f"{method}: {answer['error']['message']}")
            return answer["result"]
    sys.exit(f"{method}: the server ended without an answer")


hello = ask(1, "initialize", {
    "protocolVersion": "2025-06-18",
    "capabilities": {},
    "clientInfo": {"name": "session.py", "version": "1"},
})
print("initialize:", hello["serverInfo"]["name"])
send({"method": "notifications/initialized"})

print("tools/list:")
for tool in ask(2, "tools/list", {})["tools"]:
    print("  " + tool["name"])

result = ask(3, "tools/call", {
    "name": "render_graph",
    "arguments": {
        "graph": GRAPH,
        "title": "Orders",
        "outfile": "orders",
        "edge_labels": {"aws_lambda_function.orders -> aws_dynamodb_table.orders": "Stores"},
    },
})
if result.get("isError"):
    sys.exit(result["content"][0]["text"])
print("render_graph:")
drawn = result["structuredContent"]
print(f"  {drawn['node_count']} nodes, {drawn['edge_count']} edges")
for kind, path in sorted(drawn["files"].items()):
    print(f"  {kind}: {path.rsplit('/', 1)[-1]}")
for part in result["content"]:
    if part["type"] == "image":
        print(f"  preview for the assistant: {part['mimeType']}")

server.stdin.close()
server.wait(timeout=10)
