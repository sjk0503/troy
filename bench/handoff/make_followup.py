#!/usr/bin/env python3
"""Prepares the correcting sessions. A session that finished the handoff task without the
earlier session's decision leaves a project that computes tax the old way. Here the user
notices and explains the rule: every such project (an A-none session's whose hidden checks
on the rule fail) is copied to a fresh folder, and a new session is told to fix it
(conditions/task-fix.txt). Adding that session's cost to the first one gives what it took to
reach the result the other conditions reached in one session.

    python3 make_followup.py <manifest.json> --work DIR --out DIR [--tag TAG] [--skip LABEL,...]

Run it when the sessions of the manifest have finished; --skip names the ones that did not.

The copies go under --work like the run folders of make_runs.py, and the manifest and the
workflow script are written to --out in the same form, named after the manifest that was
given unless --tag says otherwise (manifest-t1.json gives t1-fix). The first sessions'
folders are left as they are, so they can still be scored.
"""

import json
import os
import random
import shutil
import sys

from make_runs import lost_the_rule, new_batch, new_home, reader, tag_of, work_folder

HERE = os.path.dirname(os.path.abspath(__file__))


def main():
    args = sys.argv[1:]
    usage = __doc__.strip().split("\n\n")[1]
    option = reader(args, usage)
    if not args or args[0].startswith("--") or not option("--work") or not option("--out"):
        sys.exit(usage)
    if not os.path.isfile(args[0]):
        sys.exit(f"{args[0]}: no such manifest")
    first = json.load(open(args[0]))
    work, out = work_folder(option("--work")), os.path.abspath(option("--out"))
    tag = option("--tag", tag_of(args[0]) + "-fix")
    new_batch(out, tag)
    model, effort = first["model"], first["effort"]
    with open(os.path.join(HERE, "conditions", "task-fix.txt"), encoding="utf-8") as source:
        task = source.read().rstrip("\n")

    skipped = set(filter(None, (option("--skip") or "").split(",")))
    unknown = skipped - {run["label"] for run in first["runs"]}
    if unknown:
        sys.exit("--skip names sessions that are not in the manifest: " + ", ".join(sorted(unknown)))
    random.seed(tag)
    os.makedirs(out, exist_ok=True)
    runs = []
    # Every project is scored before one is copied: a project that cannot be scored ends the
    # step with nothing left behind. A session that kept the rule needs no correction.
    for run in [run for run in first["runs"]
                if run["condition"] == "A-none" and run["label"] not in skipped and lost_the_rule(run)]:
        name = "".join(random.choice("abcdefghjkmnpqrstuvwxyz23456789") for _ in range(6))
        folder = os.path.join(new_home(work, name), "shop")
        shutil.copytree(run["folder"], folder, symlinks=True)
        runs.append({"label": run["label"].replace("A-none", "A-fix"), "condition": "A-fix", "after": run["label"],
                     "folder": folder, "prompt": task.format(dir=folder)})

    with open(os.path.join(out, f"manifest-{tag}.json"), "w") as manifest:
        json.dump({"model": model, "effort": effort, "runs": runs}, manifest, indent=1)
    listed = json.dumps([{"label": r["label"], "prompt": r["prompt"]} for r in runs], indent=1)
    script = f"""export const meta = {{
  name: 'correcting-sessions',
  description: 'Start one fresh session per copied project folder and collect the replies',
  phases: [{{ title: 'Run', detail: 'one session per folder', model: '{model}' }}],
}}

const RUNS = {listed}

log(`${{RUNS.length}} sessions`)
const replies = await parallel(RUNS.map(r => () =>
  agent(r.prompt, {{ label: r.label, phase: 'Run', model: '{model}', effort: '{effort}' }})))
return RUNS.map((r, i) => ({{ label: r.label, reply: replies[i] }}))
"""
    path = os.path.join(out, f"workflow-{tag}.js")
    with open(path, "w") as file:
        file.write(script)
    print(path)
    print(f"{len(runs)} sessions")


if __name__ == "__main__":
    main()
