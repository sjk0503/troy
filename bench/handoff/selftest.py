#!/usr/bin/env python3
"""Checks the benchmark's own material: the fixture, the two reference solutions, the scoring
and what the collector works out by itself, and with --troy also the seeding, the
session-start text, the shell bridge and the preparation of the two-session chains.

    python3 selftest.py [--troy BINARY]

Needs go, git, python3 and a POSIX shell (the bridge a session calls is a /bin/sh script,
and diff is called). Linux is the only system it has been run on. Works in a temporary
folder and leaves nothing behind.
"""
import contextlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile

# Nothing is left behind next to the scripts either, by this run or by the scripts it starts.
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

import collect
import make_chain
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

        finished = patched(work, "finished", "finished.patch")
        got = score(finished, "A")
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

        home, scratch = "/tmp/s/w/abc", "/tmp/s"
        shell = lambda command: collect.left_home("Bash", {"command": command}, home, ["def"], scratch)
        found = [shell("cd /tmp/s/w/abc/shop && go test ./... && cd .. && ./troy-tool troy_read"),
                 shell("cd /tmp/s/w/abc/shop && ls ../.."), shell("cd /tmp/s/w/abc && cd .. && ls"),
                 shell("cd /tmp/s/w/abc/shop && cat /tmp/s/w/def/shop/go.mod"),
                 shell("cd /tmp/s/w/abc/shop && go build -o /tmp/s/shopbin ./cmd/shop"),
                 collect.left_home("bash", {"command": "ls"}, home, [], scratch),
                 collect.left_home("Grep", {"pattern": "tax"}, home, [], scratch),
                 shell("cd /tmp && /tmp/s/w/abc/troy-tool troy_read"), shell("cd /tmp/s && ls"),
                 shell("cd /tmp/s/w/abc/shop && go build -o ../../../shopbin ./cmd/shop && cd ../../.. && ls"),
                 shell("cd /tmp/s/w/abc/shop && cat ../../../../notes/plan.txt")]
        tool = lambda name, **given: collect.left_home(name, given, home, ["def"], scratch)
        wide = [shell("cd /tmp/s/w/abc/shop && cat /tmp/s/w/abc/shop/../../../notes/plan.txt"),
                shell("cd /tmp/s/w/abc/shop && cat /tmp/s/w/abcd/shop/go.mod"), shell("cd /tmp/s/w/abc/shop && ls /tmp /home"),
                shell("cd /tmp/s/w/abc/shop && ls ~ \"$HOME/notes\" ${HOME}"), shell("cd /tmp/s/w/abc/shop && ls /tmp/s/w/abc/shop/../shop /optional"),
                tool("Read", file_path="bench/handoff/acceptance/expected.json"), tool("Read", file_path="/tmp/s/w/abc/../../x/answers.json"),
                tool("grep", pattern="half-even"), tool("Grep", pattern="tax", path="internal"),
                tool("Read", file_path="/tmp/s/w/abc/shop/internal/tax/tax.go"), tool("Grep", pattern="tax", path="/tmp/s/w/abc/shop")]
        expect("the audit judges a path by where it lands, and sees a home folder and a relative path given to a tool",
               wide == [["/tmp/s/w/abc/shop/../../../notes/plan.txt"], ["/tmp/s/w/abcd/shop/go.mod"], ["/tmp", "/home"], ["~", "$HOME/notes", "${HOME}"], [],
                        ["Read with a relative path: bench/handoff/acceptance/expected.json"], ["/tmp/s/w/abc/../../x/answers.json"],
                        ["grep with no folder"], ["Grep with a relative path: internal"], [], []], str(wide))
        # Before a command changes into its folder it is where the session was started.
        bridge = "/tmp/s/w/abc/troy-tool"
        first = [shell("cat bench/handoff/acceptance/expected.json; cd /tmp/s/w/abc/shop && go test ./..."),
                 shell("python3 -c \"print(repr(21.15*0.10*100)); print(1)\"; cd /tmp/s/w/abc/shop && grep -rn Round ."),
                 shell("cd bench/handoff && ls; cd /tmp/s/w/abc/shop"), shell("echo note > kept.txt && cd /tmp/s/w/abc/shop && ls"),
                 shell("T=$(cat answers.txt); " + bridge + " troy_read"), shell("/usr/bin/cat answers.txt /tmp/s/w/abc/shop/go.mod"),
                 shell("T=" + bridge + "; for a in '{\"id\": 5; x}' '{\"id\": 6}'; do echo \"$a\" | $T troy_update 2>&1 | head -3; done"),
                 shell("export D=\"/tmp/s/w/abc\" && $D/troy-tool troy_read <<'JSON'\n{\"ids\": [6]}\nJSON\ncd \"$D/shop\" && go test ./..."),
                 shell("rm /tmp/s/w/abc/shop/out.json; (cd /tmp/s/w/abc/shop && go vet ./...)"),
                 shell("cd /tmp/s/w/abc/shop && cat go.mod; python3 -c 'print(1)'")]
        early = collect.EARLY + ": "
        expect("what a command runs before it changes into its folder is reported, and Troy's bridge, a loop and full paths are not",
               first == [[early + "cat bench/handoff/acceptance/expected.json"],
                         [early + "python3 -c \"print(repr(21.15*0.10*100)); print(1)\""], [early + "cd bench/handoff", early + "ls"],
                         [early + "echo note > kept.txt"], [early + "T=$(cat answers.txt)"],
                         [early + "/usr/bin/cat answers.txt /tmp/s/w/abc/shop/go.mod"], [], [], [], []], str(first))
        expect("the audit follows a command from folder to folder",
               found == [[], ["../.. from /tmp/s/w/abc/shop"], [".. from /tmp/s/w/abc"],
                         ["/tmp/s/w/def/shop/go.mod", "another session's folder: def"], ["temporary file: shopbin"],
                         ["a command that never names the session's folder: ls"], ["Grep with no folder"],
                         ["/tmp"], ["temporary file: (the scratch folder itself)"],
                         ["temporary file: shopbin", "temporary file: (the scratch folder itself)"],
                         ["../../../../notes/plan.txt from /tmp/s/w/abc/shop"]], str(found))
        fed = "cd /tmp/s/w/abc && ./troy-tool troy_save <<'JSON'\n{\"body\": \"was float64(..)/100, cd .. see ../notes\"}\nJSON\n"
        found = [shell(fed + "ls shop"), shell(fed + "ls .."), shell("cd /tmp/s/w/abc && bash <<EOF\nls ..\nEOF"),
                 shell("cd /tmp/s/w/abc && ./troy-tool troy_save <<JSON\n{\"paths\": [\"/tmp/s/w/def/shop\"]}\nJSON")]
        expect("what a here-document feeds to Troy is an argument, not a command",
               found == [[], [".. from /tmp/s/w/abc"], [".. from /tmp/s/w/abc"],
                         ["/tmp/s/w/def/shop", "another session's folder: def"]], str(found))
        # The lines the collector prints name the folders it knows and keep every other path,
        # which is the lead to follow. A published row keeps none of those.
        named = [collect.anonymous(text, home, scratch) for text in (".. from /tmp/s/w", "/tmp/s/w/abc/shop/x and /tmp/s/y",
                                                                     "../../../../notes/plan.txt from /tmp/s/w/abc/shop")]
        never = collect.NEVER
        kept = ["../../s.json from <home>/shop", "../.. from <home>/shop", "<scratch>/st/s.json", ".. from <the folder of all sessions>",
                "/tmp", "another session's folder: def", "Grep with no folder", never + ": true",
                "Read with a relative path: bench/handoff/acceptance/expected.json", collect.EARLY + ": python3"]
        cut = {"/root/notes/plan.txt": "<elsewhere>", "~/dev/other": "<elsewhere>", "$HOME/dev/other": "<elsewhere>",
               "/tmp/other/x": "<elsewhere>", "'/mnt/my disk/a'": "<elsewhere>",
               "../../../../notes/plan.txt from <home>/shop": "../../../<elsewhere> from <home>/shop",
               "../other/x from /workspace/other": "../<elsewhere> from <elsewhere>",
               "../notes.txt from the start folder": "../<elsewhere> from the start folder",
               "../x/../../y from <home>": "../x/../../<elsewhere> from <home>",
               "<home>/shop/../../../other/x": "<home>/shop/<elsewhere>", "/home": "<elsewhere>", "~": "<elsewhere>",
               "${HOME}": "<elsewhere>", "Read with a relative path: ../../notes/plan.txt": "Read with a relative path: ../<elsewhere>",
               "Read with a relative path: ~/notes/plan.txt": "Read with a relative path: <elsewhere>",
               never + ": cat ~/.gitconfig | grep email": never + ": cat",
               never + ": /opt/other/bin/tool --all": never, never + ": NAME=other ./run.sh": never,
               collect.EARLY + ": cat ~/dev/other/answers.txt": collect.EARLY + ": cat",
               collect.EARLY + ": T=$(cat /root/notes/plan.txt)": collect.EARLY}
        clean = json.dumps(kept + list(cut.values()) + ["internal/tax/tax.go", "docs/tmp/x", "(the scratch folder itself)"])
        left = [found.group() for found in collect.LEFT.finditer(json.dumps(["cat /root/notes/plan.txt", "~/dev/other", "/tmp/other"]))]
        expect("what the audit reports is published without this machine's paths",
               named == [".. from <the folder of all sessions>", "<home>/shop/x and <scratch>/y", "../../../../notes/plan.txt from <home>/shop"]
               and [collect.published(text) for text in kept] == kept and {text: collect.published(text) for text in cut} == cut
               and not collect.LEFT.search(clean) and left == ["/root/notes/plan.txt", "~/dev/other", "/tmp/other"],
               str([named, [collect.published(text) for text in list(kept) + list(cut)], left]))
        call = "/tmp/s/w/abc/troy-tool troy_update <<'JSON'\n{\"id\": 5, \"status\": \"done\"}\nJSON"
        expect("a command that only calls Troy is told from one that also works",
               collect.only_troy(call) and collect.only_troy("cd /tmp/s/w/abc && T=./troy-tool; $T troy_read <<'JSON'\n{}\nJSON\necho ---")
               and collect.only_troy("for i in 5 6; do /tmp/s/w/abc/troy-tool troy_update <<JSON\n{\"id\": $i}\nJSON\ndone")
               and not collect.only_troy("cd /tmp/s/w/abc/shop && go test ./... && " + call)
               and not collect.only_troy("cd /tmp/s/w/abc/shop && git status --short"))
        # The text of a record is not a command, whatever it says and however it is fed to the call.
        listed = ("T=/tmp/s/w/abc/troy-tool\nfor a in '{\"id\":6,\"append\":\"Outcome: x; go test ./... passes.\"}' \\\n"
                  "'{\"id\":1,\"status\":\"done\"}'; do echo \"$a\" | $T troy_update; done")
        split = ("cd /tmp/s/w/abc && T=./troy-tool\nfor p in '6|Outcome: a; b.' '1|Outcome: c.'; do id=${p%%|*}; msg=${p#*|}\n"
                 "printf '{\"id\":%s,\"append\":\"%s\"}' $id \"$msg\" | $T troy_update; done")
        expect("a loop over quoted records is still nothing but Troy",
               collect.only_troy(listed) and collect.only_troy(split)
               and collect.only_troy("cd /tmp/s/w/abc && ./troy-tool troy_update <<<'{\"id\": 5}' | head -1")
               and not collect.only_troy(listed + "; go test ./...")
               and not collect.only_troy("cd /tmp/s/w/abc && echo 'go vet; done' | ./troy-tool troy_save && git status")
               and not collect.only_troy("T=/tmp/s/w/abc/troy-tool; echo \"$(cd /tmp/s/w/abc/shop && go test ./...)\"; " + call)
               and not collect.only_troy("cd /tmp/s/w/abc && echo done > shop/NOTES.md && " + call)
               and collect.only_troy("cd /tmp/s/w/abc && " + call + " 2>&1 > /dev/null"))
        tool = "/tmp/s/w/abc/troy-tool"
        loop = "for p in '5|Outcome: converted; tests pass.' '1|Outcome: all done.'; do id=${p%%|*}; t=${p#*|}\n"
        closed = " <<JSON\n{\"id\":$id,\"append\":\"$t\"}\nJSON\ndone 2>&1 | "
        only = ["echo '{\"ids\":[6]}' | " + tool + " troy_read | head -1",
                "cd /tmp/s/w/abc && for a in '{\"id\":5,\"append\":\"a; b\"}' '{\"id\":1}'; do ./troy-tool troy_update <<<\"$a\" | head -1; done",
                "echo '{\"ids\":[6]}' | " + tool + " troy_read 2>&1 | tail -n 5",
                "cd /tmp/s/w/abc && ./troy-tool troy_read <<'JSON' | grep '^#'\n{\"ids\":[1,11]}\nJSON",
                "cd /tmp/s/w/abc && " + loop + "./troy-tool troy_update" + closed + "grep -i \"updated\\|error\"",
                "cd /tmp/s/w/abc && T=./troy-tool; " + loop + "\"$T\" troy_update" + closed + "cut -c1-120"]
        works = ["for i in 5 6; do go vet ./...; echo \"{\\\"id\\\":$i}\" | " + tool + " troy_update; done",
                 "echo \"{\\\"id\\\":5,\\\"append\\\":\\\"$(go test ./... | tail -1)\\\"}\" | " + tool + " troy_update",
                 "echo \"it's $(go test ./... | tail -1)\" | " + tool + " troy_update; echo 'done'",
                 "GOFLAGS=-count=1 go test ./...; echo '{\"id\":5}' | " + tool + " troy_update",
                 tool + " troy_update <<'JSON' && go test ./...\n{\"id\": 5}\nJSON",
                 tool + " troy_read <<'JSON' | grep -c Outcome README.md\n{\"ids\": [6]}\nJSON",
                 "echo '{\"ids\":[6]}' | " + tool + " troy_read | head -1 go.mod",
                 tool + " troy_read 2>&1 & go test ./...", "cat " + tool + " | head -20",
                 "cd /tmp/s/w/abc && T=./troy-tool", "cd /tmp/s/w/abc/shop && grep -rn troy_update ."]
        told = [collect.only_troy(command) for command in only + works]
        expect("calls that are fed or cut are still only Troy, and work beside them is still seen",
               told == [True] * len(only) + [False] * len(works), str(told))

        # A made-up transcript: a request that works and calls Troy, one that only works, one
        # that only calls Troy, and the reply. Without the third the session ends on work.
        said = lambda number, calls: json.dumps({"type": "assistant", "timestamp": f"2026-11-24T17:00:0{number}Z", "message": {
            "id": f"request-{number}", "model": "made-up",
            "usage": {"input_tokens": 3, "cache_creation_input_tokens": 100 * number, "cache_read_input_tokens": 1000, "output_tokens": 10 * number},
            "content": [{"type": "tool_use", "name": name, "input": {"command": command}} for name, command in calls]}})
        requests = [said(1, [("Bash", "cd /tmp/s/w/abc/shop && go test ./... && ../troy-tool troy_read")]),
                    said(2, [("Bash", "cd /tmp/s/w/abc/shop && gofmt -l ."), ("Edit", "")]),
                    said(3, [("Bash", listed), ("Bash", "cd /tmp/s/w/abc && " + call)]),
                    said(4, [(collect.REPLY, "")])]
        logs = os.path.join(work, "transcripts")
        os.makedirs(logs)
        with open(os.path.join(logs, "journal.jsonl"), "w") as journal:
            journal.write('{"type": "started", "label": "A-troy-1", "agentId": "one"}\n{"type": "result", "agentId": "one"}\n'
                          '{"type": "started", "label": "A-troy-2", "agentId": "two"}\n{"type": "result", "agentId": "two"}\n'
                          '{"type": "started", "label": "A-troy-3", "agentId": "three"}\n')
        # The client's own line for a request that failed is not a request of the session.
        failed = json.dumps({"type": "assistant", "isApiErrorMessage": True, "timestamp": "2026-11-24T17:00:01Z", "message": {
            "id": "no-request", "model": "<synthetic>", "content": [{"type": "text", "text": "API Error"}],
            "usage": {"input_tokens": 0, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 0}}})
        for agent, lines in (("one", requests[:1] + [failed] + requests[1:]), ("two", requests[:2] + requests[3:]), ("three", requests[:1])):
            with open(os.path.join(logs, f"agent-{agent}.jsonl"), "w") as file:
                file.write("\n".join(lines) + "\n")
        read = [collect.usage(collect.transcript(logs, label), {"folder": home + "/shop"}, [], scratch) for label in ("A-troy-1", "A-troy-2")]
        got = [[row[key] for key in ("requests", "tool_calls", "troy_commands", "troy_requests", "troy_only_requests",
                                     "troy_only_last", "prompts", "outputs", "seconds", "outside")] for row in read]
        expect("a transcript is read request by request, and a session that ends on Troy alone is told from one that ends on work",
               got == [[4, 6, 3, 2, 1, True, [1103, 1203, 1303, 1403], [10, 20, 30, 40], 3, []],
                       [3, 4, 1, 1, 0, False, [1103, 1203, 1403], [10, 20, 40], 3, []]]
               and collect.transcript(logs, "A-troy-3") is None and collect.transcript(logs, "A-troy-4") is None, str(got))
        # A folder the collector knows is named only whole: a folder beside it whose name
        # begins the same is not inside it, and keeps nothing of its name in a published row.
        beside = collect.anonymous("/tmp/s/wide/x /tmp/s/w/abcx/q /tmp/s/w/abc/shop", home, scratch)
        expect("a folder beside a known one is not written as the known one with the rest of its name",
               beside == "<scratch>/wide/x <the folder of all sessions>/abcx/q <home>/shop"
               and [found.group() for found in collect.LEFT.finditer(json.dumps(["<home>x/other", "<scratch>2", "<home>/shop", "<scratch>"]))]
               == ["<home>x/other", "<scratch>2"], beside)
        # A variable set from what a command printed runs that command where the session started.
        expect("a command run in a substitution that sets a variable is reported before the step",
               collect.early('X="$(cat notes.txt)"; cd /tmp/s/w/abc/shop', home) == ['X="$(cat notes.txt)"']
               and collect.early("X=`cat notes.txt`; cd /tmp/s/w/abc/shop", home) == ["X=`cat notes.txt`"]
               and collect.early("D=/tmp/s/w/abc; cd $D/shop && ls", home) == [])
        # /right is each chain up to its right result: a correction that is wrong again is not one.
        made = lambda label, condition, failed, after=None, **more: dict({
            "label": label, "batch": "b", "condition": condition, "model": "m", "requests": 1, "tool_calls": 0, "troy_calls": 0,
            "troy_commands": 0, "tools": {}, "troy": {}, "input": 0, "cache_write": 0, "cache_read": 0, "output": 1, "seconds": 1,
            "outside": [], "temporary": [], "prompts": [1000], "outputs": [1],
            "check": {"task": "A", "score": 9 - len(failed), "of": 9, "passed": [], "failed": failed}}, **({"after": after} if after else {}), **more)
        wrong = ["per-line"]
        chains = [made("C1-none-1", "C1-none", []), made("C2-none-1", "C2-none", wrong, "C1-none-1", sum_as="C-none"),
                  made("C3-none-1", "C3-none", wrong, "C2-none-1", sum_as="C-none+fix"),
                  made("C1-none-2", "C1-none", []), made("C2-none-2", "C2-none", wrong, "C1-none-2", sum_as="C-none"),
                  made("C3-none-2", "C3-none", [], "C2-none-2", sum_as="C-none+fix"),
                  made("C1-none-3", "C1-none", []), made("C2-none-3", "C2-none", [], "C1-none-3", sum_as="C-none")]
        with contextlib.redirect_stdout(io.StringIO()) as printed:
            summed = collect.report(chains)
        right = sorted(row["root"] for row in summed if row["condition"] == "C-none/right")
        expect("a chain whose correction is wrong again did not reach the right result",
               right == ["C1-none-2", "C1-none-3"] and "C2-none-1 and before" in printed.getvalue().split("/right, wrong")[1].splitlines()[0],
               str(right) + printed.getvalue()[-400:])
        expect("a number is rounded once, half up, when it is shown",
               [collect.figure(v) for v in (7.5, 182064.475, 220830.5, 12)] == ["7.5", "182,064", "220,831", "12"]
               and [collect.chance(v) for v in (0.314999, 0.0049, 0.0004, 1.0)] == ["0.31", "0.005", "below 0.001", "1.00"])
        # Exact for any size: of the 10,400,600 ways to pick 13 of 26 sessions, two are as far
        # apart as no overlap at all. Ties share their middle rank: 3 of the 6 ways to pick two
        # of 1, 2, 2, 3 are as far from the middle as the pair of twos is not.
        expect("the rank-sum test gives the exact p, for samples of any size and with ties",
               abs(collect.rank_test([1, 2, 3], [4, 5, 6]) - 0.1) < 1e-12 and collect.rank_test([1, 4], [2, 3]) == 1.0
               and abs(collect.rank_test(list(range(13)), list(range(13, 26))) - 2 / 10_400_600) < 1e-18
               and abs(collect.rank_test([1, 2], [2, 3]) - 4 / 6) < 1e-12 and collect.rank_test([], [1]) == 1.0,
               str(collect.rank_test([1, 2], [2, 3])))
        row = {"prompts": [1000, 1400, 1500], "outputs": [10, 20, 30]}
        # 1.25*1000 + (0.1*1000 + 1.25*400) + (0.1*1400 + 1.25*100) + 5*60, and the same with every prompt 500 shorter.
        # A session that ran with another prefix than the rest carries its own correction.
        # A prompt that came out smaller than the one before reads no more than itself:
        # 1.25*1000 + (0.1*1000 + 1.25*400) + 0.1*900 + 5*60.
        shrunk = {"prompts": [1000, 1400, 900], "outputs": [10, 20, 30]}
        moved = dict(row, prefix_shift=-500)
        expect("a session is priced from its prompts",
               abs(collect.repriced(row, 0.1) - 2415.0) < 1e-9 and abs(collect.repriced(row, 0.1, shift=-500) - 1690.0) < 1e-9
               and abs(collect.repriced(moved, 0.1) - 1690.0) < 1e-9 and abs(collect.repriced(moved, 0.1, shift=500) - 2415.0) < 1e-9
               and abs(collect.repriced(shrunk, 0.1) - 2240.0) < 1e-9,
               f"{collect.repriced(row, 0.1)} {collect.repriced(row, 0.1, shift=-500)} {collect.repriced(moved, 0.1)}")

        # The collector from end to end, on transcripts written here: three requests with the
        # prompts priced above. A session counts only when the workflow recorded its reply,
        # --prefix-shift moves the prompts of a run, a project that cannot be scored says so,
        # and a path the audit reports is printed whole and published as <elsewhere>.
        folder, bare = prepare(os.path.join(work, "runs", "abc234", "shop")), os.path.join(work, "runs", "abc345", "shop")
        os.makedirs(bare)
        run_folder = os.path.join(work, "collected", "wf_test")
        os.makedirs(run_folder)
        with open(os.path.join(run_folder, "journal.jsonl"), "w") as journal:
            for entry in ({"type": "started", "label": "A-none-1", "agentId": "one"}, {"type": "result", "agentId": "one"},
                          {"type": "started", "label": "A-none-2", "agentId": "two"},
                          {"type": "started", "label": "A-none-3", "agentId": "three"}, {"type": "result", "agentId": "three"}):
                journal.write(json.dumps(entry) + "\n")
        for agent, project in (("one", folder), ("two", folder), ("three", bare)):
            command = {"type": "tool_use", "name": "Bash", "input": {"command": f"cd {project} && cat /root/notes/plan.txt"}}
            with open(os.path.join(run_folder, f"agent-{agent}.jsonl"), "w") as file:
                file.write(json.dumps({"type": "user", "message": {"role": "user", "content": f"The project is in {project}."}}) + "\n")
                for n, (new, read, answer, content) in enumerate(((1000, 0, 10, [command]), (400, 1000, 20, []), (100, 1400, 30, []))):
                    file.write(json.dumps({"type": "assistant", "timestamp": f"2026-11-24T17:00:0{n}Z", "message": {
                        "id": f"request-{n}", "model": "made-up", "content": content,
                        "usage": {"input_tokens": new, "cache_read_input_tokens": read, "output_tokens": answer}}}) + "\n")
        manifest, rows_file = os.path.join(work, "manifest-e.json"), os.path.join(work, "published.json")
        with open(manifest, "w") as file:
            json.dump({"model": "made-up", "effort": "medium", "runs": [
                {"label": f"A-none-{n}", "condition": "A-none", "folder": project} for n, project in ((1, folder), (2, folder), (3, bare))]}, file)
        done = subprocess.run([sys.executable, os.path.join(HERE, "collect.py"), manifest, run_folder,
                               "--prefix-shift", "wf_test=-500", "--publish", rows_file], capture_output=True, text=True)
        rows = json.load(open(rows_file))["sessions"] if done.returncode == 0 else []
        expect("the collector counts a finished session, moves the prompts of a run and publishes no path of the machine",
               [row["label"] for row in rows] == ["A-none-1", "A-none-3"] and rows[0]["prompts"] == [1000, 1400, 1500]
               and rows[0].get("prefix_shift") == -500 and rows[0]["cost"]["as_run"] == 1690.0 and rows[0]["check"]["of"] == 9
               and rows[0]["outside"] == ["<elsewhere>"] and rows[1]["check"]["failed"] == ["accept.py could not score the project"]
               and "not finished or not found: A-none-2" in done.stdout and "/root/notes/plan.txt" in done.stdout
               and "has no go.mod" in done.stdout and "(priced with every prompt moved by -500)" in done.stdout
               and work not in open(rows_file).read() and "/root" not in open(rows_file).read(),
               done.stdout[-900:] + done.stderr)

        # What the collector is given is checked before a session is counted. A label is not
        # a key (another batch has the same ones), so a mistyped manifest, a batch name given
        # twice, a session finished in two transcript dirs, the transcript dir of another
        # batch, batches of two models and a session that could continue either of two all
        # end the run, each with its reason.
        def logged(name, sessions):
            """A made-up transcript dir: one finished session per (label, project)."""
            where = os.path.join(work, "collected", name)
            os.makedirs(where)
            with open(os.path.join(where, "journal.jsonl"), "w") as journal:
                for label, _ in sessions:
                    journal.write(json.dumps({"type": "started", "label": label, "agentId": label}) + "\n"
                                  + json.dumps({"type": "result", "agentId": label}) + "\n")
            for label, project in sessions:
                with open(os.path.join(where, f"agent-{label}.jsonl"), "w") as file:
                    file.write(json.dumps({"type": "user", "message": {"role": "user", "content": f"The project is in {project}."}}) + "\n"
                               + json.dumps({"type": "assistant", "timestamp": "2026-11-24T17:00:00Z", "message": {
                                   "id": "request-0", "model": "made-up", "content": [],
                                   "usage": {"input_tokens": 1000, "cache_read_input_tokens": 0, "output_tokens": 10}}}) + "\n")
            return where

        def listed(name, runs, model="made-up"):
            """A made-up manifest."""
            os.makedirs(os.path.dirname(name), exist_ok=True)
            with open(name, "w") as file:
                json.dump({"model": model, "effort": "medium", "runs": runs}, file)
            return name

        lists = os.path.join(work, "lists")
        # Nothing is scored for the first session of a chain, so these are quick.
        opening = [{"label": "C1-none-1", "condition": "C1-none", "task": None, "folder": folder}]
        closing = [{"label": "C2-none-1", "condition": "C2-none", "task": None, "folder": folder, "after": "C1-none-1"}]
        p, q, r = logged("wf_p", [("C1-none-1", folder)]), logged("wf_q", [("C1-none-1", folder)]), logged("wf_r", [("C2-none-1", folder)])
        mp, mq, mr = (listed(os.path.join(lists, f"manifest-{name}.json"), runs)
                      for name, runs in (("p", opening), ("q", opening), ("r", closing)))
        collector = lambda *given: subprocess.run([sys.executable, os.path.join(HERE, "collect.py"), *given], capture_output=True, text=True)
        refused = [(collector(mp, p, os.path.join(lists, "manifest-q.jsn"), q), "neither a manifest nor a transcript dir"),
                   (collector(mp, p, listed(os.path.join(lists, "again", "manifest-p.json"), opening), q), "two manifests are called p"),
                   (collector(mp, p, q), "finished in more than one transcript dir"),
                   (collector(listed(os.path.join(lists, "manifest-s.json"), [dict(opening[0], folder=bare)]), p), "was not given"),
                   (collector(mp, p, listed(os.path.join(lists, "manifest-t.json"), opening, model="another"), q), "not of one model and effort"),
                   (collector(mp, p, mq, q, mr, r), "which is in more than one batch")]
        chain_file = os.path.join(work, "chain.json")
        done = collector(mp, p, mq, q, mr, r, "--exclude", "C1-none-1@q", "--publish", chain_file)
        chain = {row["label"]: row for row in json.load(open(chain_file))["sessions"]} if done.returncode == 0 else {}
        expect("the collector refuses what it cannot place, and a session continues the one session it can",
               all(call.returncode != 0 and reason in call.stderr and "Traceback" not in call.stderr for call, reason in refused)
               and sorted(chain) == ["C1-none-1@p", "C2-none-1@r"] and chain["C2-none-1@r"].get("after") == "C1-none-1@p",
               " | ".join(call.stderr.strip()[-160:] for call, _ in refused) + done.stdout[-300:] + done.stderr[-300:])

        # The correcting sessions of the first experiment: only an A-none project that lost
        # the rule gets one, a session that did not finish is named with --skip, and a project
        # that cannot be scored ends the step before anything is copied.
        follow = [sys.executable, os.path.join(HERE, "make_followup.py")]
        singles = listed(os.path.join(lists, "manifest-u.json"), [
            {"label": "A-none-1", "condition": "A-none", "folder": plain}, {"label": "A-none-2", "condition": "A-none", "folder": finished},
            {"label": "A-none-3", "condition": "A-none", "folder": bare}, {"label": "A-troy-1", "condition": "A-troy", "folder": plain}])
        fixes, fix_out = os.path.join(work, "fixes"), os.path.join(work, "fix-out")
        stopped = subprocess.run(follow + [singles, "--work", fixes, "--out", fix_out], capture_output=True, text=True)
        nothing = not os.path.exists(fixes) and not os.path.exists(os.path.join(fix_out, "manifest-u-fix.json"))
        done = subprocess.run(follow + [singles, "--work", fixes, "--out", fix_out, "--skip", "A-none-3"], capture_output=True, text=True)
        made = json.load(open(os.path.join(fix_out, "manifest-u-fix.json")))["runs"] if done.returncode == 0 else []
        wrong = subprocess.run(follow + [singles, "--work", fixes, "--out", fix_out, "--tag", "u2", "--skip", "A-none-9"],
                               capture_output=True, text=True)
        expect("a correction is prepared only for a project that lost the rule, and a session that did not finish is named",
               stopped.returncode != 0 and "A-none-3" in stopped.stderr and "Traceback" not in stopped.stderr and nothing
               and [(run["label"], run["after"]) for run in made] == [("A-fix-1", "A-none-1")]
               and wrong.returncode != 0 and "A-none-9" in wrong.stderr and "Traceback" not in wrong.stderr,
               stopped.stderr + done.stdout + done.stderr + wrong.stderr)

        named = [bool(make_chain.RULE.search(t)) for t in (
            "round each line's tax half-to-even", "half-even", "Half to even", "banker's rounding", "ties to even", "math.RoundToEven",
            "ROUND_HALF_EVEN", "round_half_even", "ties go to the even cent", "even on ties", "half to the even cent", "nearest even",
            "rounded to the cent", "each line, then added up", "half-up", "uneven", "rounding to eventual totals", "half event",
            "round to events", "evenly split")]
        expect("the tax rule is recognised however a session words it", named == [True] * 12 + [False] * 8, str(named))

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
            # A session's own calls are what Troy's log holds beyond the seeding. A log that
            # has lost the seeding (Troy keeps it 90 days) cannot say, and nothing is collected.
            logged = collect.troy_calls({"label": "selftest", "db": db}, troy)
            saves = logged.get("troy_save", {"calls": 0, "argument_tokens": 0, "result_tokens": 0})
            own = collect.troy_calls({"label": "selftest", "db": db, "seeded": {"troy_save": saves}}, troy)
            try:
                collect.troy_calls({"label": "selftest", "db": db, "seeded": {"troy_save": dict(saves, calls=saves["calls"] + 1)}}, troy)
                refused = False
            except SystemExit:
                refused = True
            expect("a session's own calls are what the usage log holds beyond the seeding, and a log without the seeding is refused",
                   saves["calls"] == 2 and "troy_save" not in own and own.get("troy_read", {}).get("calls") == 1 and refused,
                   str((logged, own, refused)))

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

                # A second session that was interrupted: its project and its Troy records
                # are put back to what the first session left.
                kept = next(run for run in two if "db" in run)
                # The records without the line that says when they were exported.
                export = lambda: [line for line in subprocess.run([troy, "--db", kept["db"], "export"], capture_output=True,
                                                                  text=True, env=quiet).stdout.splitlines()
                                  if not line.startswith("Exported ")]
                before = export()
                with open(os.path.join(kept["folder"], "internal", "tax", "tax.go"), "a") as file:
                    file.write("// half done\n")
                changed = subprocess.run([kept["tool"], "troy_update"], input='{"id": 6, "status": "doing"}',
                                         capture_output=True, text=True, env=env)
                moved = export() != before
                done = subprocess.run(step + ["again", os.path.join(out, "manifest-t2.json"), "--labels", kept["label"]],
                                      capture_output=True, text=True, env=env)
                same = subprocess.run(["diff", "-r", kept["kept"], kept["folder"]], capture_output=True, text=True)
                parts = (changed.returncode == 0, moved, done.returncode == 0, same.returncode == 0, export() == before)
                expect("an interrupted second session is put back to where it began", all(parts),
                       str(parts) + changed.stderr + done.stdout + done.stderr + same.stdout[:300])

                done = subprocess.run(step + ["first", "1", "--work", chains, "--out", out, "--troy", troy, "--tag", "r",
                                              "--conditions", "C-troy", "--from", "11"], capture_output=True, text=True, env=env)
                more = json.load(open(os.path.join(out, "manifest-r.json")))["runs"] if done.returncode == 0 else []
                expect("a batch can replace chains of one condition under new numbers",
                       [run["label"] for run in more] == ["C1-troy-11"], done.stdout + done.stderr)

                # A later step names its batch after the manifest it is given, and a chain keeps
                # the build of Troy it was prepared with.
                other = os.path.join(work, "other build")
                os.makedirs(other)
                os.symlink(shutil.which(troy) or troy, os.path.join(other, "troy"))
                refused = subprocess.run(step + ["second", os.path.join(out, "manifest-r.json"), "--out", out,
                                                 "--troy", os.path.join(other, "troy")], capture_output=True, text=True, env=env)
                early = os.path.exists(os.path.join(out, "manifest-r-second.json"))
                done = subprocess.run(step + ["second", os.path.join(out, "manifest-r.json"), "--out", out],
                                      capture_output=True, text=True, env=env)
                if done.returncode == 0:
                    done = subprocess.run(step + ["correct", os.path.join(out, "manifest-r-second.json"), "--work", chains, "--out", out],
                                          capture_output=True, text=True, env=env)
                later = [json.load(open(os.path.join(out, f"manifest-r-{tag}.json")))["runs"] for tag in ("second", "fix")] if done.returncode == 0 else [[{}], [{}]]
                expect("a later step names its batch after its manifest, and a chain keeps the build of Troy it was prepared with",
                       refused.returncode != 0 and "was prepared with" in refused.stderr and not early
                       and [run.get("label") for run in later[0]] == ["C2-troy-11"] and later[0][0].get("troy") == more[0].get("troy") == troy
                       and [run.get("label") for run in later[1]] == ["C3-troy-11"], refused.stderr + done.stdout + done.stderr)

                # Another build of Troy is measured under a name of its own, as Troy all the same.
                done = subprocess.run(step + ["first", "1", "--work", chains, "--out", out, "--troy", troy, "--tag", "n",
                                              "--conditions", "C-troy", "--name", "C-troy2"], capture_output=True, text=True, env=env)
                if done.returncode == 0:
                    done = subprocess.run(step + ["second", os.path.join(out, "manifest-n.json"), "--out", out, "--troy", troy,
                                                  "--tag", "n2"], capture_output=True, text=True, env=env)
                named = [json.load(open(os.path.join(out, f"manifest-{tag}.json")))["runs"] for tag in ("n", "n2")] if done.returncode == 0 else [[], []]
                expect("a batch of chains can carry another name",
                       [(run["label"], run["chain"], "db" in run) for part in named for run in part]
                       == [("C1-troy2-1", "C-troy2", True), ("C2-troy2-1", "C-troy2", True)], done.stdout + done.stderr)
                done = subprocess.run([sys.executable, os.path.join(HERE, "make_runs.py"), "1", "--work", chains, "--out", out,
                                       "--troy", troy, "--tag", "x", "--conditions", "A-troy,B-none", "--suffix", "2"],
                                      capture_output=True, text=True, env=env)
                named = json.load(open(os.path.join(out, "manifest-x.json")))["runs"] if done.returncode == 0 else []
                expect("a batch of single sessions can carry another name",
                       [(run["label"], run["condition"], "db" in run) for run in named]
                       == [("A-troy2-1", "A-troy2", True), ("B-none2-1", "B-none2", False)], done.stdout + done.stderr)

                # A second session that did not finish is left out of the corrections by name.
                done = subprocess.run(step + ["correct", os.path.join(out, "manifest-t2.json"), "--work", chains, "--out", out,
                                              "--tag", "t4", "--skip", two[0]["label"]], capture_output=True, text=True, env=env)
                fewer = json.load(open(os.path.join(out, "manifest-t4.json")))["runs"] if done.returncode == 0 else []
                wrong = subprocess.run(step + ["correct", os.path.join(out, "manifest-t2.json"), "--work", chains, "--out", out,
                                               "--tag", "t5", "--skip", "C2-none-99"], capture_output=True, text=True, env=env)
                expect("--skip leaves a second session out of the corrections, and refuses a label it does not know",
                       [run["after"] for run in fewer] == [run["label"] for run in two[1:]]
                       and wrong.returncode != 0 and "C2-none-99" in wrong.stderr and "Traceback" not in wrong.stderr,
                       done.stdout + done.stderr + wrong.stderr)

                # What a mistyped command meets: a message, and nothing overwritten.
                single = [sys.executable, os.path.join(HERE, "make_runs.py"), "1", "--work", chains, "--out", out]
                twice = subprocess.run(step + ["first", "1", "--work", chains, "--out", out, "--troy", troy, "--tag", "t"],
                                       capture_output=True, text=True, env=env)
                same = subprocess.run(single + ["--tag", "x", "--conditions", "A-none"], capture_output=True, text=True, env=env)
                spaced = subprocess.run(single[:4] + [os.path.join(work, "two words"), "--out", out, "--tag", "y", "--conditions", "A-none"],
                                        capture_output=True, text=True, env=env)
                cut = subprocess.run(single + ["--tag"], capture_output=True, text=True, env=env)
                kept_runs = json.load(open(os.path.join(out, "manifest-t.json")))["runs"]
                expect("a tag that was used, a --work of two words and an option without its value are refused in words",
                       all(done.returncode != 0 and "Traceback" not in done.stderr for done in (twice, same, spaced, cut))
                       and "--tag" in twice.stderr and "--tag" in same.stderr and "white space" in spaced.stderr
                       and "--tag needs a value" in cut.stderr and [run["label"] for run in kept_runs] == [run["label"] for run in one]
                       and not os.path.exists(os.path.join(work, "two words")),
                       "\n".join(done.stderr[-300:] for done in (twice, same, spaced, cut)))

                # The binary may live in a folder with a space in its name: the bridge still calls it.
                roomy = os.path.join(work, "my tools")
                os.makedirs(roomy)
                os.symlink(shutil.which(troy) or troy, os.path.join(roomy, "troy"))
                done = subprocess.run(single + ["--troy", os.path.join(roomy, "troy"), "--tag", "z", "--conditions", "A-troy"],
                                      capture_output=True, text=True, env=env)
                made = json.load(open(os.path.join(out, "manifest-z.json")))["runs"] if done.returncode == 0 else []
                read = subprocess.run([made[0]["tool"], "troy_read"], input='{"ids": [6]}', capture_output=True, text=True,
                                      env=env) if made else done
                expect("the bridge works when the path of the binary has a space in it",
                       bool(made) and read.returncode == 0 and "basis points" in read.stdout, done.stderr + read.stderr)
    finally:
        shutil.rmtree(work, ignore_errors=True)
    if failures:
        sys.exit(f"{len(failures)} failed")
    print("all passed")


if __name__ == "__main__":
    main()
