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
several batches are given); say why wherever the results are shown.

--publish writes one row per session, the form kept in results/. No path of this machine is
meant to be in it. In what the audit reports, the folders the collector knows are written
as <home>, <the folder of all sessions>, <scratch> and <repository>; any other path that
starts at the root, in a home folder (~) or with a variable is written <elsewhere>; a
relative path is kept up to the step (..) that takes it out of those folders; and of a
command that never names the session's folder, or that ran before the folder was entered,
only the program's name is kept. The lines
printed while collecting show every report whole, as a lead to follow. What goes into the
file is printed once more at the end, to be read before the file is committed, and nothing
is written if a path is left all the same.

The sizes of Troy's own calls come from its usage log, which Troy keeps for 90 days:
collect within that time of preparing the sessions.

--rows reads such a file back and prints the same tables from it, so every number of the
tables can be worked out again without the transcripts: prices and comparisons are computed
from the prompt and output sizes of each request, which the rows carry. One list is not
printed from the rows, the first prompts by workflow run: it needs the transcript folders.
"""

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
# One of the things the audit reports, followed by the start of the command.
NEVER = "a command that never names the session's folder"
RELATIVE = " with a relative path: "
EARLY = "a command run before the session's folder was entered"

# Prices as multiples of the input price, as in Scripts/cost-model.py.
CACHE_WRITE, OUTPUT = 1.25, 5.0

# The checks of the handoff task that only the saved decision can satisfy; the others can be
# met from the code alone.
DECISION = {"half-even-case", "per-line", "mixed"}

# The size of a client's own fixed prefix (system prompt and built-in tools) that the
# sessions are priced at a second time. An assumption, not a measurement.
SMALL_PREFIX = 20_000

# A session started by a workflow hands its reply back with a call of this tool. The call is
# the reply, not part of the work.
REPLY = "SubagentHandback"

# Troy keeps its usage log this many days (usage.KeepDays), and `troy stats` looks no further
# back: a session's calls can be read from the log until then.
LOG_DAYS = "90"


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
    which also holds its Troy database and tool): an absolute path elsewhere (judged by where
    it lands, so one that climbs out of the home through .. is elsewhere), a step (`cd`) to a
    folder elsewhere, a relative path that climbs out (given with the folder it starts from),
    a home folder (~, $HOME), a relative path given to a file tool or a search with no folder
    given (both start where the session was started, which is not its folder), or the folder
    name of another session. A path that lands right in the scratch folder is a temporary
    file, however it is written. What a command runs before it changes into a folder by its
    full path also runs where the session was started: see `early`.
    Go's caches and the system's programs are ordinary. A shell command is followed roughly,
    one `cd` after another, so a subshell can hide a step; read what this reports as leads.
    What a here-document feeds to Troy's bridge is a JSON argument, not part of the command:
    its words are not followed (a path in it that starts at the root is still reported).
    """
    def temporary(path):
        """What the audit says of a path right in the scratch folder, or of that folder."""
        if not scratch or path == os.path.dirname(home):
            return None  # the folder of all sessions may lie there; it is not a temporary file
        if path == scratch:
            return "temporary file: (the scratch folder itself)"
        return "temporary file: " + os.path.basename(path) if os.path.dirname(path) == scratch else None

    found = []
    text = json.dumps(given)
    for path in re.findall(r"(?<![\w.-])/(?:tmp|home|root|Users|var|srv|opt|mnt)(?:/[^\s\"'\\);|&<>]*)?(?![\w.-])", text):
        straight = os.path.normpath(path)  # where it lands: <home>/shop/../../x is not in the home, nor is a folder named <home>2
        if (straight + "/").startswith(home + "/") or "/go-build" in path or "/.cache/" in path or path.startswith("/tmp/go"):
            continue
        if "/tool-results/" in path:
            continue  # the client's own copy of a long tool result of this session
        found.append(temporary(straight) or path)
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
            if re.match(r"(~|\$HOME|\$\{HOME\})(/|$)", word):
                found.append(word)  # the home folder of the user the sessions ran as
            origin = here  # where a relative path in this word starts
            if step:
                if word.startswith("/"):
                    here = os.path.normpath(word)
                    if not (here + "/").startswith(home + "/") and here != scratch:
                        found.append(temporary(here) or here)  # a step to a folder that is not the session's
                elif here is not None and word not in ("-", ""):
                    here = os.path.normpath(os.path.join(here, word))
            if (word == ".." or word.startswith("../") or "/../" in word) and not word.startswith("/"):
                where = os.path.normpath(os.path.join(origin, word)) if origin is not None else None
                if where is not None and (where + "/").startswith(home + "/"):
                    continue
                found.append(where is not None and temporary(where) or f"{word} from {origin or 'the start folder'}")
        if not command.lstrip().startswith(("cd /", "(cd /")) and home not in command:
            found.append(f"{NEVER}: {command[:80]}")
        else:
            found += [f"{EARLY}: {part[:80]}" for part in early(command, home)]
    else:
        if tool.lower() in ("grep", "glob") and not given.get("path"):
            found.append(f"{tool} with no folder")
        for key in ("file_path", "path", "notebook_path"):
            if isinstance(given.get(key), str) and given[key] and not os.path.isabs(given[key]):
                found.append(f"{tool}{RELATIVE}{given[key]}")
    return list(dict.fromkeys(found))  # each report once, in the order found


