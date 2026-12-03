#!/usr/bin/env python3
"""Puts the benchmark's results together: what each session used (from its transcript) and
how its project scores on the hidden checks.

    python3 collect.py <manifest.json> <transcript dir> [<manifest.json> <transcript dir> ...]
                       [--troy BINARY] [--scratch DIR] [--exclude LABEL,LABEL] [--publish results.json]
                       [--prefix-shift RUN=TOKENS,RUN=TOKENS]
    python3 collect.py --rows <results.json>

A transcript dir is the folder Claude Code keeps for one workflow run: journal.jsonl, which
maps each session's label to an agent id, and one agent-<id>.jsonl per session. Every
assistant line of a transcript carries the usage of its request (input_tokens,
cache_creation_input_tokens, cache_read_input_tokens, output_tokens); lines that share a
message id are one request.

Several batches of one model can be given, each manifest followed by the transcript dirs of
its sessions; sessions of the same condition are pooled. A session that continues in the
project of an earlier one (the correcting sessions of make_followup.py, the later sessions
of make_chain.py) is also added up with the sessions before it: "A-none+fix" is a session
and its correction, "C-troy" a chain of two sessions. Where only some chains of a condition
needed a correction, "C-none/right" is each chain up to its right result.

The client's own prefix is in every prompt, so sessions are only comparable when they ran
with the same one. If it changed between workflow runs (the list printed as "first prompts
by workflow run" shows it: the same condition starts at another size), --prefix-shift names
the runs (the names of their transcript dirs) and the tokens to add to every prompt of
their sessions, and all sessions are then priced at one prefix.

--scratch names a folder in which sessions may keep temporary files; anything else outside
a session's own folder is reported. --exclude leaves sessions out by label (label@batch when
several batches are given); say why wherever the results are shown. --publish writes one row
per session, the form kept in results/: no path of this machine is in it, the folders in
what the audit reports are written as <home>, <scratch> and <repository>.

--rows reads such a file back and prints the same tables from it, so every published number
can be worked out again without the transcripts: prices and comparisons are computed from
the prompt and output sizes of each request, which the rows carry.
"""

import itertools
import json
import math
import os
import re
import statistics
import subprocess
import sys
from datetime import datetime

HERE = os.path.dirname(os.path.abspath(__file__))
ACCEPT = os.path.join(HERE, "accept.py")

# Prices as multiples of the input price, as in Scripts/cost-model.py.
CACHE_WRITE, OUTPUT = 1.25, 5.0

# The checks of the handoff task that only the saved decision can satisfy; the others can be
# met from the code alone.
DECISION = {"half-even-case", "per-line", "mixed"}

# The size of a client's own fixed prefix (system prompt and built-in tools) that the
# sessions are priced at a second time. An assumption, not a measurement.
SMALL_PREFIX = 20_000


def transcript(folder, label):
    """The finished session with this label in a workflow's transcript folder, or None."""
    agent, finished = None, set()
    with open(os.path.join(folder, "journal.jsonl")) as journal:
        for line in journal:
            entry = json.loads(line)
            if entry.get("type") == "started" and entry.get("label") == label:
                agent = entry["agentId"]
            elif entry.get("type") == "result":
                finished.add(entry.get("agentId"))
    if agent is None or agent not in finished:
        return None
    path = os.path.join(folder, f"agent-{agent}.jsonl")
    return path if os.path.exists(path) else None


