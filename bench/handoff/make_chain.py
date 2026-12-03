#!/usr/bin/env python3
"""Prepares the two-session chains: the benchmark's second experiment, in which nobody writes
the handoff for the sessions.

    python3 make_chain.py first <replicates> --work DIR --out DIR [--troy BINARY]
                          [--model sonnet] [--effort medium] [--tag c1] [--conditions C-troy,...] [--from 1]
                          [--name C-troy2]
    python3 make_chain.py second <manifest of the first sessions> --out DIR [--tag TAG]
    python3 make_chain.py correct <manifest of the second sessions> --work DIR --out DIR [--tag TAG] [--skip LABEL,...]
    python3 make_chain.py again <manifest of the second sessions> --labels C2-none-4,...

The first session is asked for the next step of the migration only (the cart totals), and
the user tells it in passing what was found out about tax (conditions/task-first.txt). The
second session, a fresh one in the project the first left behind, is asked to continue and
finish (conditions/task-a.txt). Whether the tax rule reaches it is up to what the first
session did with it.

Conditions:
  C-none  nothing but the tasks
  C-file  the project's CLAUDE.md tells agents to keep a HANDOFF.md
          (conditions/project-instructions.md); both sessions are given it the way a client
          loads project instructions
  C-troy  Troy is connected in both sessions. Its database starts with the records from
          before the tax rule was decided (seed.py --before-decision)

`first` makes the project folders and the prompts of the first sessions (labels C1-...).
--conditions and --from (the number of the first replicate) make a batch that replaces
chains of an earlier one. --name gives the chains of a batch of one condition another name,
so that another build of Troy can be measured next to the first (C-troy2).

`second`, run when those have finished, keeps a copy of each project as the first session
left it (under --out, for Troy with its database), notes where the rule can be found in it,
and writes the prompts of the second sessions (labels C2-...), for Troy with the
session-start text the database gives at that moment. A chain keeps the build of Troy it was
prepared with: `second` reads it from the manifest and refuses a --troy that names another.

`correct`, run when the second sessions have finished, prepares a correcting session (labels
C3-..., conditions/task-fix.txt) for every chain whose result does not keep the rule, in a
copy of its project; --skip names second sessions that did not finish.

`again` puts the projects of the named second sessions back to those copies, so that a
session that was interrupted can be started once more from where it began.

Each step writes manifest-<tag>.json and workflow-<tag>.js to --out, in the form of
make_runs.py, and collect.py takes the manifests in the order of the steps. `second` and
`correct` name their batch after the manifest they are given unless --tag says otherwise:
manifest-c1.json gives c1-second, and that gives c1-fix. A tag that is taken is refused.
"""

import json
import os
import random
import re
import shutil
import sqlite3
import subprocess
import sys

from make_runs import LOG_DAYS, lost_the_rule, new_batch, new_home, reader, run, tag_of, text, work_folder, workflow, wrapper
from prepare import prepare

HERE = os.path.dirname(os.path.abspath(__file__))
CONDITIONS = ("C-none", "C-file", "C-troy")
# Words that name the tax rule, in whatever a session leaves behind: prose, or the names
# code gives it (math.RoundToEven, ROUND_HALF_EVEN). Not words that only begin like it.
RULE = re.compile(r"(?:half[-_ ]?(?:to[-_ ]?)?(?:the[- ])?even|(?:ties?|round(?:ed|ing|s)?)[-_ ]?(?:go(?:es)?[- ])?to[-_ ]?(?:the[- ])?even"
                  r"|nearest even)(?![a-z])|banker|even on (?:a )?ties?", re.I)


def stats(troy, db):
    done = subprocess.run([troy, "--db", db, "stats", "--json", "--days", LOG_DAYS], capture_output=True, text=True,
                          check=True, env={**os.environ, "TROY_USAGE": "off"})
    return {t["name"]: {k: t[k] for k in ("calls", "argument_tokens", "result_tokens")} for t in json.loads(done.stdout)["tools"]}


def bridge(home, folder, db, troy, agent, name="troy-tool"):
    """The session's own copy of the shell bridge and the wrapper that calls it."""
    script = os.path.join(home, "troy_tool.py")
    if not os.path.exists(script):
        shutil.copyfile(os.path.join(HERE, "troy_tool.py"), script)
    return wrapper(os.path.join(home, name), script, troy, db, folder, agent)