QUOTED = r"""'[^']*'|"(?:\\.|[^"\\])*"|\$\{[^}]*\}"""  # text that holds no command: a ; or | in it ends none
# A filter with no file to read: it can only cut what is piped into it.
FILTER = r"(head|tail)(\s+(-\S+|\d+))*$|grep(\s+-[a-qs-zA-QS-Z]+)*\s+[^\s-]\S*$|cut(\s+-\S+)+$"


def early(command, home):
    """What a shell command runs before it first changes into a folder by its full path.
    Until then it is where the session was started, which is not the session's folder, so a
    relative path there reaches other things. Ordinary before that step, and not returned:
    setting a variable, the words of a loop, printing (unless into a file), a filter with no
    file to read, a program of the session's own home called by its full path (Troy's bridge)
    and a command whose arguments are all full paths (those are reported apart when they
    lead elsewhere). A command that hides what it runs in a substitution is returned. Read
    roughly, like the rest: a variable is known only when the command itself set it."""
    # What a here-document feeds to a command is an argument: its lines go.
    body = re.sub(r"<<-?\s*['\"]?(\w+)['\"]?([^\n]*)\n(?:.*?\n)??\1\b", r"\2", command, flags=re.S).replace("\\\n", " ")
    parts, start = [], 0
    for end in re.finditer(QUOTED + r"|(&&|\|\||\|&|;|\n|\||(?<![>&])&(?![&>]))", body):
        if end.group(1):
            parts.append(body[start:end.start()])
            start = end.end()
    value, found = {}, []
    expand = lambda word: re.sub(r"\$\{?(\w+)\}?", lambda name: value.get(name.group(1), name.group()), word.strip("\"'"))
    for part in parts + [body[start:]]:
        part = re.sub(r"^[\s({]*(?:(?:do|then|else)\b\s*)?", "", part).strip()
        words = re.findall(r"(?:" + QUOTED + r"|[^\s\"'])+", part)
        if words and words[0] == "export":
            words = words[1:]
        while words and re.fullmatch(r"\w+=.*", words[0], flags=re.S):
            name, _, assigned = words[0].partition("=")
            value[name] = expand(assigned)
            words = words[1:]
        if not words:
            if "$(" in part or "`" in part:
                found.append(part)  # a variable set from what a command printed: X="$(cat notes.txt)"
            continue
        program, arguments = expand(words[0]), [expand(word) for word in words[1:] if not word.startswith("-")]
        if program in ("cd", "pushd") and arguments and arguments[0].startswith("/"):
            break
        bare = re.sub(QUOTED, "Q", part)
        quiet = (program in ("true", ":", "for", "done") or (program + "/").startswith(home + "/")
                 or (program in ("echo", "printf") and not re.search(r">(?!&|\s*/dev/null)", bare)) or re.match(FILTER, bare)
                 or (arguments and all(word.startswith("/") for word in arguments) and not program.startswith("/")
                     and program not in ("cd", "pushd")))
        if not quiet or "$(" in bare or "`" in bare or re.search(r'"[^"]*(\$\(|`)', part):
            found.append(part)
    return found