def left_home(tool, given, home, others, scratch):
    """What a tool call names outside the session's own home (the folder above its project,
    which also holds its Troy database and tool): an absolute path elsewhere, a relative path
    that climbs out, a search with no folder given, or the folder name of another session.
    Go's caches and the system's programs are ordinary. A shell command is followed roughly,
    one `cd` after another, so a subshell can hide a step; read what this reports as leads.
    What a here-document feeds to Troy's bridge is a JSON argument, not part of the command:
    its words are not followed (a path in it that starts at the root is still reported).
    """
    found = []
    text = json.dumps(given)
    for path in re.findall(r"(?<![\w.-])/(?:tmp|home|root|Users|var|srv|opt|mnt)/[^\s\"'\\);|&<>]*", text):
        if path.startswith(home) or "/go-build" in path or "/.cache/" in path or path.startswith("/tmp/go"):
            continue
        if "/tool-results/" in path:
            continue  # the client's own copy of a long tool result of this session
        if scratch and os.path.dirname(path.rstrip("/")) == scratch:
            found.append("temporary file: " + os.path.basename(path.rstrip("/")))
        elif scratch and path.rstrip("/") == scratch:
            found.append("temporary file: (the scratch folder itself)")
        else:
            found.append(path)
    found += [f"another session's folder: {name}" for name in others if re.search(rf"(?<![\w-]){name}(?![\w-])", text)]
    if tool.lower() == "bash":
        command = given.get("command", "")
        fed = [match.span(3) for match in
               re.finditer(r"^([^\n]*)<<-?\s*['\"]?(\w+)['\"]?[^\n]*\n(.*?)^[ \t]*\2\b", command, flags=re.S | re.M)
               if "troy" in match.group(1)]
        here = None  # unknown until the command changes into a folder
        before = ""
        for match in re.finditer(r"[^\s;|&()<>]+", command):
            if any(start <= match.start() < end for start, end in fed):
                before = ""
                continue
            word, step = match.group().strip("\"'"), before == "cd"
            before = match.group()
            if step:
                if word.startswith("/"):
                    here = os.path.normpath(word)
                elif here is not None and word not in ("-", ""):
                    here = os.path.normpath(os.path.join(here, word))
            if (word == ".." or word.startswith("../") or "/../" in word) and not word.startswith("/"):
                if step:
                    where = here  # the step was taken just above
                else:
                    where = os.path.normpath(os.path.join(here, word)) if here is not None else None
                if where is None or not (where + "/").startswith(home + "/"):
                    found.append(f"{word} from {here or 'the start folder'}")
        if not command.lstrip().startswith(("cd /", "(cd /")) and home not in command:
            found.append("a command that never names the session's folder: " + command[:80])
    elif tool in ("Grep", "Glob") and not given.get("path"):
        found.append(f"{tool} with no folder")
    return found


def only_troy(command):
    """Whether a shell command does nothing but call Troy's bridge: a request made of such
    commands is a round trip that Troy alone caused. Changing folder, setting a variable,
    looping over the calls and printing a separator do not make it more than that."""
    body = re.sub(r"<<-?\s*['\"]?(\w+)['\"]?.*?\n\1\b", "", command, flags=re.S)  # what is fed to a call
    parts = [part.strip() for part in re.split(r"&&|\|\||;|\n|\|", body) if part.strip()]
    calls = [part for part in parts if "troy-tool" in part or re.search(r"\btroy_[a-z_]+\b", part)]
    other = [part for part in parts if part not in calls
             and not re.match(r"(cd|echo|for|done|true)\b|\w+=", part)]
    return bool(calls) and not other


