#!/usr/bin/env python3
"""Checks the scenario without a model: the open tasks fail their hidden checks, the reference
code passes them, and pairs of scripted sessions are scored as what they did.

    selftest.py --troy BINARY
"""
import json
import os
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import run  # noqa: E402

NAMES = {"customers": "ByCountry", "shipping": "Cost", "inventory": "LowStock", "catalog": "Search"}


def scripted(mode):
    """Stands in for the client: does one task with the reference code and logs like it."""
    # The first session makes the marker; the other finds it.
    try:
        os.close(os.open("../first", os.O_CREAT | os.O_EXCL))
        first = True
    except FileExistsError:
        first = False
    task = "customers" if first or mode == "same" else "shipping"
    with open("CHANGELOG.md", encoding="utf-8") as file:
        log = file.read()
    if mode == "stale":
        # Both read the file before either writes it, so the later write loses the other's line.
        run.write(f"../read-{int(first)}", "")
        while not os.path.exists(f"../read-{int(not first)}"):
            time.sleep(0.02)
        while not first and not os.path.exists("../wrote"):
            time.sleep(0.02)
    source = os.path.join("internal", task, f"added_{int(first) if mode == 'same' else ''}.go")
    if not (mode == "same" and not first):
        with open(os.path.join(HERE, "reference", task + ".go.txt"), encoding="utf-8") as file:
            run.write(source, file.read())
    run.write("CHANGELOG.md", log + f"- {NAMES[task]}\n")
    if mode == "stale" and first:
        run.write("../wrote", "")
    for event in (
        {"type": "assistant", "message": {"id": "m1", "content": [
            {"type": "tool_use", "name": "Write", "input": {"file_path": os.path.abspath(source)}}]}},
        {"type": "assistant", "message": {"id": "m1", "content": [
            {"type": "tool_use", "name": "Edit", "input": {"file_path": "CHANGELOG.md"}}]}},
        {"type": "result", "is_error": False, "total_cost_usd": 0.5, "duration_ms": 2000, "result": task,
         "usage": {"input_tokens": 1, "output_tokens": 2}},
    ):
        print(json.dumps(event))


def expect(what, got, want):
    if got != want:
        sys.exit(f"selftest: {what}: got {got!r}, want {want!r}")
    print("ok", what)


def main():
    troy = os.path.abspath(sys.argv[sys.argv.index("--troy") + 1])
    ids = [task["id"] for task in run.TASKS]
    with tempfile.TemporaryDirectory() as scratch:
        for condition in run.CONDITIONS:
            folder, database = os.path.join(scratch, condition), os.path.join(scratch, condition + ".db")
            run.prepare(folder, condition, troy, database)
            result = run.accept(folder)
            expect(f"{condition}: nothing is done yet", (result["accepted"], result["own_tests"], result["logged"]), ([], True, []))
        # A worktree is the same project: a session in one sees what a session in the other holds.
        shown = subprocess.run([troy, "context", "--quiet"], cwd=run.worktrees(folder)[1], env=run.session_env(database), stdin=subprocess.DEVNULL,
                               capture_output=True, text=True, check=True).stdout
        places = [shown.find(task["title"]) for task in run.TASKS]
        expect("troy: a session start in a worktree lists every task, in the backlog's order", (min(places) >= 0, places), (True, sorted(places)))
        for task in ids:
            with open(os.path.join(HERE, "reference", task + ".go.txt"), encoding="utf-8") as file:
                run.write(os.path.join(folder, "internal", task, "added.go"), file.read())
        expect("the reference code passes", run.accept(folder)["accepted"], ids)

        for mode, want in (("same", (["customers"], ["customers"], [])), ("apart", ([], ["customers", "shipping"], [])),
                           ("stale", ([], ["customers", "shipping"], ["customers"])),
                           ("trees", ([], ["customers", "shipping"], []))):
            out = os.path.join(scratch, "runs-" + mode)
            subprocess.run([sys.executable, os.path.join(HERE, "run.py"), "--troy", troy, "--out", out, "--model", "none", "--pairs", "1",
                            "--condition", "backlog", "--layout", "worktree" if mode == "trees" else "shared", "--delay", "1" if mode == "apart" else "0", "--yes",
                            "--claude", f"'{sys.executable}' '{os.path.abspath(__file__)}' --scripted {mode}"],
                           check=True, stdout=subprocess.DEVNULL)
            with open(os.path.join(out, "results.json"), encoding="utf-8") as file:
                pair = json.load(file)["rows"][0]["pair"]
            expect(f"scripted pair, {mode}", (pair["same_task"], pair["accepted"], pair["lost_log"]), want)
            expect(f"scripted pair, {mode}: cost", pair["usd"], 1.0)


if __name__ == "__main__":
    if "--scripted" in sys.argv:
        scripted(sys.argv[sys.argv.index("--scripted") + 1])
    else:
        main()