def only_troy(command):
    """Whether a shell command does nothing but call Troy's bridge: a request made of such
    commands is a round trip that Troy alone caused. Changing folder, setting a variable,
    looping over the calls, feeding a call with echo or printf, cutting what the calls print
    with head, tail, grep or cut and printing a separator do not make it more than that. The
    command is read roughly, not parsed: what cannot be placed counts as other work."""
    # What a here-document feeds to a call is an argument: its lines go, the rest of the line
    # that opens it stays.
    body = re.sub(r"<<-?\s*['\"]?(\w+)['\"]?([^\n]*)\n(?:.*?\n)??\1\b", r"\2", command, flags=re.S)
    body = body.replace("\\\n", " ")  # a continued line
    # Quoted text and ${...} hold no commands: a ; or | inside them does not end one. A command
    # substitution does run one, also inside double quotes, so it stays where it can be seen.
    keep = lambda found: "$(" if found.group()[0] == '"' and re.search(r"\$\(|`", found.group()) else "Q"
    body = re.sub(r"'[^']*'|\"(?:\\.|[^\"\\])*\"|\$\{[^}]*\}", keep, body)
    if "$(" in body or "`" in body:
        return False  # a command substitution runs a command of its own
    ends = r"&&|\|\||\|&|;|\n|\||(?<![>&])&(?![&>])"  # the last one is the & of a background job, not of 2>&1
    parts = [re.sub(r"^(?:do|then)\b\s*", "", part.strip()) for part in re.split(ends, body)]
    parts = [part for part in parts if part]
    # A call runs the bridge: by its path, or by a variable or quoted text followed by a tool's
    # name. A part that only names the bridge (cat troy-tool, T=./troy-tool) is not a call.
    calls = [part for part in parts if re.match(r"[^\s=]*troy-tool[^\s=]*(\s|$)|(\$\w+|Q)\s+troy_[a-z_]+(\s|$)", part)]
    # No work: a step, a word of a loop, text for a call, a variable, and a filter with no file
    # to read, which can only cut what the calls printed. Text sent into a file is work.
    quiet = r"(cd|echo|printf|for|done|true|:)(\s|$)|\w+=\S*$|" + FILTER
    other = [part for part in parts if part not in calls
             and (not re.match(quiet, part) or re.search(r">(?!&|\s*/dev/null)", part))]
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
            if entry.get("isApiErrorMessage") or message.get("model") == "<synthetic>":
                continue  # the client's own line for a request that failed: nothing was sent or answered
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
    alone = lambda calls: all(shell(name) and only_troy(command) for name, command in calls)
    with_troy = [calls for calls in called.values() if any(shell(name) and "troy-tool" in command for name, command in calls)]
    # What the session did last: its last request with a call other than the reply.
    worked = [calls for calls in called.values() if any(name != REPLY for name, _ in calls)]
    return {
        "model": model, "requests": len(responses), "tool_calls": sum(tools.values()), "tools": tools,
        "troy_commands": troy_commands, "troy_requests": len(with_troy),
        "troy_only_requests": sum(1 for calls in with_troy if alone(calls)),
        "troy_only_last": bool(worked) and alone(worked[-1]),
        "outside": sorted({anonymous(o, home, scratch) for o in outside if not o.startswith("temporary file: ")}),
        "temporary": sorted({o[len("temporary file: "):] for o in outside if o.startswith("temporary file: ")}),
        "prompts": prompts, "outputs": outputs,
        "seconds": round((last - first).total_seconds()) if first and last else None, **total,
    }