def troy_block(tool, troy, db, folder):
    """Troy as a client presents it when a session starts in the folder now."""
    state = subprocess.run([troy, "--db", db, "context", "--quiet"], input='{"source":"startup"}',
                           capture_output=True, text=True, cwd=folder, check=True).stdout.rstrip("\n")
    if not state:
        sys.exit(f"{folder}: the session-start hook printed nothing")
    hello = json.loads(run([tool, "--handshake"]))
    tools = {t["name"]: t for t in hello["tools"]}
    loaded = "\n".join(json.dumps({"name": n, "description": tools[n]["description"], "inputSchema": tools[n]["inputSchema"]})
                       for n in ("troy_save", "troy_update"))
    deferred = ", ".join(n for n in tools if n not in ("troy_save", "troy_update"))
    return text("troy-block.txt").format(instructions=hello["instructions"].strip(), loaded=loaded, deferred=deferred,
                                         tool=tool, state=state), state


def rule_block(folder):
    return text("rule-block.txt").format(dir=folder, rule=text("project-instructions.md"))


def write(out, tag, model, effort, runs):
    os.makedirs(out, exist_ok=True)
    with open(os.path.join(out, f"manifest-{tag}.json"), "w") as manifest:
        json.dump({"model": model, "effort": effort, "runs": runs}, manifest, indent=1)
    path = os.path.join(out, f"workflow-{tag}.js")
    with open(path, "w") as file:
        file.write(workflow(runs, model, effort))
    print(path)
    print(f"{len(runs)} sessions")


def first(args, option):
    if not args[0].isdigit():
        sys.exit("first takes the number of chains of each condition")
    replicates = int(args[0])
    work, out = work_folder(option("--work")), os.path.abspath(option("--out"))
    troy = option("--troy", "troy")
    troy = os.path.abspath(troy) if os.sep in troy else troy
    model, effort, tag = option("--model", "sonnet"), option("--effort", "medium"), option("--tag", "c1")
    new_batch(out, tag)
    conditions = tuple(option("--conditions").split(",")) if option("--conditions") else CONDITIONS
    unknown = [c for c in conditions if c not in CONDITIONS]
    if unknown:
        sys.exit("unknown condition: " + ", ".join(unknown))
    start = int(option("--from", "1"))
    renamed = option("--name")
    if renamed and (len(conditions) != 1 or not re.fullmatch(r"C-\w+", renamed)):
        sys.exit("--name takes a name like C-troy2 and a batch of one condition")
    random.seed(tag)
    os.makedirs(work, exist_ok=True)
    runs = []
    for replicate in range(start, start + replicates):
        for condition in conditions:
            kind = condition[2:]  # what the sessions are given
            shown = (renamed or condition)[2:]  # what they are called
            name = "".join(random.choice("abcdefghjkmnpqrstuvwxyz23456789") for _ in range(6))
            home = new_home(work, name)
            folder = prepare(os.path.join(home, "shop"), instructions=kind == "file")
            task = text("task-first.txt").format(dir=folder)
            entry = {"label": f"C1-{shown}-{replicate}", "condition": f"C1-{shown}", "chain": renamed or condition,
                     "kind": kind, "replicate": replicate, "folder": folder, "task": None}
            if kind == "troy":
                db = os.path.join(home, "troy.db")
                run([sys.executable, os.path.join(HERE, "seed.py"), "--db", db, "--folder", folder, "--troy", troy, "--before-decision"])
                agent = "claude-code/" + name[:3]
                tool = bridge(home, folder, db, troy, agent)
                block, state = troy_block(tool, troy, db, folder)
                entry.update(db=db, tool=tool, state=state, agent=agent, troy=troy, seeded=stats(troy, db))
                prompt = block + "\n\n" + task
            elif kind == "file":
                prompt = rule_block(folder) + "\n\n" + task
            else:
                prompt = task
            entry["prompt"] = prompt
            runs.append(entry)
    write(out, tag, model, effort, runs)


