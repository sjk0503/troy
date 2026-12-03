#!/usr/bin/env python3
"""Prepares the sessions of the handoff benchmark: one fresh project folder per session, the
Troy database and its session-start text where the condition has Troy, and the prompt of
each session.

    python3 make_runs.py <replicates> --work DIR --out DIR [--troy BINARY]
                         [--model sonnet] [--effort medium] [--tag t1] [--conditions A-none,A-troy,...]
                         [--suffix 2]

Conditions (the texts are in conditions/):
  A-none  the handoff task, nothing else
  A-troy  the handoff task with Troy connected: instructions, tools, session-start state
  A-note  the handoff task with a note the user typed from memory (the same facts)
  A-file  the handoff task with the same facts in a HANDOFF.md the last session committed
  B-none  a task that has nothing to do with the saved state
  B-troy  the same task with Troy connected
  B-other the same task with a block of the same shape for a server that has nothing to do
          with the project (a made-up calendar); a control, left out unless asked for

--suffix names the conditions of a batch differently (A-troy2), so that another build of
Troy can be measured next to the first.

Run folders are DIR/<six random characters>/shop under --work: the path is all a session
sees of its condition. Keep --work away from this folder, which holds the answers.

Written to --out:
  manifest-<tag>.json   every session: label, condition, folder, prompt, and for Troy the
                        database, the shell bridge and what seeding already put in the log
  workflow-<tag>.js     a Claude Code workflow script that starts one sub-agent per session;
                        the published results were produced with it (see README.md)
"""

import json
import os
import random
import re
import shlex
import shutil
import subprocess
import sys

from prepare import prepare

HERE = os.path.dirname(os.path.abspath(__file__))
CONDITIONS = ("A-none", "A-troy", "A-note", "A-file", "B-none", "B-troy")
CONTROLS = ("B-other",)
# As far back as `troy stats` looks, which is as long as Troy keeps its usage log
# (usage.KeepDays): what is counted when a session is prepared is still counted when its
# calls are collected (collect.py reads the log with the same window).
LOG_DAYS = "90"


def text(name):
    with open(os.path.join(HERE, "conditions", name), encoding="utf-8") as source:
        return source.read().rstrip("\n")


def run(command, **options):
    done = subprocess.run(command, capture_output=True, text=True, **options)
    if done.returncode != 0:
        sys.exit(f"{' '.join(command)} failed:\n{done.stdout}\n{done.stderr}")
    return done.stdout


def reader(args, usage):
    """`option(name, default)` for these arguments: the value that follows a name. A name
    given last, without its value, ends with the usage and not with a traceback."""
    def option(name, default=None):
        if name not in args:
            return default
        if args.index(name) + 1 == len(args):
            sys.exit(f"{name} needs a value\n\n{usage}")
        return args[args.index(name) + 1]
    return option


def work_folder(path):
    """--work as an absolute path. A session is told its folder and Troy's bridge by their
    paths and types them into shell commands as they stand, so the path has to be one word."""
    path = os.path.abspath(path)
    if re.search(r"[\s'\"\\$`]", path):
        sys.exit(f"--work must be a path without white space, quotes, $ or backslashes: {path}")
    return path


def tag_of(manifest):
    """The tag of the batch a manifest file was written for."""
    name = os.path.basename(manifest)
    name = name[len("manifest-"):] if name.startswith("manifest-") else name
    return name[:-len(".json")] if name.endswith(".json") else name


def lost_the_rule(one):
    """Whether the project a session left computes tax without the earlier decision: the
    hidden checks that turn on it fail. A project that cannot be scored ends the step."""
    done = subprocess.run([sys.executable, os.path.join(HERE, "accept.py"), one["folder"], "--task", "A", "--json"],
                          capture_output=True, text=True)
    try:
        return bool(set(json.loads(done.stdout)["failed"]) & {"half-even-case", "per-line", "mixed"})
    except ValueError:
        sys.exit(f'{one["label"]}: its project cannot be scored; name it with --skip if the session did not finish\n'
                 + (done.stdout + done.stderr).strip()[-300:])


def new_batch(out, tag):
    """Every batch needs a tag of its own: the names of its run folders are drawn from the
    tag, and its manifest is the only record of which folder was which session."""
    if os.path.exists(os.path.join(out, f"manifest-{tag}.json")):
        sys.exit(f"manifest-{tag}.json is already in {out}: give this batch another --tag")


def new_home(work, name):
    """The folder of one session, which must not be there yet."""
    home = os.path.join(work, name)
    if os.path.lexists(home):
        sys.exit(f"{home} exists: a batch with this --tag was already prepared in this --work; give another --tag")
    os.makedirs(home)
    return home


def wrapper(tool, script, troy, db, folder, agent):
    """The command a session calls Troy with: the bridge with this session's database, folder
    and name. A path with a space in it (the binary's, say) stays one word."""
    with open(tool, "w") as file:
        file.write("#!/bin/sh\nexec python3 " + " ".join(shlex.quote(word) for word in (
            script, "--troy", troy, "--db", db, "--folder", folder, "--agent", agent)) + ' "$@"\n')
    os.chmod(tool, 0o755)
    return tool