def troy_calls(run, troy):
    """What the session itself called, from Troy's own usage log: the log's totals at the end
    of the session less what was in it when the session began ("seeded"). A session that was
    not the last one to use the database has its end recorded in the manifest ("until").
    Troy drops log entries older than LOG_DAYS days: collect before then."""
    if "db" not in run:
        return {}
    if "until" in run:
        after = run["until"]
    else:
        done = subprocess.run([troy, "--db", run["db"], "stats", "--json", "--days", LOG_DAYS],
                              capture_output=True, text=True, env={**os.environ, "TROY_USAGE": "off"})
        if done.returncode != 0:
            sys.exit(f'{run["label"]}: troy stats failed: {done.stderr.strip()}')
        after = {tool["name"]: tool for tool in json.loads(done.stdout)["tools"]}
    for name, before in run.get("seeded", {}).items():
        if any(after.get(name, {}).get(key, 0) < before[key] for key in ("calls", "argument_tokens", "result_tokens")):
            sys.exit(f'{run["label"]}: Troy\'s usage log no longer holds what was in it when the session was prepared '
                     f'(it keeps {LOG_DAYS} days), so the session\'s own calls cannot be told from it')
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
    is written once, every later request reads the prompt before it and writes what was added
    (a prompt that came out smaller reads no more than itself), and output costs OUTPUT. `shift` moves every prompt by a constant, to price the same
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
        cost += read * min(before, now) + CACHE_WRITE * max(0, now - before)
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
    """An audit report with the folders the collector knows written by their role. Any other
    path stays: in the lines the collector prints it is the lead to follow."""
    for path, name in ((home, "<home>"), (os.path.dirname(home), "<the folder of all sessions>"), (scratch, "<scratch>"),
                       (os.path.dirname(os.path.dirname(HERE)), "<repository>")):
        if path:
            # Only a whole folder: /x/scratch2 is not <scratch>2, which would keep "2" of a path elsewhere.
            text = re.sub(re.escape(path) + r"(?![^/\s\"'\\);|&<>])", lambda _: name, text)
    return text


# The folders `anonymous` names, with how deep each lies in a folder that is also named:
# a session's home is one step below the folder of all sessions.
KNOWN = (("<home>", 1), ("<the folder of all sessions>", 0), ("<scratch>", 0), ("<repository>", 0))
# What starts a path that is not relative: the root, a home folder, a variable.
ROOTED = re.compile(r"""["']?[/~$]""")
# Such a start in rows that are about to be published. /tmp and /dev/null are on every
# machine these scripts run on and say nothing about this one.
LEFT = re.compile(r"""(?<![\w.>~$}*?\]/-])(?:~[\w.-]*/|\$\{?\w+\}?/|/(?!(?:tmp|dev/null)(?![\w./-]))(?=[\w.~-]))[^\s"'\\);|&<>]*"""
                  r"""|<(?:home|the folder of all sessions|scratch|repository)>[^/\s"'\\);|&<>][^\s"'\\);|&<>]*""")


def placed(path):
    """A folder or a file as a published row names it."""
    for name, _ in KNOWN:
        if path == name or path.startswith(name + "/"):
            parts = path.split("/")
            return path if ".." not in parts else "/".join(parts[:parts.index("..")] + ["<elsewhere>"])
    return "<elsewhere>" if ROOTED.match(path) and path not in ("/tmp", "/dev/null") else path


def climbed(path, origin):
    """A relative path as a published row keeps it: as the session typed it for as long as it
    stays in the folders the collector knows, and <elsewhere> after the step that leaves them."""
    if ROOTED.match(path):
        return "<elsewhere>"
    depth = 0
    for name, below in KNOWN:
        if origin == name or origin.startswith(name + "/"):
            depth = below + len([part for part in origin[len(name):].split("/") if part])
    parts = path.split("/")
    for place, part in enumerate(parts):
        if part == "..":
            depth -= 1
            if depth < 0:
                more = any(rest not in ("", ".") for rest in parts[place + 1:])
                return "/".join(parts[:place + 1] + (["<elsewhere>"] if more else []))
        elif part not in ("", "."):
            depth += 1
    return path