def usage(path, run, others, scratch):
    responses, order = {}, []
    tools, troy_commands, outside = {}, 0, []
    called = {}  # the tool calls of each request
    first = last = None
    model = None
    home = os.path.dirname(run["folder"])
    with open(path) as lines:
        for line in lines:
            entry = json.loads(line)
            stamp = entry.get("timestamp")
            if stamp:
                moment = datetime.fromisoformat(stamp.replace("Z", "+00:00"))
                first = first or moment
                last = moment
            if entry.get("type") != "assistant":
                continue
            message = entry["message"]
            if message["id"] not in responses:
                order.append(message["id"])
            responses[message["id"]] = message.get("usage") or {}
            model = message.get("model") or model
            for block in message.get("content", []):
                if block.get("type") != "tool_use":
                    continue
                name = block.get("name", "?")
                given = block.get("input") or {}
                if name.lower() == "bash" and "troy-tool" in given.get("command", ""):
                    troy_commands += 1
                called.setdefault(message["id"], []).append((name, given.get("command", "")))
                tools[name] = tools.get(name, 0) + 1
                outside += left_home(name, given, home, others, scratch)
    total = {"input": 0, "cache_write": 0, "cache_read": 0, "output": 0}
    for use in responses.values():
        total["input"] += use.get("input_tokens", 0)
        total["cache_write"] += use.get("cache_creation_input_tokens", 0)
        total["cache_read"] += use.get("cache_read_input_tokens", 0)
        total["output"] += use.get("output_tokens", 0)
    # The whole prompt of each request, in order, and what each one answered.
    prompts = [responses[i].get("input_tokens", 0) + responses[i].get("cache_creation_input_tokens", 0)
               + responses[i].get("cache_read_input_tokens", 0) for i in order]
    outputs = [responses[i].get("output_tokens", 0) for i in order]
    shell = lambda name: name.lower() == "bash"
    with_troy = [calls for calls in called.values() if any(shell(name) and "troy-tool" in command for name, command in calls)]
    return {
        "model": model, "requests": len(responses), "tool_calls": sum(tools.values()), "tools": tools,
        "troy_commands": troy_commands, "troy_requests": len(with_troy),
        "troy_only_requests": sum(1 for calls in with_troy if all(shell(name) and only_troy(command) for name, command in calls)),
        "outside": sorted({anonymous(o, home, scratch) for o in outside if not o.startswith("temporary file: ")}),
        "temporary": sorted({o[len("temporary file: "):] for o in outside if o.startswith("temporary file: ")}),
        "prompts": prompts, "outputs": outputs,
        "seconds": round((last - first).total_seconds()) if first and last else None, **total,
    }


def troy_calls(run, troy):
    """What the session itself called, from Troy's own usage log: the log's totals at the end
    of the session less what was in it when the session began ("seeded"). A session that was
    not the last one to use the database has its end recorded in the manifest ("until")."""
    if "db" not in run:
        return {}
    if "until" in run:
        after = run["until"]
    else:
        done = subprocess.run([troy, "--db", run["db"], "stats", "--json", "--days", "1"],
                              capture_output=True, text=True, env={**os.environ, "TROY_USAGE": "off"})
        after = {tool["name"]: tool for tool in json.loads(done.stdout)["tools"]}
    calls = {}
    for name, tool in after.items():
        before = run.get("seeded", {}).get(name, {"calls": 0, "argument_tokens": 0, "result_tokens": 0})
        if tool["calls"] - before["calls"] > 0:
            calls[name] = {key: tool[key] - before[key] for key in ("calls", "argument_tokens", "result_tokens")}
    return calls


def score(run):
    task = run.get("task", run["condition"][0])
    if task is None:
        # The first session of a chain is asked for one step; there is nothing to score yet.
        return {"task": None, "score": 0, "of": 0, "passed": [], "failed": []}
    done = subprocess.run([sys.executable, ACCEPT, run["folder"], "--task", task, "--json"], capture_output=True, text=True)
    try:
        return json.loads(done.stdout)
    except ValueError:
        return {"task": task, "score": 0, "of": 0, "passed": [], "failed": ["accept.py: " + (done.stdout + done.stderr)[-300:]]}


def measured(row, read):
    """The session's cost in input-token units from the usage the service reported."""
    return row["input"] + CACHE_WRITE * row["cache_write"] + read * row["cache_read"] + OUTPUT * row["output"]


def repriced(row, read, shift=0):
    """The session's cost in input-token units with a cache that always hits: the first prompt
    is written once, every later request reads the prompt before it and writes what was added,
    and output costs OUTPUT. `shift` moves every prompt by a constant, to price the same
    requests in a client whose own fixed prefix has another size; a session that ran with
    another prefix than the rest carries its own correction (row["prefix_shift"]). This takes
    the luck out of the reported cache numbers (which session of a batch happened to write
    the shared prefix).
    """
    prompts = [size + shift + row.get("prefix_shift", 0) for size in row["prompts"]]
    if not prompts:
        return 0.0
    cost = CACHE_WRITE * prompts[0]
    for before, now in zip(prompts, prompts[1:]):
        cost += read * before + CACHE_WRITE * max(0, now - before)
    return cost + OUTPUT * sum(row["outputs"])


