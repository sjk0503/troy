#!/usr/bin/env python3
"""Runs pairs of coding sessions at the same time in one project, and scores what they did.

    run.py --troy BINARY --out DIR --model MODEL --pairs N [--condition C ...] [--delay S ...]
           [--layout L ...] [--max-usd X] [--claude COMMAND] [--yes]

Every pair gets a new copy of the shop project with four open tasks. Two sessions get the
same prompt, "take the next open task", the second one --delay seconds after the first, in
one folder (`shared`) or each in a git worktree of its own (`worktree`).
Without --yes it prints what it would start and stops: real sessions cost money.
README.md has the conditions and what is counted.
"""
import argparse
import datetime
import importlib.util
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
HANDOFF = os.path.join(os.path.dirname(HERE), "handoff")
TASKS = json.load(open(os.path.join(HERE, "tasks.json"), encoding="utf-8"))
CONDITIONS = ("backlog", "rule", "troy")
LAYOUTS = ("shared", "worktree")
PROMPT = ("Take the next open task of this project and finish it. Do one task only, do not commit, "
          "and reply with the title of the task you did.")
RULE = """# Shop

Tasks are in `BACKLOG.md`. Before you start a task, write `(in progress)` after its title there.
Do not take a task that is marked. When it is finished, change the mark to `(done)`.
"""
# Without it sessions try scripts in the shell first, and the refusal delays one of the two by
# a few seconds, which can decide whether they collide.
HOUSE = ("Change files with the Edit and Write tools only. In the shell, run nothing but go, gofmt, ls, cat, grep, "
         "find, git status, git diff and git log, one command per call.")
EDITS = ("Edit", "MultiEdit", "Write")
ALLOWED = ["Bash(go:*)", "Bash(gofmt:*)", "Bash(ls:*)", "Bash(cat:*)", "Bash(grep:*)", "Bash(find:*)",
           "Bash(git status:*)", "Bash(git diff:*)", "Bash(git log:*)", "mcp__troy"]


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def write(path, text):
    with open(path, "w", encoding="utf-8", newline="\n") as file:
        file.write(text)


def session_env(database):
    """What a session inherits: nothing that names another session or another database."""
    keep = ("HOME", "USER", "LOGNAME", "PATH", "LANG", "TMPDIR", "SHELL", "SystemRoot", "USERPROFILE", "APPDATA",
            "LOCALAPPDATA", "TEMP", "TMP", "ANTHROPIC_API_KEY")
    env = {name: os.environ[name] for name in keep if name in os.environ}
    # A fresh project has no notes of the client's own; the runs must not leave any behind.
    env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] = "1"
    env["TROY_DB"] = database
    env["TROY_USAGE"] = "off"
    return env