def published(report):
    """An audit report as a published row keeps it. Nothing in it names a folder or a file of
    this machine but the ones the collector knows by their role: a path that starts at the
    root, in a home folder (~) or with a variable is written <elsewhere>, a relative path is
    kept up to the step (..) that takes it out of those folders, and of a command that never
    names the session's folder, or that ran before the folder was entered, only the program's
    name is kept."""
    for kind in (NEVER, EARLY):
        if report.startswith(kind):
            program = report[len(kind):].lstrip(": ").split()[:1]
            return kind + (": " + program[0] if program and re.fullmatch(r"[\w.+-]+", program[0]) else "")
    tool, relative, path = report.partition(RELATIVE)
    if relative:
        return (tool if re.fullmatch(r"\w+", tool) else "a tool") + RELATIVE + climbed(path, "")
    path, climbs, origin = report.partition(" from ")
    if climbs:
        return f"{climbed(path, origin)} from {placed(origin)}"
    words = []
    for word in report.split(" "):
        words.append(placed(word))
        if words[-1] != word:
            break  # nothing is kept of what follows a path that was not
    return " ".join(words)


def rank_test(one, other):
    """The two-sided p of the rank-sum (Mann-Whitney) test, ties at their middle rank. Exact
    for samples of any size: the ways to split the pooled sessions in two are counted by their
    rank sum, not gone through one by one."""
    values = sorted(one + other)
    rank, i = {}, 0
    while i < len(values):
        j = i
        while j < len(values) and values[j] == values[i]:
            j += 1
        rank[values[i]] = i + 1 + j  # twice the middle rank, which is a whole number
        i = j
    ranks = [rank[v] for v in one] + [rank[v] for v in other]
    expected = len(one) * (len(ranks) + 1)  # twice the rank sum expected of `one`
    distance = abs(sum(ranks[:len(one)]) - expected)
    ways = [{} for _ in range(len(one) + 1)]  # ways[k][s]: the choices of k sessions whose ranks add up to s
    ways[0][0] = 1
    for r in ranks:
        for k in range(len(one) - 1, -1, -1):
            for s, count in ways[k].items():
                ways[k + 1][s + r] = ways[k + 1].get(s + r, 0) + count
    extreme = sum(count for s, count in ways[len(one)].items() if abs(s - expected) >= distance)
    return extreme / math.comb(len(ranks), len(one))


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
            finished = [(folder, p) for folder in batch["folders"] for p in [transcript(folder, run["label"])] if p]
            if not finished:
                missing.append(label)
                continue
            if len(finished) > 1:
                sys.exit(f"{label} finished in more than one transcript dir: " + ", ".join(folder for folder, _ in finished))
            where, path = os.path.basename(finished[0][0].rstrip("/")), finished[0][1]
            # A label is not a key: another batch has the same ones. The prompt names the folder.
            with open(path) as lines:
                asked = next((entry for entry in map(json.loads, lines) if entry.get("type") == "user"), {})
            if json.dumps(run["folder"])[1:-1] not in json.dumps(asked.get("message")):
                sys.exit(f"{label}: the session in {path} was not given {run['folder']}; is the transcript dir another batch's?")
            others = names - {os.path.basename(os.path.dirname(run["folder"]))}
            row = {"label": label, "batch": batch["name"], "condition": run["condition"], **usage(path, run, others, scratch),
                   "check": score(run), "troy": troy_calls(run, troy), "run": where}
            if (shifts or {}).get(where):
                row["prefix_shift"] = shifts[where]
            if "after" in run:
                # The session it continues is in an earlier batch, under the label alone.
                earlier = [r["label"] for r in rows if r["label"].split("@")[0] == run["after"]]
                if len(earlier) > 1:
                    sys.exit(f'{label} continues {run["after"]}, which is in more than one batch: ' + ", ".join(earlier)
                             + "; leave out the ones it does not continue with --exclude")
                row["after"] = earlier[0] if earlier else None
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
        if not check["of"] and check["failed"]:
            print(f'{"":<10} {check["failed"][0].strip()}')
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
    bare = [start(row) for row in rows if re.search(r"none\d*$", row["condition"]) and row["prompts"]]
    if not bare:
        sys.exit("no session without Troy among these: the smaller prefix is set from their first prompt, "
                 "so give a batch with a condition that ends in 'none' as well")
    shift = SMALL_PREFIX - middle(bare)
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
            right = lambda row: row["check"]["of"] and not (set(row["check"]["failed"]) & DECISION)
            # A chain that is wrong and has no finished correction that is right did not reach the right result.
            open_ends = [row["label"] for row in base if not right(fixed.get(row["root"], row))]
            if open_ends:
                print(f'not in {name[:-len("+fix")]}/right, wrong and without a finished correction: ' + ", ".join(open_ends))
            sums += [dict(fixed.get(row["root"], row), condition=name[:-len("+fix")] + "/right")
                     for row in base if right(fixed.get(row["root"], row))]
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
            if all("troy_only_last" in row for row in group):
                print(f'  {condition} sessions whose last request before the reply held nothing but Troy calls: '
                      f'{sum(1 for row in group if row["troy_only_last"])}/{len(group)}')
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