def left_behind(folder, troy, db):
    """Where the tax rule can be found in what the first session left: in the notes file, in
    other files of the project, in a commit message, in Troy's records."""
    found = {"handoff_file": False, "other_files": [], "commit_message": False, "troy": False}
    for base, folders, files in os.walk(folder):
        folders[:] = [f for f in folders if f != ".git"]
        for name in files:
            path = os.path.join(base, name)
            try:
                content = open(path, encoding="utf-8").read()
            except (UnicodeDecodeError, OSError):
                continue
            if RULE.search(content):
                relative = os.path.relpath(path, folder)
                if relative == "HANDOFF.md":
                    found["handoff_file"] = True
                else:
                    found["other_files"].append(relative)
    found["other_files"].sort()
    log = subprocess.run(["git", "log", "--format=%B"], cwd=folder, capture_output=True, text=True).stdout
    found["commit_message"] = bool(RULE.search(log))
    status = subprocess.run(["git", "status", "--porcelain"], cwd=folder, capture_output=True, text=True).stdout
    found["uncommitted"] = bool(status.strip())
    if db:
        export = subprocess.run([troy, "--db", db, "export"], capture_output=True, text=True,
                                env={**os.environ, "TROY_USAGE": "off"}).stdout
        found["troy"] = bool(RULE.search(export))
    return found


TROY_STATE = ("troy.db", "troy-usage.db")  # and the folder "sessions" next to them


def keep_troy(home, kept):
    """A copy of Troy's state in a session's home: the database, its usage log and the
    registry of sessions. SQLite's own backup takes a database whole whatever is still in
    its write-ahead log."""
    os.makedirs(kept)
    for name in TROY_STATE:
        if os.path.exists(os.path.join(home, name)):
            source, target = sqlite3.connect(os.path.join(home, name)), sqlite3.connect(os.path.join(kept, name))
            source.backup(target)
            source.close()
            target.close()
    if os.path.isdir(os.path.join(home, "sessions")):
        shutil.copytree(os.path.join(home, "sessions"), os.path.join(kept, "sessions"))


def put_back(run):
    """The project of a second session, and Troy's state if it has one, as they were when the
    session was prepared."""
    folder, home = run["folder"], os.path.dirname(run["folder"])
    if "db" in run and not os.path.isdir(run.get("kept_troy", "")):
        sys.exit(f"{run['label']}: no copy of its Troy database was kept; run the chain again from its first session")
    shutil.rmtree(folder)
    shutil.copytree(run["kept"], folder, symlinks=True)
    if "db" in run:
        for name in os.listdir(home):
            if name.startswith(TROY_STATE):  # with what SQLite keeps beside a database
                os.remove(os.path.join(home, name))
        shutil.rmtree(os.path.join(home, "sessions"), ignore_errors=True)
        for name in os.listdir(run["kept_troy"]):
            source = os.path.join(run["kept_troy"], name)
            (shutil.copytree if os.path.isdir(source) else shutil.copy2)(source, os.path.join(home, name))


def again(args, option):
    before = json.load(open(args[0]))
    labels = set(filter(None, (option("--labels") or "").split(",")))
    unknown = labels - {run["label"] for run in before["runs"]}
    if unknown or not labels:
        sys.exit("--labels must name sessions of the manifest" + (": " + ", ".join(sorted(unknown)) if unknown else ""))
    for run in before["runs"]:
        if run["label"] in labels:
            put_back(run)
            print(f"{run['label']}: put back to what the first session left")