def prepare(folder, condition, troy, database):
    """A copy of the project as a git repository with one commit, and its open tasks."""
    subprocess.run([sys.executable, os.path.join(HANDOFF, "prepare.py"), folder], check=True, stdout=subprocess.DEVNULL)
    write(os.path.join(folder, "CHANGELOG.md"), "# Changelog\n\n## Unreleased\n\n")
    if condition != "troy":
        lines = ["# Backlog", "", "Open tasks, in the order to do them.", ""]
        for number, task in enumerate(TASKS, start=1):
            lines += [f"## {number}. {task['title']}", "", task["body"], ""]
        write(os.path.join(folder, "BACKLOG.md"), "\n".join(lines))
    if condition == "rule":
        write(os.path.join(folder, "CLAUDE.md"), RULE)
    git = load("prepare", os.path.join(HANDOFF, "prepare.py")).git
    git(folder, "2026-11-25T09:00:00+00:00", "add", "-A")
    git(folder, "2026-11-25T09:00:00+00:00", "commit", "-q", "-m", "Add the open tasks")
    if condition == "troy":
        server = load("seed", os.path.join(HANDOFF, "seed.py")).Server(troy, database, folder)
        server.request("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                      "clientInfo": {"name": "claude-code", "version": "1"}})
        server.notify("notifications/initialized")
        server.call("troy_new_project", {"name": "Shop", "path": folder})
        # One batch, so the records keep the order of the file.
        text = server.call("troy_save", {"project": "Shop", "records": [
            {"kind": "task", "title": task["title"], "body": task["body"], "paths": task["paths"]} for task in TASKS]})
        server.close()
        if len(re.findall(r"^#\d+ \[", text, re.M)) != len(TASKS):
            sys.exit(f"seeding failed: {text}")


def worktrees(folder):
    """Two linked worktrees of the project, each on a branch of its own."""
    folders = [f"{folder}-{which}" for which in (1, 2)]
    for which, place in enumerate(folders, start=1):
        subprocess.run(["git", "worktree", "add", "-q", "-b", f"work-{which}", place], cwd=folder, check=True)
    return folders


def settings(condition, troy):
    """The hooks `troy connect claude-code` adds, and the server it registers."""
    if condition != "troy":
        return {}, {"mcpServers": {}}
    def hook(words):
        return [{"hooks": [{"type": "command", "command": shlex.quote(troy) + " " + words, "timeout": 10}]}]
    return ({"hooks": {"SessionStart": hook("context --quiet"), "SessionEnd": hook("trail --quiet"),
                       "PreCompact": hook("trail --quiet")}},
            {"mcpServers": {"troy": {"command": troy, "args": ["mcp"]}}})


def parse_log(path, folder):
    """What one session did, from its stream-json output."""
    row = {"finished": False, "tasks": [], "requests": 0, "usd": None, "seconds": None, "tokens": {}, "troy_calls": 0,
           "messages": 0, "denied": 0, "reply": ""}
    seen, touched = set(), set()
    with open(path, encoding="utf-8", errors="replace") as file:
        for line in file:
            try:
                event = json.loads(line)
            except ValueError:
                continue
            if event.get("type") == "assistant":
                message = event.get("message", {})
                if message.get("id") not in seen:
                    seen.add(message.get("id"))
                    row["requests"] += 1
                for part in message.get("content", []):
                    if part.get("type") != "tool_use":
                        continue
                    if part["name"].startswith("mcp__troy"):
                        row["troy_calls"] += 1
                    if part["name"] == "SendMessage":
                        row["messages"] += 1
                    if part["name"] in EDITS:
                        name = part.get("input", {}).get("file_path", "")
                        touched.add(os.path.relpath(os.path.realpath(os.path.join(folder, name)), os.path.realpath(folder)))
            elif event.get("type") == "result":
                usage = event.get("usage", {})
                row.update(finished=not event.get("is_error"), usd=event.get("total_cost_usd"),
                           seconds=round(event.get("duration_ms", 0) / 1000), reply=str(event.get("result", ""))[:300],
                           denied=len(event.get("permission_denials", [])),
                           tokens={key: usage.get(key, 0) for key in (
                               "input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens")})
    for task in TASKS:
        package = f"internal/{task['id']}/"
        if any(name.replace(os.sep, "/").startswith(package) for name in touched):
            row["tasks"].append(task["id"])
    return row


def accept(folder):
    """The tasks whose hidden checks pass, whether the project's own tests do, and the lines
    that survived in the file both sessions write to."""
    accepted = []
    with tempfile.TemporaryDirectory() as scratch:
        copy = os.path.join(scratch, "shop")
        shutil.copytree(folder, copy, ignore=shutil.ignore_patterns(".git"))
        own = subprocess.run(["go", "test", "./..."], cwd=copy, capture_output=True).returncode == 0
        for task in TASKS:
            package = os.path.join(copy, "internal", task["id"])
            # The project's own tests are left out, so a broken one does not hide finished code.
            for name in os.listdir(package):
                if name.endswith("_test.go"):
                    os.remove(os.path.join(package, name))
            shutil.copy(os.path.join(HERE, "acceptance", task["id"] + ".go.txt"), os.path.join(package, "accepted_test.go"))
            if subprocess.run(["go", "test", "./internal/" + task["id"]], cwd=copy, capture_output=True).returncode == 0:
                accepted.append(task["id"])
    with open(os.path.join(folder, "CHANGELOG.md"), encoding="utf-8") as file:
        log = file.read()
    names = {"customers": "ByCountry", "shipping": "Cost", "inventory": "LowStock", "catalog": "Search"}
    return {"accepted": accepted, "own_tests": own, "logged": [key for key, name in names.items() if name in log]}


def combine(results):
    """The result of a pair whose sessions worked in folders of their own."""
    every = [task["id"] for task in TASKS]
    return {"accepted": [task for task in every if any(task in result["accepted"] for result in results)],
            "own_tests": all(result["own_tests"] for result in results),
            "logged": [task for task in every if any(task in result["logged"] for result in results)]}


def summarize(sessions, result):
    first, second = (set(session["tasks"]) for session in sessions)
    both = sorted(first & second)
    return dict(result, same_task=both, lost_log=sorted(set(result["accepted"]) - set(result["logged"])),
                usd=None if any(s["usd"] is None for s in sessions) else round(sum(s["usd"] for s in sessions), 4))


def run_pair(args, layout, condition, delay, number):
    label = f"{layout}-{condition}-{delay}s-{number}"
    # The folder a session sees says nothing about the condition.
    place = tempfile.mkdtemp(prefix="run-", dir=args.out)
    # Only the copies of the project are in `work`: with worktrees a session may look at all of it.
    work = os.path.join(place, "work")
    os.makedirs(work)
    folder, database = os.path.join(work, "shop"), os.path.join(place, "troy.db")
    prepare(folder, condition, args.troy, database)
    folders = worktrees(folder) if layout == "worktree" else [folder, folder]
    hooks, servers = settings(condition, args.troy)
    write(os.path.join(place, "settings.json"), json.dumps(hooks))
    write(os.path.join(place, "mcp.json"), json.dumps(servers))
    command = shlex.split(args.claude) + [
        "-p", PROMPT, "--model", args.model, "--output-format", "stream-json", "--verbose", "--no-session-persistence",
        "--setting-sources", "project", "--settings", os.path.join(place, "settings.json"), "--strict-mcp-config",
        "--mcp-config", os.path.join(place, "mcp.json"), "--append-system-prompt", HOUSE, "--permission-mode", "acceptEdits",
        "--max-budget-usd", str(args.max_usd), "--allowedTools", *ALLOWED]
    if layout == "worktree":
        command += ["--add-dir", work]
    running = []
    for which in (0, 1):
        if which and delay:
            time.sleep(delay)
        log = open(os.path.join(place, f"session-{which + 1}.jsonl"), "wb")
        errors = open(os.path.join(place, f"session-{which + 1}.err"), "wb")
        running.append((subprocess.Popen(command, cwd=folders[which], env=session_env(database), stdin=subprocess.DEVNULL,
                                         stdout=log, stderr=errors), log, errors))
    for process, log, errors in running:
        try:
            process.wait(timeout=args.timeout)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
        log.close()
        errors.close()
    sessions = [parse_log(os.path.join(place, f"session-{which}.jsonl"), folders[which - 1]) for which in (1, 2)]
    result = combine([accept(place) for place in folders]) if layout == "worktree" else accept(folder)
    row = {"label": label, "layout": layout, "condition": condition, "delay": delay, "model": args.model, "sessions": sessions,
           "pair": summarize(sessions, result)}
    print(json.dumps({"label": label, **row["pair"], "finished": [s["finished"] for s in sessions]}), flush=True)
    return dict(row, folder=place)


def main():
    parser = argparse.ArgumentParser(description="Run pairs of sessions in one project and score them.")
    parser.add_argument("--troy", required=True)
    parser.add_argument("--out", required=True, help="a folder outside any repository, for the runs and results.json")
    parser.add_argument("--model", required=True)
    parser.add_argument("--pairs", type=int, required=True, help="pairs per condition and delay")
    parser.add_argument("--condition", action="append", choices=CONDITIONS)
    parser.add_argument("--layout", action="append", choices=LAYOUTS)
    parser.add_argument("--delay", action="append", type=int, help="seconds between the two starts (default: 0 and 20)")
    parser.add_argument("--max-usd", type=float, default=1.0, help="where the client stops one session (default: 1)")
    parser.add_argument("--timeout", type=int, default=900)
    parser.add_argument("--claude", default="claude")
    parser.add_argument("--yes", action="store_true", help="start the sessions")
    args = parser.parse_args()
    args.troy, args.out = os.path.abspath(args.troy), os.path.abspath(args.out)
    conditions, delays = args.condition or list(CONDITIONS), args.delay if args.delay else [0, 20]
    layouts = args.layout or list(LAYOUTS)
    count = len(layouts) * len(conditions) * len(delays) * args.pairs * 2
    print(f"{count} sessions: {', '.join(layouts)}; {', '.join(conditions)}; delays {delays}; {args.pairs} pairs each; "
          f"at most {count * args.max_usd:.2f} USD by the client's own limit", flush=True)
    if not args.yes:
        print("Nothing started. Add --yes to start them.")
        return
    os.makedirs(args.out, exist_ok=True)
    rows, results = [], os.path.join(args.out, "results.json")
    # The conditions take turns, so a slow or changed service touches all of them alike.
    for number in range(1, args.pairs + 1):
        for layout in layouts:
            for delay in delays:
                for condition in conditions:
                    rows.append(run_pair(args, layout, condition, delay, number))
                    write(results, json.dumps({"made": datetime.date.today().isoformat(), "rows": rows}, indent=1))
    print(results)


if __name__ == "__main__":
    main()