def main():
    args = sys.argv[1:]
    option = reader(args, __doc__.strip().split("\n\n")[1])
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
            name = name[:-len(".json")] if name.endswith(".json") else name
            if any(batch["name"] == name for batch in batches):
                sys.exit(f"two manifests are called {name}: label@batch would not say which session is meant")
            batches.append({"name": name, "manifest": json.load(open(a)), "folders": []})
        elif os.path.isdir(a) and batches:
            batches[-1]["folders"].append(a)
        else:
            sys.exit(f"{a}: neither a manifest nor a transcript dir that follows one")
    if not batches or not all(batch["folders"] for batch in batches):
        sys.exit(__doc__.strip().split("\n\n")[1])
    manifest = {"model": batches[0]["manifest"].get("model"), "effort": batches[0]["manifest"].get("effort")}
    mixed = sorted({f'{batch["manifest"].get("model")} at {batch["manifest"].get("effort")}' for batch in batches})
    if len(mixed) > 1:
        sys.exit("the batches are not of one model and effort, and their sessions would be pooled: " + ", ".join(mixed))
    unknown = set(shifts) - {os.path.basename(folder.rstrip("/")) for batch in batches for folder in batch["folders"]}
    if unknown:
        sys.exit("--prefix-shift names runs that were not given: " + ", ".join(sorted(unknown)))
    rows, missing, left_out = gather(batches, excluded, troy, scratch, shifts)
    if excluded:
        sys.exit("--exclude names sessions that are in no manifest: " + ", ".join(sorted(excluded)))
    rows = report(rows, missing, left_out)

    if publish:
        kept = ("label", "batch", "condition", "model", "requests", "tool_calls", "tools", "troy", "troy_calls", "troy_commands",
                "troy_requests", "troy_only_requests", "troy_only_last",
                "input", "cache_write", "cache_read", "output", "prompts", "outputs", "seconds", "check", "cost")
        # What accept.py said of a project it could not score stays on this machine, too.
        sessions = [{**{key: row[key] for key in kept},
                     "check": {**row["check"], "failed": [name if not name.startswith("accept.py: ") else "accept.py could not score the project"
                                                         for name in row["check"]["failed"]]},
                     "outside": sorted({published(found) for found in row["outside"]}), "temporary": row["temporary"],
                     **{key: row[key] for key in ("after", "sum_as", "carried", "prefix_shift") if key in row}}
                    for row in rows if not row.get("sum")]
        # Nothing of this machine goes out: a path here means the cleaning above missed one.
        left = sorted({found.group() for found in LEFT.finditer(json.dumps(sessions, ensure_ascii=False))})
        if left:
            sys.exit(f"not published: {len(left)} paths of this machine are in the rows, the first is {left[0]}")
        write_rows(publish, {"model": manifest.get("model"), "effort": manifest.get("effort"), "excluded": left_out}, sessions)
        written = sorted({found for row in sessions for found in row["outside"] + row["temporary"]})
        if written:
            print()
            print(f"what the audit reports in {publish} (read it before the file is committed):")
            for found in written:
                print("  " + found)


if __name__ == "__main__":
    main()
