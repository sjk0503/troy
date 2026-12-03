#!/usr/bin/env python3
"""Calls one tool of `troy mcp` from the shell, for a session that has no MCP client.

    troy_tool.py --troy BINARY --db FILE --folder DIR --agent LABEL <tool> < arguments.json
    troy_tool.py --troy BINARY --db FILE --folder DIR --agent LABEL --describe <tool>
    troy_tool.py --troy BINARY --db FILE --folder DIR --agent LABEL --handshake   (JSON: instructions and tools)

Each call starts the server, does the handshake, makes the one call and prints the text of
the result: the same text an MCP client would hand to the model. The label keeps the agent
the same from one call to the next.
"""

import json
import os
import subprocess
import sys


def main():
    args = sys.argv[1:]
    options = {}
    while len(args) > 1 and args[0] in ("--troy", "--db", "--folder", "--agent"):
        options[args[0]] = args[1]
        args = args[2:]
    if not args or not all(key in options for key in ("--troy", "--db", "--folder", "--agent")):
        sys.exit("usage: troy-tool <tool name>, with the arguments as JSON on standard input")

    env = {k: v for k, v in os.environ.items() if not k.startswith("TROY_")}
    env["TROY_AGENT"] = options["--agent"]
    server = subprocess.Popen([options["--troy"], "--db", options["--db"], "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, cwd=options["--folder"], env=env)
    number = 0

    def request(method, params=None):
        nonlocal number
        number += 1
        message = {"jsonrpc": "2.0", "id": number, "method": method}
        if params is not None:
            message["params"] = params
        server.stdin.write(json.dumps(message).encode() + b"\n")
        server.stdin.flush()
        line = server.stdout.readline()
        if not line:
            sys.exit("troy did not answer: " + server.stderr.read().decode(errors="replace"))
        reply = json.loads(line)
        if "error" in reply:
            sys.exit(f"troy: {reply['error'].get('message', reply['error'])}")
        return reply["result"]

    hello = request("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                   "clientInfo": {"name": "claude-code", "version": "2"}})
    server.stdin.write(b'{"jsonrpc": "2.0", "method": "notifications/initialized"}\n')
    server.stdin.flush()

    status = 0
    if args[0] == "--handshake":
        tools = request("tools/list")["tools"]
        print(json.dumps({"instructions": hello.get("instructions", ""), "tools": tools}, indent=1))
    elif args[0] == "--describe":
        tools = {tool["name"]: tool for tool in request("tools/list")["tools"]}
        if len(args) < 2 or args[1] not in tools:
            print("No such tool. The tools are: " + ", ".join(sorted(tools)))
            status = 2
        else:
            tool = tools[args[1]]
            print(json.dumps({"name": tool["name"], "description": tool.get("description", ""),
                              "inputSchema": tool.get("inputSchema", {})}))
    else:
        text = sys.stdin.read().strip() if not sys.stdin.isatty() else ""
        try:
            arguments = json.loads(text) if text else {}
        except ValueError as problem:
            sys.exit(f"The arguments are not JSON: {problem}")
        result = request("tools/call", {"name": args[0], "arguments": arguments})
        for part in result.get("content", []):
            if part.get("type") == "text":
                print(part["text"])
        status = 1 if result.get("isError") else 0

    server.stdin.close()
    server.wait(timeout=20)
    sys.exit(status)


if __name__ == "__main__":
    main()
