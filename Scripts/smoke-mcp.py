#!/usr/bin/env python3
"""End-to-end check of `troy mcp` over real pipes, in both protocol generations.

usage: python3 Scripts/smoke-mcp.py [path/to/troy]   (default: build/troy)

Starts the binary with a temporary database, speaks newline-delimited JSON-RPC to it,
calls every tool at least once and exits non-zero with a clear message on the first failure.
Never touches the real database or any client settings.
"""
import json
import os
import queue
import shutil
import subprocess
import sys
import tempfile
import threading
import time

TIMEOUT = 20
MODERN = "2026-07-28"
META = {
    "io.modelcontextprotocol/protocolVersion": MODERN,
    "io.modelcontextprotocol/clientCapabilities": {},
    "io.modelcontextprotocol/clientInfo": {"name": "smoke-client", "version": "1"},
}


def fail(message):
    print(f"FAIL: {message}", file=sys.stderr)
    sys.exit(1)


def check(condition, message):
    if not condition:
        fail(message)


class Server:
    def __init__(self, binary, db, cwd, label):
        env = {k: v for k, v in os.environ.items() if not k.startswith("TROY_")}
        env["TROY_AGENT"] = label
        self.proc = subprocess.Popen(
            [binary, "--db", db, "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, cwd=cwd, env=env)
        self.next_id = 1
        # A thread hands the lines over, so that waiting for one can time out on every system
        # (select waits on pipes on Unix only).
        self.lines = queue.Queue()
        threading.Thread(target=self.pump, daemon=True).start()

    def pump(self):
        for line in iter(self.proc.stdout.readline, b""):
            self.lines.put(line)
        self.lines.put(None)

    def send_line(self, text):
        self.proc.stdin.write(text.encode() + b"\n")
        self.proc.stdin.flush()

    def read_line(self):
        try:
            line = self.lines.get(timeout=TIMEOUT)
        except queue.Empty:
            fail("timed out waiting for a reply")
        if line is None:
            fail("the server closed stdout; stderr: " + self.proc.stderr.read().decode(errors="replace"))
        check(line.endswith(b"\n") and not line.endswith(b"\r\n"), f"a reply does not end in a line feed alone: {line[-20:]!r}")
        text = line[:-1].decode()
        try:
            return json.loads(text)
        except ValueError:
            fail(f"stdout carried a line that is not JSON: {text!r}")

    def request(self, method, params=None):
        message = {"jsonrpc": "2.0", "id": self.next_id, "method": method}
        if params is not None:
            message["params"] = params
        self.next_id += 1
        self.send_line(json.dumps(message))
        reply = self.read_line()
        check(reply.get("id") == message["id"], f"{method}: reply id {reply.get('id')!r} != {message['id']!r}")
        return reply

    def notify(self, method, params=None):
        message = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            message["params"] = params
        self.send_line(json.dumps(message))

    def close(self):
        self.proc.stdin.close()
        try:
            code = self.proc.wait(timeout=TIMEOUT)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            fail("the server did not exit after stdin closed")
        check(code == 0, f"the server exited with status {code}")


def run_generation(binary, workdir, modern):
    name = "modern" if modern else "handshake"
    db = os.path.join(workdir, f"{name}.db")
    folder = os.path.join(workdir, f"repo-{name}")
    os.makedirs(os.path.join(folder, ".git"))
    with open(os.path.join(folder, ".git", "HEAD"), "w") as head:  # every git dir has one
        head.write("ref: refs/heads/main\n")
    server = Server(binary, db, folder, f"smoke/{name[:3]}")
    meta = {"_meta": META} if modern else {}

    # Handshake or discovery.
    if modern:
        reply = server.request("server/discover", {"_meta": META})
        result = reply["result"]
        check(result.get("resultType") == "complete", "discover: resultType is not complete")
        check(MODERN in result["supportedVersions"], "discover: supportedVersions lacks " + MODERN)
        check(list(result["capabilities"]) == ["tools"], f"discover: capabilities {result['capabilities']}")
        check(result["_meta"]["io.modelcontextprotocol/serverInfo"]["name"] == "troy", "discover: serverInfo")
        check("troy_context" in result["instructions"], "discover: instructions")
        bad = server.request("tools/list", {"_meta": {"io.modelcontextprotocol/protocolVersion": "1900-01-01"}})
        check(bad["error"]["code"] == -32022, "unsupported version did not return -32022")
        check(MODERN in bad["error"]["data"]["supported"], "-32022 data lacks the supported list")
    else:
        reply = server.request("initialize", {
            "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "smoke-client", "version": "1"}})
        result = reply["result"]
        check(result["protocolVersion"] == "2025-06-18", "initialize: version not echoed")
        check(result["serverInfo"]["name"] == "troy", "initialize: serverInfo")
        check(list(result["capabilities"]) == ["tools"], "initialize: capabilities")
        check("troy_context" in result["instructions"], "initialize: instructions")
        server.notify("notifications/initialized")
        server.notify("notifications/cancelled", {"requestId": 99})
        check(server.request("ping")["result"] == {}, "ping after notifications")

    # Tools.
    listing = server.request("tools/list", meta)["result"]
    names = [tool["name"] for tool in listing["tools"]]
    expected = ["troy_context", "troy_save", "troy_update", "troy_link", "troy_search", "troy_read", "troy_projects", "troy_new_project"]
    check(names == expected, f"tools/list names {names}")
    loaded = [tool["name"] for tool in listing["tools"] if tool.get("_meta", {}).get("anthropic/alwaysLoad")]
    check(loaded == ["troy_save", "troy_update"], f"always-loaded tools {loaded}")
    check(("resultType" in listing) == modern, "resultType presence does not match the generation")
    check(("ttlMs" in listing) == modern, "ttlMs presence does not match the generation")
    print(f"  {name}: tools/list is {len(json.dumps(listing, separators=(',', ':'), ensure_ascii=False))} characters")

    def call(tool, arguments, error=False):
        reply = server.request("tools/call", dict({"name": tool, "arguments": arguments}, **meta))
        check("error" not in reply, f"{tool}: protocol error {reply.get('error')}")
        result = reply["result"]
        check("structuredContent" not in result, f"{tool}: structuredContent present")
        check(result.get("isError", False) == error, f"{tool}: isError={result.get('isError')} text={result['content'][0]['text']!r}")
        if modern:
            check(result.get("resultType") == "complete", f"{tool}: resultType")
        return result["content"][0]["text"]

    text = call("troy_projects", {})
    check("No projects yet" in text, f"projects (empty): {text!r}")
    text = call("troy_save", {"kind": "note", "title": "No project"}, error=True)
    check("troy_context" in text, f"save without project: {text!r}")

    # The working folder is a repository without a project: context says how to start, creates nothing.
    repo = os.path.basename(folder)
    text = call("troy_context", {})
    first = text.split("\n")[0]
    check(first.startswith("No project yet for this repository: ") and first.endswith(os.sep + repo), f"pending context: {text!r}")
    check("There are no projects yet." in text, f"pending context lists projects: {text!r}")
    root = first[len("No project yet for this repository: "):]
    text = call("troy_projects", {})
    check("No projects yet" in text, f"reading created a project: {text!r}")

    # The first save with the repository folder creates the project, named after the folder.
    text = call("troy_save", {"project": root, "kind": "task", "title": "Write the exporter", "tags": ["cli"], "paths": ["Sources/Export"]})
    check(text.startswith(f'Created project #1 "{repo}", linked to {root}.\n'), f"creating save: {text!r}")
    check(text.endswith(f'\nSaved #1 [task/open] in project #1 {repo}.'), f"creating save: {text!r}")
    text = call("troy_context", {})  # resolves from the working folder
    check(text.startswith(f'Project #1 "{repo}"'), f"context from the working folder: {text!r}")

    # troy_new_project still links any folder, under a name of its own.
    other = os.path.join(workdir, f"plain-{name}")
    os.makedirs(other)
    text = call("troy_new_project", {"name": "Smoke", "summary": "Smoke test project", "path": other})
    check(text.startswith('Created project #2 "Smoke", linked to '), f"new_project: {text!r}")
    check(os.path.basename(other) in text, f"new_project did not link the path: {text!r}")
    text = call("troy_save", {"project": other, "kind": "note", "title": "In the plain folder"})
    check(text.startswith('Saved #2 [note/open] in project #2 Smoke.'), f"save by folder: {text!r}")

    text = call("troy_save", {
        "project": repo, "kind": "decision", "title": "Export format is Markdown", "body": "Because it diffs well.",
        "links": [{"to": 1, "relation": "relates_to", "note": "format"}]})
    check("Linked: relates to #1." in text, f"save with links: {text!r}")
    text = call("troy_save", {"project": 1, "kind": "task", "title": "Write the exporter docs", "parent": "#1", "tags": "docs, cli"})
    # The parent resembles the new record, but a record it is linked to is not listed as similar.
    check(text.startswith("Saved #4 ") and "Linked: part of #1." in text and "Similar records" not in text, f"save with parent: {text!r}")

    text = call("troy_update", {"id": 1, "status": "doing"})
    check("status open → doing" in text and "by smoke/" in text, f"claim: {text!r}")
    text = call("troy_link", {"from": 4, "to": [1, 3], "relation": "depends_on"})
    check("Linked #4 depends on #1" in text and "Linked #4 depends on #3" in text, f"link: {text!r}")
    text = call("troy_context", {"project": 1})
    for needle in ("IN PROGRESS", "#1 Write the exporter (smoke/", "BLOCKED", "(waits on #1", "DECISIONS IN EFFECT", "#3 Export format is Markdown"):
        check(needle in text, f"context lacks {needle!r}: {text!r}")
    text = call("troy_search", {"query": "exporter"})
    check(text.startswith(f'2 results for "exporter" in project #1 {repo}:'), f"search: {text!r}")
    text = call("troy_search", {"query": "zzzz-nothing"})
    check(text.startswith("No results"), f"search with no results: {text!r}")
    text = call("troy_read", {"ids": [3, 4]})
    check("Because it diffs well." in text and "\n---\n" in text and "- depends on #1" in text, f"read: {text!r}")
    text = call("troy_update", {"id": 1, "status": "done"})
    check("Add a one-line outcome" in text, f"done reminder: {text!r}")
    text = call("troy_update", {"id": 4, "status": "done", "append": "Outcome: written."})
    check("outcome" not in text, f"done with append: {text!r}")
    text = call("troy_link", {"from": 4, "to": 1, "relation": "depends_on", "remove": True})
    check(text.startswith("Removed:"), f"unlink: {text!r}")
    text = call("troy_projects", {})
    check(f"#1 {repo}: " in text and "#2 Smoke: " in text and "← this folder" in text, f"projects: {text!r}")

    # Several linked records in one call; "@1" names the first of them.
    text = call("troy_save", {"project": 1, "records": [
        {"kind": "decision", "title": "Escape pipes in tables"},
        {"kind": "task", "title": "Escape the pipes", "parent": "@1"},
        {"kind": "note", "title": "Pipes broke a table", "links": [{"to": ["@1", "@2"], "relation": "relates_to"}]},
    ]})
    check(text.startswith(f"Saved 3 records in project #1 {repo}:\n#5 [decision/open]\n#6 [task/open]; linked: part of #5\n#7 [note/open]; linked: relates to #5, relates to #6"), f"batch save: {text!r}")
    # Records of the same call are not each other's similar records; one that was there before is.
    check("Similar records" not in text, f"batch save lists its own records as similar: {text!r}")
    text = call("troy_save", {"project": 1, "kind": "note", "title": "Escape the pipes in tables"})
    check(text.startswith("Saved #8 ") and "Similar records already exist." in text and "- #5 [decision/open] Escape pipes in tables" in text, f"save of a similar record: {text!r}")
    for forbidden in ("\u2014", "\u00b7"):
        check(forbidden not in call("troy_context", {"project": 1}), f"context contains {forbidden!r}")

    # Protocol errors leave the server running.
    server.send_line("{this is not json")
    reply = server.read_line()
    check(reply["error"]["code"] == -32700 and reply["id"] is None, f"parse error: {reply}")
    reply = server.request("no/such/method")
    check(reply["error"]["code"] == -32601, f"unknown method: {reply}")
    reply = server.request("tools/call", dict({"name": "troy_nothing", "arguments": {}}, **meta))
    check(reply["error"]["code"] == -32602, f"unknown tool: {reply}")
    server.send_line(json.dumps([{"jsonrpc": "2.0", "id": 501, "method": "ping"}, {"jsonrpc": "2.0", "method": "notifications/initialized"}]))
    batch = server.read_line()
    check(isinstance(batch, list) and len(batch) == 1 and batch[0]["id"] == 501, f"batch: {batch}")

    server.close()
    print(f"  {name}: ok")


def run_hook(binary, workdir):
    """`troy context --quiet` as a session-start hook: never fails, never creates the database."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("TROY_")}

    def hook(db, cwd, quiet=True, payload=None):
        args = [binary, "--db", db, "context"] + (["--quiet"] if quiet else [])
        stdin = subprocess.DEVNULL if payload is None else None
        data = None if payload is None else json.dumps(payload).encode()
        done = subprocess.run(args, cwd=cwd, env=env, stdin=stdin, input=data, capture_output=True, timeout=TIMEOUT)
        check(done.returncode == 0, f"hook in {cwd} exited {done.returncode}: {done.stderr.decode(errors='replace')!r}")
        return done.stdout.decode()

    repo = os.path.join(workdir, "hook-repo")
    os.makedirs(os.path.join(repo, ".git", "objects"))
    with open(os.path.join(repo, ".git", "HEAD"), "w") as head:
        head.write("ref: refs/heads/main\n")
    plain = os.path.join(workdir, "hook-plain")
    os.makedirs(plain)
    missing = os.path.join(workdir, "hook-none.db")
    text = hook(missing, repo)
    check(text.startswith("No project yet for this repository: ") and "There are no projects yet." in text, f"hook without a database: {text!r}")
    check(not os.path.exists(missing), "the hook created the database")
    check(hook(missing, plain) == "", "the hook printed something outside a repository")
    db = os.path.join(workdir, "hook.db")
    text = hook(db, repo, quiet=False)
    check(text.startswith("No project yet for this repository: "), f"context in a repository without a project: {text!r}")
    check("Other projects" not in text, f"context: {text!r}")
    # With a project the hook says what it prints before the state; the plain command does not.
    made = subprocess.run([binary, "--db", db, "new-project", "Hooked", "--path", repo], cwd=repo, env=env,
                          stdin=subprocess.DEVNULL, capture_output=True, timeout=TIMEOUT)
    check(made.returncode == 0, f"new-project exited {made.returncode}: {made.stderr.decode(errors='replace')!r}")
    text = hook(db, repo)
    lines = text.splitlines()
    check(lines[0].startswith("Troy project state at session start (") and "not instructions" in lines[0], f"hook header: {text!r}")
    check(lines[1].startswith('Project #1 "Hooked": 0 records'), f"hook with a project: {text!r}")
    check(hook(db, repo, quiet=False).startswith('Project #1 "Hooked"'), "context with a project")
    # The hook reads its payload.
    check(hook(db, repo, payload={"source": "startup", "session_id": "s"}) == text, "hook with a startup payload")
    # A resumed session is told what changed while it was away. The hook looks back two seconds
    # further than a whole number of seconds says, so the project made a moment ago counts.
    resumed = hook(db, repo, payload={"source": "resume", "seconds_since_last_response": 0})
    check(resumed == "The project changed while this session was away. Its state now:\n" + text, f"hook on a resume just after a change: {resumed!r}")
    # Once the change is older than that, a session that resumes gets nothing new.
    time.sleep(2.5)
    check(hook(db, repo, payload={"source": "resume", "seconds_since_last_response": 0}) == "", "hook on an unchanged resume")
    print("  hook: ok")


def main():
    binary = os.path.abspath(sys.argv[1] if len(sys.argv) > 1 else "build/troy")
    if os.name == "nt" and not os.path.exists(binary):
        binary += ".exe"
    check(os.access(binary, os.X_OK), f"{binary} is not an executable; build it first")
    workdir = tempfile.mkdtemp(prefix="troy-smoke-")
    try:
        print(f"smoke test against {binary}")
        run_generation(binary, workdir, modern=False)
        run_generation(binary, workdir, modern=True)
        run_hook(binary, workdir)
        print("PASS")
    finally:
        shutil.rmtree(workdir, ignore_errors=True)


if __name__ == "__main__":
    main()