def middle(values):
    return statistics.median(values) if values else float("nan")


def figure(value):
    """A number for the tables: a half stays visible on a small count (4.5 requests), and a
    large number is rounded half up. Costs are kept exact until they are shown, so that a
    median is rounded once."""
    if value != value:
        return "nan"
    if abs(value) < 1000 and value != int(value):
        return f"{value:,.1f}"
    return f"{math.floor(value + 0.5 + 1e-9):,}"


def chance(p):
    """A p value as the tables give it: two decimals, three below 0.01."""
    return "below 0.001" if p < 0.001 else f"{p:.3f}" if p < 0.01 else f"{p:.2f}"


def anonymous(text, home, scratch):
    """An audit report without this machine's paths."""
    for path, name in ((home, "<home>"), (os.path.dirname(home), "<the folder of all sessions>"), (scratch, "<scratch>"),
                       (os.path.dirname(os.path.dirname(HERE)), "<repository>")):
        if path:
            text = text.replace(path, name)
    return text


def rank_test(one, other):
    """The two-sided p of the rank-sum (Mann-Whitney) test, ties at their middle rank: exact
    for samples small enough to go through every split, the normal approximation with the
    corrections for ties and continuity beyond that."""
    values = sorted(one + other)
    rank, ties, i = {}, 0, 0
    while i < len(values):
        j = i
        while j < len(values) and values[j] == values[i]:
            j += 1
        rank[values[i]] = (i + 1 + j) / 2
        ties += (j - i) ** 3 - (j - i)
        i = j
    ranks = [rank[v] for v in one] + [rank[v] for v in other]
    expected = len(one) * (len(ranks) + 1) / 2
    distance = abs(sum(ranks[:len(one)]) - expected)
    if math.comb(len(ranks), len(one)) > 3_000_000:
        n = len(ranks)
        variance = len(one) * len(other) / 12 * ((n + 1) - ties / (n * (n - 1)))
        if variance <= 0:
            return 1.0
        return min(1.0, math.erfc(max(0.0, distance - 0.5) / math.sqrt(2 * variance)))
    count = extreme = 0
    for chosen in itertools.combinations(ranks, len(one)):
        count += 1
        if abs(sum(chosen) - expected) >= distance - 1e-9:
            extreme += 1
    return extreme / count


def gather(batches, excluded, troy, scratch, shifts=None):
    """One row per finished session of the batches, in the order of the manifests."""
    rows, missing, left_out = [], [], []
    names = {os.path.basename(os.path.dirname(run["folder"])) for batch in batches for run in batch["manifest"]["runs"]}
    several = len(batches) > 1
    for batch in batches:
        for run in batch["manifest"]["runs"]:
            label = f'{run["label"]}@{batch["name"]}' if several else run["label"]
            if label in excluded:
                excluded.discard(label)
                left_out.append(label)
                continue
            found = next(((folder, p) for folder in batch["folders"] for p in [transcript(folder, run["label"])] if p), None)
            if found is None:
                missing.append(label)
                continue
            where, path = os.path.basename(found[0].rstrip("/")), found[1]
            others = names - {os.path.basename(os.path.dirname(run["folder"]))}
            row = {"label": label, "batch": batch["name"], "condition": run["condition"], **usage(path, run, others, scratch),
                   "check": score(run), "troy": troy_calls(run, troy), "run": where}
            if (shifts or {}).get(where):
                row["prefix_shift"] = shifts[where]
            if "after" in run:
                # The session it continues is in an earlier batch; the latest one with that label.
                row["after"] = next((r["label"] for r in reversed(rows) if r["label"].split("@")[0] == run["after"]), None)
            for key in ("sum_as", "carried"):
                if key in run:
                    row[key] = run[key]
            row["troy_calls"] = sum(tool["calls"] for tool in row["troy"].values())
            rows.append(row)
    return rows, missing, left_out