def workflow(runs, model, effort):
    """A Claude Code workflow script that starts one sub-agent per session, each with the
    session's prompt and nothing else."""
    listed = json.dumps([{"label": r["label"], "prompt": r["prompt"]} for r in runs], indent=1)
    return f"""export const meta = {{
  name: 'fresh-sessions',
  description: 'Start one fresh session per prepared project folder and collect the replies',
  phases: [{{ title: 'Run', detail: 'one session per folder', model: '{model}' }}],
}}

const RUNS = {listed}

const only = args && args.only
const picked = only ? RUNS.filter(r => only.includes(r.label)) : RUNS
log(`${{picked.length}} sessions`)
const replies = await parallel(picked.map(r => () =>
  agent(r.prompt, {{ label: r.label, phase: 'Run', model: '{model}', effort: '{effort}' }})))
return picked.map((r, i) => ({{ label: r.label, reply: replies[i] }}))
"""


def main():
    args = sys.argv[1:]
    usage = __doc__.strip().split("\n\n")[1]
    option = reader(args, usage)
    if not args or not args[0].isdigit() or not option("--work") or not option("--out"):
        sys.exit(usage)
    replicates = int(args[0])
    work, out = work_folder(option("--work")), os.path.abspath(option("--out"))
    troy = option("--troy", "troy")
    troy = os.path.abspath(troy) if os.sep in troy else troy
    model, effort, tag = option("--model", "sonnet"), option("--effort", "medium"), option("--tag", "t1")
    new_batch(out, tag)
    task_a, task_b, note, block = text("task-a.txt"), text("task-b.txt"), text("note.txt"), text("troy-block.txt")
    conditions = tuple(option("--conditions").split(",")) if option("--conditions") else CONDITIONS
    unknown = [c for c in conditions if c not in CONDITIONS + CONTROLS]
    if unknown:
        sys.exit("unknown condition: " + ", ".join(unknown))
    suffix = option("--suffix", "")

    random.seed(tag)
    os.makedirs(out, exist_ok=True)
    os.makedirs(work, exist_ok=True)

    runs = []
    for replicate in range(1, replicates + 1):
        for condition in conditions:
            label = f"{condition}{suffix}-{replicate}"
            name = "".join(random.choice("abcdefghjkmnpqrstuvwxyz23456789") for _ in range(6))
            home = new_home(work, name)
            folder = prepare(os.path.join(home, "shop"), notes=condition.endswith("file"))
            task = (task_a if condition.startswith("A") else task_b).format(dir=folder)
            entry = {"label": label, "condition": condition + suffix, "folder": folder}
            if condition.endswith("troy"):
                db = os.path.join(home, "troy.db")
                run([sys.executable, os.path.join(HERE, "seed.py"), "--db", db, "--folder", folder, "--troy", troy])
                # What the session-start hook prints for a session that starts in the folder.
                state = subprocess.run([troy, "--db", db, "context", "--quiet"], input='{"source":"startup"}',
                                       capture_output=True, text=True, cwd=folder, check=True).stdout.rstrip("\n")
                if not state:
                    sys.exit(f"{label}: the session-start hook printed nothing")
                agent = "claude-code/" + name[:3]
                # Every session has its own copy of the shell bridge: nothing a later batch
                # prepares can change a file that a running session uses.
                bridge = os.path.join(home, "troy_tool.py")
                shutil.copyfile(os.path.join(HERE, "troy_tool.py"), bridge)
                tool = wrapper(os.path.join(home, "troy-tool"), bridge, troy, db, folder, agent)
                hello = json.loads(run([tool, "--handshake"]))
                tools = {t["name"]: t for t in hello["tools"]}
                loaded = "\n".join(json.dumps({"name": n, "description": tools[n]["description"], "inputSchema": tools[n]["inputSchema"]})
                                   for n in ("troy_save", "troy_update"))
                deferred = ", ".join(n for n in tools if n not in ("troy_save", "troy_update"))
                prompt = block.format(instructions=hello["instructions"].strip(), loaded=loaded, deferred=deferred,
                                      tool=tool, state=state) + "\n\n" + task
                # The usage log so far is the seeding; the session's own calls are what comes after.
                seeded = json.loads(subprocess.run([troy, "--db", db, "stats", "--json", "--days", LOG_DAYS], capture_output=True,
                                                   text=True, check=True, env={**os.environ, "TROY_USAGE": "off"}).stdout)
                entry.update(db=db, tool=tool, state=state, agent=agent,
                             seeded={t["name"]: {k: t[k] for k in ("calls", "argument_tokens", "result_tokens")} for t in seeded["tools"]})
            elif condition.endswith("note"):
                prompt = task + "\n\n" + note
            elif condition.endswith("other"):
                # The tool this block names does not exist; nothing in the task asks for it.
                prompt = text("other-block.txt").replace("{tool}", os.path.join(home, "calendar-tool")) + "\n\n" + task
            else:
                prompt = task
            entry["prompt"] = prompt
            runs.append(entry)

    with open(os.path.join(out, f"manifest-{tag}.json"), "w") as manifest:
        json.dump({"model": model, "effort": effort, "runs": runs}, manifest, indent=1)

    path = os.path.join(out, f"workflow-{tag}.js")
    with open(path, "w") as file:
        file.write(workflow(runs, model, effort))
    print(path)
    print(f"{len(runs)} sessions; prompt sizes in characters:",
          {c + suffix: len(next(r["prompt"] for r in runs if r["condition"] == c + suffix)) for c in conditions})


if __name__ == "__main__":
    main()