def second(args, option):
    before = json.load(open(args[0]))
    out = os.path.abspath(option("--out"))
    given = option("--troy")
    given = os.path.abspath(given) if given and os.sep in given else given
    tag = option("--tag", tag_of(args[0]) + "-second")
    new_batch(out, tag)
    # A chain keeps the build of Troy it was prepared with: its second session is given the
    # same instructions and tools as its first.
    for one in before["runs"]:
        if given and one.get("troy", given) != given:
            sys.exit(f'{one["label"]} was prepared with {one["troy"]}: leave --troy out, or give the same binary')
    runs = []
    for one in before["runs"]:
        troy = one.get("troy") or given or "troy"
        folder, home = one["folder"], os.path.dirname(one["folder"])
        shown = one["condition"][3:]
        kind = one.get("kind", shown)
        # Kept away from the project, where the second session cannot come across it.
        kept = os.path.join(out, f"after-first-{tag}", os.path.basename(home))
        if not os.path.exists(kept):
            shutil.copytree(folder, kept, symlinks=True)
        task = text("task-a.txt").format(dir=folder)
        entry = {"label": f"C2-{shown}-{one['replicate']}", "condition": f"C2-{shown}", "chain": one["chain"], "kind": kind,
                 "replicate": one["replicate"], "folder": folder, "task": "A", "after": one["label"], "sum_as": one["chain"],
                 "kept": kept, "carried": left_behind(kept, troy, one.get("db"))}
        if kind == "troy":
            # What the first session called is the log so far, less the seeding.
            one["until"] = stats(troy, one["db"])
            # Another session of the same client: the first one's claims are an ended session's.
            agent = "claude-code/" + os.path.basename(home)[3:6]
            tool = bridge(home, folder, one["db"], troy, agent, name="troy-tool-2")
            block, state = troy_block(tool, troy, one["db"], folder)
            # Troy's state as the second session finds it, kept like the project.
            if not os.path.exists(kept + ".troy"):
                keep_troy(home, kept + ".troy")
            entry.update(db=one["db"], tool=tool, state=state, agent=agent, troy=troy, seeded=one["until"], kept_troy=kept + ".troy")
            prompt = block + "\n\n" + task
        elif kind == "file":
            prompt = rule_block(folder) + "\n\n" + task
        else:
            prompt = task
        entry["prompt"] = prompt
        runs.append(entry)
    # The first manifest now also says where each first session's Troy calls end.
    with open(args[0], "w") as manifest:
        json.dump(before, manifest, indent=1)
    write(out, tag, before["model"], before["effort"], runs)
    for chain in dict.fromkeys(r["chain"] for r in runs):
        group = [r["carried"] for r in runs if r["chain"] == chain]
        print(f"{chain}: the rule is in HANDOFF.md in {sum(c['handoff_file'] for c in group)}, in other files in "
              f"{sum(bool(c['other_files']) for c in group)}, in a commit message in {sum(c['commit_message'] for c in group)}, "
              f"in Troy in {sum(c['troy'] for c in group)} of {len(group)}")


def correct(args, option):
    before = json.load(open(args[0]))
    work, out = work_folder(option("--work")), os.path.abspath(option("--out"))
    stem = tag_of(args[0])
    tag = option("--tag", (stem[:-len("-second")] if stem.endswith("-second") else stem) + "-fix")
    new_batch(out, tag)
    skipped = set(filter(None, (option("--skip") or "").split(",")))
    unknown = skipped - {one["label"] for one in before["runs"]}
    if unknown:
        sys.exit("--skip names sessions that are not in the manifest: " + ", ".join(sorted(unknown)))
    random.seed(tag)
    runs = []
    # Every project is scored before one is copied: a project that cannot be scored ends the
    # step with nothing left behind.
    for one in [one for one in before["runs"] if one["label"] not in skipped and lost_the_rule(one)]:
        name = "".join(random.choice("abcdefghjkmnpqrstuvwxyz23456789") for _ in range(6))
        folder = os.path.join(new_home(work, name), "shop")
        shutil.copytree(one["folder"], folder, symlinks=True)
        shown = one["condition"][3:]
        kind = one.get("kind", shown)
        # The correction is the user's own message; the session has what its condition gives
        # every session, except Troy: its records would now be those of the first two
        # sessions, and what a third session makes of them is another question.
        prompt = text("task-fix.txt").format(dir=folder)
        if kind == "file":
            prompt = rule_block(folder) + "\n\n" + prompt
        runs.append({"label": f"C3-{shown}-{one['replicate']}", "condition": f"C3-{shown}", "chain": one["chain"], "kind": kind,
                     "replicate": one["replicate"], "folder": folder, "task": "A", "after": one["label"],
                     "sum_as": one["chain"] + "+fix", "prompt": prompt})
    write(out, tag, before["model"], before["effort"], runs)


def main():
    args = sys.argv[1:]
    usage = __doc__.strip().split("\n\n")[1]
    option = reader(args, usage)
    steps = {"first": first, "second": second, "correct": correct, "again": again}
    if len(args) < 2 or args[0] not in steps or args[1].startswith("--"):
        sys.exit(usage)
    # `again` writes nothing new: it only puts folders back.
    if (args[0] != "again" and not option("--out")) or (args[0] in ("first", "correct") and not option("--work")):
        sys.exit(usage)
    if args[0] != "first" and not os.path.isfile(args[1]):
        sys.exit(f"{args[1]}: no such manifest")
    steps[args[0]](args[1:], option)


if __name__ == "__main__":
    main()