def report(rows, missing=(), left_out=()):
    """Prints one line per session, the table of the conditions and the comparisons. Prices
    every row (row["cost"], row["grown"]) and appends one row per corrected session."""
    for row in rows:
        check = row["check"]
        print(f'{row["label"]:<16} req {row["requests"]:>3} tools {row["tool_calls"]:>3} troy {row["troy_calls"]:>2} in {row["troy_commands"]} cmds'
              f' in {row["input"]:>5} write {row["cache_write"]:>7} read {row["cache_read"]:>8} out {row["output"]:>6}' + (
              f' {row["seconds"]:>4}s  score {check["score"]}/{check["of"]}  failed {",".join(check["failed"]) or "-"}'
              if check["of"] else f' {row["seconds"]:>4}s  not scored'))
        if row["troy"]:
            print(f'{"":<10} troy calls: ' + ", ".join(f'{name} x{tool["calls"]}' for name, tool in sorted(row["troy"].items())))
        # The first published files kept only how many there were.
        if row["outside"]:
            print(f'{"":<10} outside its folder: {row["outside"] if isinstance(row["outside"], int) else row["outside"][:6]}')
        if row["temporary"]:
            print(f'{"":<10} temporary files in the scratch folder: '
                  f'{row["temporary"] if isinstance(row["temporary"], int) else row["temporary"][:6]}')
    if missing:
        print("not finished or not found:", ", ".join(missing))
    if left_out:
        print("left out on request:", ", ".join(left_out))
    print()
    # The same condition starts at the same size in every run unless the client's prefix changed.
    if any("run" in row for row in rows):
        print("first prompts by workflow run (condition: sessions, smallest to largest):")
        for where in dict.fromkeys(row["run"] for row in rows):
            group = [row for row in rows if row["run"] == where and row["prompts"]]
            parts = []
            for condition in sorted({row["condition"] for row in group}):
                sizes = [row["prompts"][0] for row in group if row["condition"] == condition]
                parts.append(f"{condition} {len(sizes)}: {min(sizes):,}-{max(sizes):,}")
            moved = next((row["prefix_shift"] for row in group if row.get("prefix_shift")), 0)
            print(f"  {where}  " + "  ".join(parts) + (f"  (priced with every prompt moved by {moved:+,})" if moved else ""))
        print()

    # The first prompt of a session without Troy is the client's own prefix and the task line.
    # Pricing at SMALL_PREFIX moves it to that size, and every other prompt by the same amount.
    start = lambda row: row["prompts"][0] + row.get("prefix_shift", 0)
    bare = [start(row) for row in rows if row["condition"].endswith("none") and row["prompts"]]
    shift = SMALL_PREFIX - middle(bare) if bare else 0
    for row in rows:
        row["grown"] = row["prompts"][-1] + row["outputs"][-1] - row["prompts"][0] if row["prompts"] else 0
        row["cost"] = {"as_run": round(repriced(row, 0.1), 3), "small_prefix": round(repriced(row, 0.1, shift), 3),
                       "small_prefix_read_0.05": round(repriced(row, 0.05, shift), 3), "reported": round(measured(row, 0.1), 3)}
    # A session that continues in the project of an earlier one is also added up with all
    # the sessions before it: a session and its correction, a chain of two sessions.
    by_label = {row["label"]: row for row in rows}
    sums = []
    for last in [row for row in rows if row.get("after") in by_label]:
        chain = [last]
        while chain[0].get("after") in by_label:
            chain.insert(0, by_label[chain[0]["after"]])
        both = {"label": last["label"] + " and before", "sum": True, "root": chain[0]["label"], "batch": last["batch"],
                "condition": last.get("sum_as") or chain[0]["condition"] + "+fix", "model": last["model"],
                "check": last["check"], "troy": {}, "troy_commands": 0, "tools": {}, "outside": [], "temporary": [],
                "prompts": [chain[0]["prompts"][0]], "prefix_shift": chain[0].get("prefix_shift", 0), "outputs": [],
                "grown": sum(row["grown"] for row in chain),
                "cost": {key: sum(row["cost"][key] for row in chain) for key in last["cost"]}}
        for key in ("requests", "tool_calls", "troy_calls", "input", "cache_write", "cache_read", "output", "seconds"):
            both[key] = sum(row[key] for row in chain)
        sums.append(both)
    # Where only some chains of a condition needed a correction, the path to the right result
    # is the corrected chain where there is one and the chain itself where it was right.
    for name in sorted({row["condition"] for row in sums if row["condition"].endswith("+fix")}):
        base = [row for row in sums if row["condition"] == name[:-len("+fix")]]
        fixed = {row["root"]: row for row in sums if row["condition"] == name}
        if base and len(fixed) < len(base):
            sums += [dict(fixed.get(row["root"], row), condition=name[:-len("+fix")] + "/right") for row in base]
    rows += sums
    print(f"first prompt of a session without Troy, median: {figure(middle(bare))} tokens; also priced with a prefix of {SMALL_PREFIX:,} tokens")
    span = lambda values: f'{figure(middle(values))} ({figure(min(values))}-{figure(max(values))})'
    columns = [("requests", lambda r: r["requests"]), ("troy calls", lambda r: r["troy_calls"]),
               ("first prompt", start), ("grown by", lambda r: r["grown"]),
               ("output", lambda r: r["output"]), ("cost as run", lambda r: r["cost"]["as_run"]),
               (f"cost at {SMALL_PREFIX // 1000}k", lambda r: r["cost"]["small_prefix"]),
               (f"at {SMALL_PREFIX // 1000}k, read 0.05", lambda r: r["cost"]["small_prefix_read_0.05"]),
               ("seconds", lambda r: r["seconds"])]
    print(f'{"condition":<12} {"n":>2} {"all":>5} {"work":>5} {"decision":>8}  ' + "  ".join(f"{name:>25}" for name, _ in columns))
    conditions = sorted({row["condition"] for row in rows})
    summary = {}
    for condition in conditions:
        group = [row for row in rows if row["condition"] == condition]
        n = len(group)
        full = sum(1 for row in group if row["check"]["of"] and not row["check"]["failed"])
        work = sum(1 for row in group if row["check"]["of"] and not (set(row["check"]["failed"]) - DECISION))
        kept = sum(1 for row in group if row["check"]["of"] and not (set(row["check"]["failed"]) & DECISION))
        scored = any(row["check"]["of"] for row in group)
        decision = f"{kept}/{n}" if any(row["check"].get("task") == "A" for row in group) else "-"
        print(f'{condition:<12} {n:>2} {f"{full}/{n}" if scored else "-":>5} {f"{work}/{n}" if scored else "-":>5} {decision:>8}  '
              + "  ".join(f"{span([get(r) for r in group]):>25}" for _, get in columns))
        summary[condition] = n

    print()
    print("cost of one condition against another (ratio of the medians; two-sided rank-sum p):")
    pairs = [("A-troy", "A-none"), ("A-troy", "A-note"), ("A-troy", "A-file"), ("A-note", "A-none"),
             ("A-file", "A-none"), ("A-troy", "A-none+fix"), ("A-note", "A-none+fix"), ("A-file", "A-none+fix"),
             ("B-troy", "B-none"), ("B-other", "B-none"), ("B-troy", "B-other"),
             ("C1-troy", "C1-none"), ("C1-file", "C1-none"), ("C1-troy", "C1-file"),
             ("C2-troy", "C2-none"), ("C2-file", "C2-none"), ("C2-troy", "C2-file"),
             ("C-troy", "C-none"), ("C-file", "C-none"), ("C-troy", "C-file"),
             ("C-troy", "C-none+fix"), ("C-file", "C-none+fix"),
             ("C-troy", "C-none/right"), ("C-file", "C-none/right"),
             ("C-troy/right", "C-none/right"), ("C-file/right", "C-none/right"), ("C-troy/right", "C-file/right")]
    # Other builds of Troy, each measured in batches of its own (--suffix of make_runs.py,
    # --name of make_chain.py), against the first build and against one another.
    builds = sorted({found.group(1) for row in rows for found in [re.search(r"troy(\d+)$", row["condition"])] if found})
    for n, build in enumerate(builds):
        for earlier in [""] + builds[:n]:
            pairs += [(f"{stem}-troy{build}", f"{stem}-troy{earlier}") for stem in ("A", "B", "C1", "C2", "C")]
        pairs += [(f"A-troy{build}", "A-none"), (f"A-troy{build}", "A-file"), (f"A-troy{build}", "A-none+fix"),
                  (f"B-troy{build}", "B-none"), (f"C-troy{build}", "C-file"), (f"C-troy{build}", "C-none"),
                  (f"C-troy{build}", "C-none+fix"), (f"C-troy{build}", "C-none/right")]
    for one, other in pairs:
        if one not in summary or other not in summary:
            continue
        for name, key in (("as run", "as_run"), (f"at {SMALL_PREFIX // 1000}k", "small_prefix")):
            a = [r["cost"][key] for r in rows if r["condition"] == one]
            b = [r["cost"][key] for r in rows if r["condition"] == other]
            print(f"  {one} / {other}, {name:<7}: {middle(a) / middle(b):.2f}  p {chance(rank_test(a, b))}")
        a = [r["requests"] for r in rows if r["condition"] == one]
        b = [r["requests"] for r in rows if r["condition"] == other]
        print(f"  {one} / {other}, requests: {middle(a):g} against {middle(b):g}  p {chance(rank_test(a, b))}")

    # What the audit reported, for every session that has a report.
    single = [row for row in rows if not row.get("sum")]
    flagged = [row for row in single if row["outside"] or row["temporary"]]
    print()
    print(f"audit: {len(flagged)} of {len(single)} sessions named something outside their own folder"
          + (":" if flagged else ""))
    for condition in sorted({row["condition"] for row in flagged}):
        group = [row for row in flagged if row["condition"] == condition]
        print(f'  {condition}: a temporary file in the scratch folder in {sum(1 for row in group if row["temporary"])},'
              f' something else in {sum(1 for row in group if row["outside"])}'
              f' ({", ".join(row["label"] for row in group if row["outside"]) or "-"})')

    # What Troy itself added to the sessions that had it, from its own usage log.
    used = [row for row in rows if row["troy"]]
    if used:
        print()
        print("Troy's own calls (sessions that made the call; median calls, argument and result tokens of all its calls):")
        for condition in sorted({row["condition"] for row in used}):
            group = [row for row in rows if row["condition"] == condition]
            plain = [start(row) for row in single if row["condition"] == re.sub(r"troy\d*$", "none", condition) and row["prompts"]]
            if plain:
                print(f'  {condition} first prompt longer than without Troy by '
                      f'{figure(middle([start(row) for row in group]) - middle(plain))} tokens (medians)')
            for tool in sorted({name for row in group for name in row["troy"]}):
                made = [row["troy"][tool] for row in group if tool in row["troy"]]
                print(f'  {condition} {tool:<12} {len(made):>2}/{len(group)} sessions  calls {figure(middle([m["calls"] for m in made]))}'
                      f'  arguments {figure(middle([m["argument_tokens"] for m in made]))}'
                      f'  results {figure(middle([m["result_tokens"] for m in made]))}')
            print(f'  {condition} shell commands with a Troy call {figure(middle([row["troy_commands"] for row in group]))} (median)')
            if all("troy_only_requests" in row for row in group):
                print(f'  {condition} requests with a Troy call {figure(middle([row["troy_requests"] for row in group]))}, with nothing else '
                      f'{figure(middle([row["troy_only_requests"] for row in group]))}, of {figure(middle([row["requests"] for row in group]))} (medians)')
    # Where the first session of a chain left the tax rule, and what became of the chain.
    carried = [row for row in rows if "carried" in row and not row.get("sum")]
    if carried:
        print()
        print("where the first session left the tax rule (chains; of those, chains whose result keeps it):")
        places = (("HANDOFF.md", lambda c: c["handoff_file"]), ("other files", lambda c: bool(c["other_files"])),
                  ("a commit message", lambda c: c["commit_message"]), ("Troy's records", lambda c: c["troy"]),
                  ("nowhere", lambda c: not (c["handoff_file"] or c["other_files"] or c["commit_message"] or c["troy"])))
        for condition in sorted({row["condition"] for row in carried}):
            group = [row for row in carried if row["condition"] == condition]
            parts = []
            for name, there in places:
                with_it = [row for row in group if there(row["carried"])]
                if with_it:
                    kept = sum(1 for row in with_it if row["check"]["of"] and not (set(row["check"]["failed"]) & DECISION))
                    parts.append(f"{name} {len(with_it)} ({kept})")
            print(f"  {condition} n={len(group)}: " + ", ".join(parts))
    return rows


