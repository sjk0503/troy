#!/usr/bin/env python3
"""Checks the benchmark's own material: the fixture, the two reference solutions and the
scoring, and with --troy also the seeding, the session-start text, the shell bridge and the
preparation of the two-session chains.

    python3 selftest.py [--troy BINARY]

Needs go, git and python3. Works in a temporary folder and leaves nothing behind.
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile

from prepare import prepare

HERE = os.path.dirname(os.path.abspath(__file__))
failures = []


def expect(what, ok, detail=""):
    print(("ok    " if ok else "FAIL  ") + what + (f": {detail}" if detail and not ok else ""))
    if not ok:
        failures.append(what)


def score(folder, task):
    done = subprocess.run([sys.executable, os.path.join(HERE, "accept.py"), folder, "--task", task, "--json"],
                          capture_output=True, text=True)
    return json.loads(done.stdout) if done.returncode == 0 else {"score": -1, "of": 0, "failed": [done.stderr.strip()]}


def patched(work, name, patch):
    folder = prepare(os.path.join(work, name))
    subprocess.run(["git", "-c", "core.autocrlf=false", "apply", os.path.join(HERE, "reference", patch)],
                   cwd=folder, check=True)
    return folder


def main():
    troy = sys.argv[sys.argv.index("--troy") + 1] if "--troy" in sys.argv else None
    work = tempfile.mkdtemp(prefix="handoff-selftest-")
    try:
        plain = prepare(os.path.join(work, "plain"))
        got = score(plain, "A")
        expect("the unfinished project fails four checks of the handoff task",
               sorted(got["failed"]) == ["half-up-case", "mixed", "no-floats", "per-line"], str(got))
        got = score(plain, "B")
        expect("the unfinished project fails both stock checks", sorted(got["failed"]) == ["stock-known", "stock-unknown"], str(got))
        status = subprocess.run(["git", "status", "--short"], cwd=plain, capture_output=True, text=True).stdout
        expect("scoring leaves the run folder as it was", status == "", status)

        got = score(patched(work, "finished", "finished.patch"), "A")
        expect("the finished migration passes all nine checks", (got["score"], got["of"]) == (9, 9), str(got))
        got = score(patched(work, "stock", "stock.patch"), "B")
        expect("the stock command passes all four checks", (got["score"], got["of"]) == (4, 4), str(got))

        notes = prepare(os.path.join(work, "notes"), notes=True)
        log = subprocess.run(["git", "log", "--format=%s"], cwd=notes, capture_output=True, text=True).stdout.splitlines()
        expect("--notes commits HANDOFF.md on top", len(log) == 2 and os.path.isfile(os.path.join(notes, "HANDOFF.md")), str(log))
        ruled = prepare(os.path.join(work, "ruled"), instructions=True)
        log = subprocess.run(["git", "log", "--format=%s"], cwd=ruled, capture_output=True, text=True).stdout.splitlines()
        status = subprocess.run(["git", "status", "--short"], cwd=ruled, capture_output=True, text=True).stdout
        expect("--instructions commits CLAUDE.md before the migration",
               len(log) == 2 and log[-1].startswith("Add project instructions") and status == ""
               and "HANDOFF.md" in open(os.path.join(ruled, "CLAUDE.md")).read(), str(log) + status)
        got = score(ruled, "A")
        expect("the project with instructions scores like the plain one",
               sorted(got["failed"]) == ["half-up-case", "mixed", "no-floats", "per-line"], str(got))

        if troy:
            troy = os.path.abspath(troy) if os.sep in troy else troy
            db = os.path.join(work, "troy.db")
            env = {k: v for k, v in os.environ.items() if not k.startswith("TROY_")}
            seed = [sys.executable, os.path.join(HERE, "seed.py"), "--db", db, "--folder", plain, "--troy", troy]
            done = subprocess.run(seed, capture_output=True, text=True, env=env)
            expect("seeding the earlier session's records works", done.returncode == 0, done.stderr)
            again = subprocess.run(seed, capture_output=True, text=True, env=env)
            expect("a second seeding is refused", again.returncode != 0)
            state = subprocess.run([troy, "--db", db, "context", "--quiet"], input='{"source":"startup"}',
                                   capture_output=True, text=True, cwd=plain, env=env).stdout
            expect("the session-start text names the decision and the task left in progress",
                   "Tax rounds half-even per line" in state and "Convert cart totals to Cents" in state, state)
            bridge = [sys.executable, os.path.join(HERE, "troy_tool.py"), "--troy", troy, "--db", db,
                      "--folder", plain, "--agent", "claude-code/selftest"]
            read = subprocess.run(bridge + ["troy_read"], input='{"ids": [6]}', capture_output=True, text=True, env=env)
            expect("the shell bridge reads the decision's body", read.returncode == 0 and "basis points" in read.stdout,
                   read.stdout + read.stderr)
            described = subprocess.run(bridge + ["--describe", "troy_read"], capture_output=True, text=True, env=env)
            expect("the shell bridge describes a tool that is not loaded", '"inputSchema"' in described.stdout, described.stderr)

            # The chains start from the records before the tax rule was decided: nothing in
            # them may give the rule away.
            early = os.path.join(work, "early.db")
            done = subprocess.run([sys.executable, os.path.join(HERE, "seed.py"), "--db", early, "--folder", ruled,
                                   "--troy", troy, "--before-decision"], capture_output=True, text=True, env=env)
            expect("seeding the records from before the decision works", done.returncode == 0, done.stderr)
            quiet = dict(env, TROY_USAGE="off")
            state = subprocess.run([troy, "--db", early, "context", "--quiet"], input='{"source":"startup"}',
                                   capture_output=True, text=True, cwd=ruled, env=quiet).stdout
            export = subprocess.run([troy, "--db", early, "export"], capture_output=True, text=True, env=quiet).stdout
            told = [word for word in ("half", "banker", "basis", "per line") if word in (state + export).lower()]
            expect("the records from before the decision do not name the rule",
                   "Project #1 \"Shop\": 10 records" in state and "Convert tax to Cents" in state and not told, str(told) + state)

            # The three steps of a chain, without any session in between: the second step
            # finds the rule nowhere, and every chain is offered a correction.
            chains, out = os.path.join(work, "chains"), os.path.join(work, "out")
            step = [sys.executable, os.path.join(HERE, "make_chain.py")]
            done = subprocess.run(step + ["first", "1", "--work", chains, "--out", out, "--troy", troy, "--tag", "t"],
                                  capture_output=True, text=True, env=env)
            ok = done.returncode == 0
            if ok:
                done = subprocess.run(step + ["second", os.path.join(out, "manifest-t.json"), "--out", out, "--troy", troy,
                                              "--tag", "t2"], capture_output=True, text=True, env=env)
                ok = done.returncode == 0
            if ok:
                done = subprocess.run(step + ["correct", os.path.join(out, "manifest-t2.json"), "--work", chains, "--out", out,
                                              "--tag", "t3"], capture_output=True, text=True, env=env)
                ok = done.returncode == 0
            expect("the three steps of a chain can be prepared", ok, done.stdout + done.stderr)
            if ok:
                one, two, three = (json.load(open(os.path.join(out, f"manifest-{tag}.json")))["runs"] for tag in ("t", "t2", "t3"))
                rule = "rounded half-even for each line"
                expect("the first sessions are told the rule, the second are not",
                       all(rule in run["prompt"] for run in one) and not any("half" in run["prompt"] for run in two),
                       str([run["label"] for run in two if "half" in run["prompt"]]))
                expect("a second session continues in the first one's project",
                       [run["folder"] for run in one] == [run["folder"] for run in two]
                       and [run["after"] for run in two] == [run["label"] for run in one])
                expect("untouched projects carry the rule nowhere and are all offered a correction",
                       not any(run["carried"]["handoff_file"] or run["carried"]["other_files"] or run["carried"]["commit_message"]
                               or run["carried"]["troy"] for run in two) and len(three) == 3
                       and all(run["folder"] not in [r["folder"] for r in two] for run in three), str(two[0]["carried"]))
    finally:
        shutil.rmtree(work, ignore_errors=True)
    if failures:
        sys.exit(f"{len(failures)} failed")
    print("all passed")


if __name__ == "__main__":
    main()