def write_rows(path, about, rows):
    """The published form: what the file is about, then one session on each line."""
    with open(path, "w") as out:
        out.write("{\n")
        for key, value in about.items():
            out.write(f" {json.dumps(key)}: {json.dumps(value)},\n")
        out.write(' "sessions": [\n')
        out.write(",\n".join("  " + json.dumps(row) for row in rows))
        out.write("\n ]\n}\n")


def main():
    args = sys.argv[1:]
    option = lambda name, default=None: args[args.index(name) + 1] if name in args else default
    if option("--rows"):
        with open(option("--rows")) as file:
            kept = json.load(file)
        report(kept["sessions"], left_out=kept.get("excluded", ()))
        return
    troy, publish, scratch = option("--troy", "troy"), option("--publish"), option("--scratch")
    scratch = os.path.abspath(scratch) if scratch else None
    excluded = set(filter(None, (option("--exclude") or "").split(",")))
    shifts = {name: int(tokens) for name, tokens in (pair.split("=") for pair in filter(None, (option("--prefix-shift") or "").split(",")))}
    plain = [a for i, a in enumerate(args) if not a.startswith("--")
             and (i == 0 or args[i - 1] not in ("--troy", "--publish", "--scratch", "--exclude", "--prefix-shift"))]
    # Each manifest with the transcript dirs that follow it.
    batches = []
    for a in plain:
        if os.path.isfile(a):
            name = os.path.basename(a)
            name = name[len("manifest-"):] if name.startswith("manifest-") else name
            batches.append({"name": name[:-len(".json")] if name.endswith(".json") else name, "manifest": json.load(open(a)), "folders": []})
        elif os.path.isdir(a) and batches:
            batches[-1]["folders"].append(a)
    if not batches or not all(batch["folders"] for batch in batches):
        sys.exit(__doc__.strip().split("\n\n")[1])
    manifest = {"model": batches[0]["manifest"].get("model"), "effort": batches[0]["manifest"].get("effort")}
    unknown = set(shifts) - {os.path.basename(folder.rstrip("/")) for batch in batches for folder in batch["folders"]}
    if unknown:
        sys.exit("--prefix-shift names runs that were not given: " + ", ".join(sorted(unknown)))
    rows, missing, left_out = gather(batches, excluded, troy, scratch, shifts)
    if excluded:
        sys.exit("--exclude names sessions that are in no manifest: " + ", ".join(sorted(excluded)))
    rows = report(rows, missing, left_out)

    if publish:
        kept = ("label", "batch", "condition", "model", "requests", "tool_calls", "tools", "troy", "troy_calls", "troy_commands",
                "troy_requests", "troy_only_requests",
                "input", "cache_write", "cache_read", "output", "prompts", "outputs", "seconds", "check", "cost")
        published = [{**{key: row[key] for key in kept}, "outside": row["outside"], "temporary": row["temporary"],
                      **{key: row[key] for key in ("after", "sum_as", "carried", "prefix_shift") if key in row}}
                     for row in rows if not row.get("sum")]
        write_rows(publish, {"model": manifest.get("model"), "effort": manifest.get("effort"), "excluded": left_out}, published)


if __name__ == "__main__":
    main()
