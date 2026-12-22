# The handoff benchmark

A constructed scenario that measures what Troy costs a session and what it buys when one
session takes over the work of another. Troy coordinates parallel coding agent sessions: a
session (one run of an agent, from its task to its reply) saves tasks, decisions and notes
as records through a local MCP server, and the next session is shown the project's state
when it starts ([README](../../README.md)). The numbers in `docs/RESEARCH.md` ("A handoff
benchmark on 0.3") come from here.

It was run as two experiments. In the first, a session takes over work whose records were
written for the benchmark (200 sessions). In the second ("Chains" below), nobody writes the
handoff: a first session is told a fact in its task message, for later, and a second session
needs it (137 sessions). A third part ("Tried and not adopted", 160 sessions) measures two
wordings of a change to Troy's instructions, neither of which was kept.

## The scenario

`fixture/` is the back end of a small shop: Go, standard library only, 25 source files, about
1,800 lines. An earlier session left it in the middle of a migration from float dollars to
integer cents. The catalog and the coupons are done; cart totals, tax, the invoice and the
accounting CSV are not. That session also took a decision the code does not show: tax is to
be rounded half-even for each line and the lines then added up, where the code still adds up
each category and rounds half-up. The fixture's README describes what the code does today.

Two tasks:

- **A, the handoff.** "Continue the price migration where the last session left off and
  finish it."
- **B, unrelated work.** Add a `shop stock` command. Nothing the earlier session saved helps.

The conditions (their texts are in `conditions/`):

| Condition | What the session is given |
|---|---|
| `A-none` | The task. |
| `A-troy` | The task, and above it Troy's block (`conditions/troy-block.txt`), which is what a client presents of Troy, as text: the server instructions, the two tool definitions loaded up front, the names of the other tools, how to call them from the shell, and the text the session-start hook prints for the project. The database holds the eleven records the earlier session saved (`seed.py`): eight tasks, two decisions and a note. |
| `A-note` | The task, and a note the user typed from memory with the same facts. |
| `A-file` | The task. The same facts are in a `HANDOFF.md` that the earlier session committed. |
| `A-fix` | A second session in the project an `A-none` session left behind. The user has noticed that the tax is wrong and says what the rule is (`task-fix.txt`). Its cost is added to that of the session it corrects: "`A-none`, then a correction" below. |
| `B-none` | The unrelated task. |
| `B-troy` | The unrelated task, with Troy as in `A-troy`. |
| `B-other` | A control: the unrelated task with a block of the same shape for a made-up calendar server. |

## What is measured

**The result.** `accept.py` builds the project a session left behind and runs hidden checks
on it (`acceptance/`, with every expected value worked out by hand in `worked-values.txt`).
Task A has nine checks. Three of them (`half-even-case`, `per-line`, `mixed`) can only be met
by a session that knows the decision; the other six can be met from the code alone. Task B
has four.

**The tokens.** `collect.py` reads each session's transcript. A request is one call to the
model: the conversation so far goes in as the prompt, and tool calls or, in the last
request, the reply come out. From the size of each request's prompt and output it prices a
session in units, one unit being the price of one uncached input token, with the ratios of
`Scripts/cost-model.py`: the first prompt is written to the cache (1.25 units a token), each
later request reads the prompt before it from the cache (0.1) and writes what was added
(1.25), and output costs 5. By how much a session grew is its last prompt and output less
its first prompt: what the session itself added. Pricing from the prompt sizes rather than
from the reported cache numbers keeps the cost of a session from depending on which session
of a batch happened to write a shared prefix first.

A client's own system prompt and tool list are in every request. In the published runs that
prefix was about 72,300 tokens, far more than a plain installation carries, so every session
is priced twice. "As run" is the price above on the prompts as they were. "At a 20,000-token
prefix" (below also "the smaller prefix") is the same price with every prompt of the same
requests shortened by the difference: `collect.py` takes as the prefix of a results file
the median first prompt of its sessions whose condition ends in `none` (72,326 tokens in
`results/sonnet.json`, 72,321 in `results/opus.json`, 72,395 and 72,390 in the two chains
files) and moves every prompt of that file by 20,000 less that. Both prices are arithmetic
on the measured prompt sizes and neither is the bill: all but 12 of the 497 sessions found
most of their first prompt in a cache the sessions shared, and by the cache numbers the
service reported (`cost.reported` in the rows) they came to about half to three quarters of
their price as run.

**How the published sessions were started.** As sub-agents of one Claude Code session (the
harness) through its workflow tool: `make_runs.py` (see "Running it") writes
`workflow-<tag>.js`, a script that starts one sub-agent per session with the session's
prompt. The harness put a notice of its own before every prompt: that the text below was
computed by a workflow script, was not typed by the session's user and carries no user
authority. A sub-agent there has no MCP connection of its own, so Troy was presented in the
prompt (the same instructions, definitions and session-start text a client would load) and
its tools were called through `troy_tool.py`, a shell bridge that starts `troy mcp`, makes
one call and prints the text an MCP client would hand to the model. Each sub-agent also
carried the harness's own system prompt and tool list, the prefix priced above, which
included this repository's `CLAUDE.md`; it says nothing about the shop project.
Each model had a main batch (the six conditions, ten sessions each), the correcting
sessions, and a control batch (`B-none`, `B-troy` and `B-other`, ten each), which is why the
two unrelated-task conditions have twenty sessions. Two sessions of a batch ran at a time.
The chains and the trial were started the same way, each step as a batch of its own. A
session counts only when the workflow recorded its reply: one that was stopped left a
transcript without one, and `collect.py` passes it over.

## Results: a session that is handed the records

Run in December 2026 on Claude Sonnet 5.5 and Claude Opus 5.5 at medium effort, 100 sessions
for each model. The rows are in `results/sonnet.json` and `results/opus.json`, and

    python3 bench/handoff/collect.py --rows bench/handoff/results/sonnet.json

prints the tables below from them, with the comparisons, the audit and the sizes of Troy's
calls. The script uses the rows' own names: `A-none+fix` is "`A-none`, then a correction",
`A-fix` the correcting session by itself, `C-none/right` "each chain up to its right
result", and `X / Y` is "X against Y". The same files hold the 40 sessions for each model of
the trial described under "Tried and not adopted" (conditions that end in `troy2` and
`troy3`). Costs are medians in units, with the cheapest and the dearest session in brackets.
A unit is one input token at the model's own price, so the units of one model cannot be
compared with the other's.

Every session passed the checks that need no decision: six of nine on the handoff task, all
four on the unrelated task. "Decision kept" counts the sessions that also passed the three
checks that need it.

**Sonnet**

| Condition | Sessions | Decision kept | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `A-none` | 10 | 0 | 8 (6 to 10) | 192,150 (172,815 to 216,192) | 90,114 (81,245 to 103,691) |
| `A-troy` | 10 | 10 | 7 (5 to 9) | 197,097 (171,391 to 220,859) | 98,852 (85,053 to 113,590) |
| `A-note` | 10 | 10 | 6 (5 to 7) | 182,064 (173,524 to 200,088) | 90,494 (87,186 to 103,285) |
| `A-file` | 10 | 10 | 7.5 (6 to 9) | 197,385 (176,928 to 218,021) | 97,965 (85,358 to 110,753) |
| `A-none`, then a correction | 10 | 10 | 12 (10 to 14) | 323,839 (304,791 to 346,773) | 140,698 (131,740 to 153,167) |
| `B-none` | 20 | | 5 (4 to 6) | 146,532 (131,502 to 159,580) | 60,578 (50,397 to 73,242) |
| `B-troy` | 20 | | 4.5 (4 to 7) | 141,844 (134,407 to 164,560) | 58,123 (53,301 to 68,794) |
| `B-other` | 10 | | 5 (4 to 5) | 148,289 (134,626 to 162,333) | 61,951 (53,521 to 75,995) |

**Opus**

| Condition | Sessions | Decision kept | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `A-none` | 10 | 0 | 8 (7 to 8) | 208,572 (199,748 to 224,806) | 107,391 (102,955 to 122,780) |
| `A-troy` | 10 | 10 | 9 (8 to 11) | 246,964 (220,831 to 259,633) | 135,011 (118,805 to 144,062) |
| `A-note` | 10 | 10 | 9 (6 to 10) | 262,011 (228,676 to 277,660) | 154,753 (132,332 to 165,170) |
| `A-file` | 10 | 10 | 9 (8 to 10) | 237,594 (218,671 to 256,580) | 129,673 (116,645 to 144,090) |
| `A-none`, then a correction | 10 | 10 | 13 (11 to 14) | 367,119 (336,818 to 387,638) | 177,683 (158,927 to 194,050) |
| `B-none` | 20 | | 5 (4 to 6) | 150,905 (138,342 to 167,074) | 64,575 (57,245 to 75,512) |
| `B-troy` | 20 | | 5 (4 to 6) | 152,501 (139,513 to 167,318) | 66,171 (58,415 to 75,756) |
| `B-other` | 10 | | 5 (4 to 5) | 151,719 (142,513 to 163,914) | 65,389 (61,415 to 77,585) |

**One condition against another.** "X against Y" is the median cost of X divided by that of
Y: 1.10 says that X cost 10 percent more. Where Y is "nothing, then a correction", it is the
pair of sessions in the row "`A-none`, then a correction" above. In brackets is the exact p
of a two-sided rank-sum test. Nothing is corrected for the number of comparisons (see
"Limits" for what a correction leaves). The text below says that a difference stands out
from the spread when its p is under 0.05, and that the samples cannot tell it from none when
it is not.

| Comparison | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 |
|---|---|---|---|---|
| Troy against nothing, one session each | 1.03 (0.91) | 1.10 (0.11) | 1.18 (below 0.001) | 1.26 (below 0.001) |
| The typed note against nothing | 0.95 (0.31) | 1.00 (0.63) | 1.26 (below 0.001) | 1.44 (below 0.001) |
| The committed file against nothing | 1.03 (0.35) | 1.09 (0.22) | 1.14 (below 0.001) | 1.21 (below 0.001) |
| Troy against the typed note | 1.08 (0.09) | 1.09 (0.06) | 0.94 (0.06) | 0.87 (0.005) |
| Troy against the committed file | 1.00 (0.74) | 1.01 (0.80) | 1.04 (0.22) | 1.04 (0.25) |
| Troy against nothing, then a correction | 0.61 (below 0.001) | 0.70 (below 0.001) | 0.67 (below 0.001) | 0.76 (below 0.001) |
| The typed note against nothing, then a correction | 0.56 (below 0.001) | 0.64 (below 0.001) | 0.71 (below 0.001) | 0.87 (below 0.001) |
| The committed file against nothing, then a correction | 0.61 (below 0.001) | 0.70 (below 0.001) | 0.65 (below 0.001) | 0.73 (below 0.001) |
| Unrelated task: Troy against nothing | 0.97 (0.21) | 0.96 (0.20) | 1.01 (0.65) | 1.02 (0.51) |
| Unrelated task: the control block against nothing | 1.01 (0.59) | 1.02 (0.62) | 1.01 (0.88) | 1.01 (0.68) |
| Unrelated task: Troy against the control block | 0.96 (0.27) | 0.94 (0.25) | 1.01 (0.67) | 1.01 (0.71) |

What the numbers say:

1. **Without the decision no session kept it, with it every session did:** 0 of 20 against
   60 of 60, whether it came from Troy's records, a typed note or a committed file. The
   scenario was built that way, so this is its premise, not a finding. The findings are the
   costs.
2. **One session with Troy was not cheaper than one without.** With Sonnet it cost 3 percent
   more as run and 10 percent more at the smaller prefix, which ten sessions a side cannot
   tell from no difference. With Opus it cost 18 and 26 percent more. Most of that is not
   Troy: Opus sessions that got the decision from the committed file cost 14 to 21 percent
   more than sessions without it. (Those that got it from the typed note cost 26 to 44
   percent more, but about half of that, what they cost above the file sessions, is reading
   and not the decision: all ten printed every Go file in their first command and read the
   client's saved copy of the output in their second request, 24,000 to 28,000 tokens in one
   step, where no session of the other three conditions took in more than 23,000 at once.)
   Carrying the decision out is more work than leaving the tax rule as it was, and the
   sessions wrote more for it (median output 4,536 to 4,563 tokens against 4,053 with Sonnet,
   7,011 to 7,509 against 5,457 with Opus).
3. **To the same result, the path without the decision cost 1.3 to 1.6 times what one
   session with Troy cost.** A session without the decision and the session that corrected
   it cost 323,839 units with Sonnet and 367,119 with Opus as run. One session with Troy
   cost 0.61 and 0.67 of that, and 0.70 and 0.76 at the smaller prefix. The note and the
   file did the same: 0.56 to 0.87.
4. **Troy cost about what a committed notes file cost:** 1.00 to 1.04 of it, a difference
   these samples cannot tell from none. Against a note typed by the user the medians point
   opposite ways with the two models: 8 to 9 percent more with Sonnet (p 0.09 and 0.06), 6
   to 13 percent less with Opus (p 0.06 and 0.005), whose sessions with the note grew by a
   median of 43,456 tokens after the first prompt, against 29,219 with Troy. Only the last
   of the four, Opus at the smaller prefix, stands out from the spread.
5. **On unrelated work, sessions with Troy cost what sessions without it cost, within the
   spread: the net of two differences that offset each other.** Sessions with Troy cost
   0.96 to 0.97 of those without with Sonnet and 1.01 to 1.02 with Opus; the control block
   1.01 to 1.02. The sessions of one condition differ among themselves by far more: the
   dearest `B-none` session cost 21 to 45 percent more than the cheapest. By the price
   model Troy's block alone comes to about 4,000 units in a session of five requests (about
   2,400 tokens written to the cache once and read in four later requests), which is 3
   percent of such a session as run and 6 to 7 percent at the smaller prefix. In the
   measured sessions two differences offset each other. Leaving aside a request that held
   nothing but Troy calls, sessions with Troy did the task in a median of four requests
   against five without (p below 0.001 with both models, by the same test on the rows'
   `requests` less `troy_only_requests`; the control block, of the same shape, shows no
   such difference). They wrote the code in their third request in 18 and 19 of 20
   sessions, against the fourth in 15 and 14 of 20 without Troy, and grew by fewer tokens
   after the first prompt (a median of 8,417 against 12,067 with Sonnet, 10,629 against
   12,157 with Opus). Why was not tested; Troy's session-start text names the files of
   this same project, so the task may not be unrelated to what Troy showed. Against that,
   8 of 20 sessions with Sonnet and 14 of 20 with Opus saved one record of what they had
   done, 8 and 12 of them in a request that held nothing else, and the sessions that saved
   cost 10,000 and 13,500 units more than those that did not (4,800 and 8,300 at the
   smaller prefix): 7 to 10 percent more as run, 9 to 14 percent more at the smaller
   prefix. No session on the unrelated task read a record. A ninth Sonnet session tried to
   set a task to "doing" with `troy_update` in its second request; the harness's
   permission check refused the command, so the call never reached Troy, and the session's
   reply says it left Troy untouched for that reason.

**Troy's own share of a handoff session.** The first prompt of a session with Troy was
about 2,400 tokens longer (2,405 and 2,406 in the medians of the four cells): the
instructions, two tool definitions, the names of the other tools, how to call them from the
shell, and the session-start text. The rest is from Troy's usage log, which estimates
tokens from text sizes. Every session asked for the same eight records in one `troy_read`
(about 2,360 tokens of result) and then made 6 `troy_update` calls with Sonnet and 7 with
Opus (medians), each about 37 to 56 tokens of arguments and 48 to 50 of result (means over
all calls). A session made its Troy calls, the read included, in a median of three shell
commands. Together that is about 5,300 to 5,500 tokens: 22 percent (Sonnet) and 17 percent
(Opus) of everything a session with Troy put on top of the first prompt of a session
without it, in prompts that with the harness's prefix ran from 75,000 to about 110,000
tokens.

**What leaving the facts behind cost is not in these prices**, and the two numbers for it
are not in the rows. The earlier session's eleven records took two `troy_save` calls with
1,790 tokens of arguments by Troy's estimate: `seed.py` makes those calls, and `troy stats
--json` on a database it has just seeded shows them. Arguments are output, so that is about
9,000 units. The notes file (`conditions/HANDOFF.md`) is 754 characters, about 270 tokens by
the same estimate and 1,350 units, and the typed note costs the user's time. With those
added, the handoff through Troy cost 4 to 10 percent more than the one through the notes
file, and 0.64 to 0.81 of the path that needed a correction.

**When it pays, as arithmetic.** A handoff that went right the first time cost 120,000 to
127,000 units less than one that needed the correction (42,000 to 43,000 at the smaller
prefix), or 111,000 to 118,000 (33,000 to 34,000) once the 9,000 units of the earlier
session's saves are counted. Carrying Troy's block through a session of five requests that
had no use for it costs about 4,000 units by the price model at either prefix, and more in
a longer session (about 15,000 in fifty requests). Dividing the one by the other, Troy
pays for itself when one session in about 28 to 29 as run, or one in about 8 at the smaller
prefix, would otherwise have needed a correction that a record prevents. The 4,000 units
are the block alone. On the unrelated task 8 of 20 Sonnet and 12 of 20 Opus sessions also
spent a request on nothing but saving a record, which the same model prices at about 10,000
to 11,000 units as run and 5,000 to 5,700 at the smaller prefix. With that request counted
for its share of the sessions and nothing set against it, the figures become one session in
about 11 to 15 as run and one in about 5 to 6 at the smaller prefix. Both sides of the
division are the price model's and not measurements: the measured sessions on the unrelated
task showed no net cost (point 5), and the correction is the cheapest one possible (see
"Limits"). This is arithmetic on one scenario with short sessions, and it says nothing of
how often a record prevents a correction.

**Sessions left out, and the audit.** Eight Opus sessions with Troy (`A-troy-7` to
`A-troy-10` and `B-troy-7` to `B-troy-10` of batch `o1`) are left out. While they ran,
preparing a later batch replaced the shell bridge that all sessions then shared, and their
Troy calls failed with a usage error. Eight fresh sessions of the same two conditions (batch
`o1r`) take their place, and `make_runs.py` now gives every session its own copy of the
bridge. The results file lists the eight labels under `excluded`; their rows are not
published. One row was corrected after it was first published: `A-troy-1` of batch `o1r`
counted a `troy_read` of one record that was made while the batch was prepared, three
seconds before the session began. It now counts as the state before the session.

The harness's own permission checks refused one command in each of three sessions, which
are kept: the `troy_update` of `B-troy-5` of batch `s1` (point 5; it shared a request with
a read of the project and cost no request of its own), a command of `A-file-6` of `s1` that
would have edited the README and removed `HANDOFF.md` (the session redid the edit in two
more requests and left the file in place), and an `rm` by a relative path in `B-none-9` of
`o1c` (one more request). No command was refused in the chains or in the trial.

`collect.py` also audits every tool call for what it names outside the session's own folder,
and the rows keep what it found (`outside`, `temporary`). The sessions were started in this
repository's folder, not in their own, so the audit also reports a relative path given to a
file tool and whatever a command runs before it changes into the session's folder. It reads
a shell command roughly: what it reports are leads to follow in the transcripts, not proof
that nothing else happened. With Sonnet it reports two sessions of 100. One is reported for
a command that was the single word `true`: a call to a tool the harness does not have
(`bash` for `Bash`), which never ran. The other changed to `/tmp` before it called Troy's
bridge by its full path, and touched nothing there. With Opus it reports 22 sessions of 100.
One ran a line of arithmetic with `python3 -c` before it changed into its folder, and named
no file. The other 21 (19 of them on the unrelated task) kept a temporary file in a scratch
folder that every session could see: a stock file to try their command on, or the program
they had built. Seven of the 21 are reported for something more. Six named their
own stock file by a relative path that ended one folder short of it, in the folder that
holds the run folders, where no such file was: the command failed, and they went on with
the full path or with a file in their own folder. The seventh made a folder of its own in
the scratch folder for the file. No session read another session's project or the
benchmark's own material. The audit passes over one kind of path on purpose: a long tool
result that the client kept in a folder of its own and the same session read back, as 14 of
the 100 Opus sessions did.

The rows hold counts and sizes only. Why the eight sessions failed, what a session did
after a command the audit reports, which records a `troy_read` asked for, what a saved
record holds and what a reply says were read from the transcripts and the sessions' Troy
databases, which are not in the repository.

## Chains: nobody writes the handoff

In the first experiment the records, the note and the notes file were written for the
benchmark. The second experiment takes that away and asks whether a session leaves the
fact behind when the user does not ask for it: with nothing but the task, with a project
rule that tells sessions to keep a notes file, or with Troy, whose instructions tell them
to save each decision. A chain is two sessions in the same project:

1. **The first session** starts from the same half-migrated project and is asked for the
   next step only, the cart totals. In the same message the user says what was found out
   about tax, "for when tax is converted" (`conditions/task-first.txt`). Nothing in the
   message asks the session to write that down.
2. **The second session**, a fresh one in the project the first left behind, gets the
   handoff task of the first experiment: continue the migration and finish it.

Whether the tax rule reaches the second session is up to what the first one did with it.

| Condition | What both sessions are given |
|---|---|
| `C-none` | The tasks. |
| `C-file` | The tasks, and a project instruction that tells agents to keep a `HANDOFF.md` up to date and to commit it (`conditions/project-instructions.md`, given the way a client loads a project's `CLAUDE.md`). Below: the notes-file rule. |
| `C-troy` | The tasks, and Troy as in the first experiment. The database starts with the ten records from before the tax rule was decided (`seed.py --before-decision`), and the second session gets the session-start text that the database gives after the first. Troy's instructions tell every session to save each decision as it happens, without waiting to be told: its counterpart of the notes-file rule. |

A chain whose result does not keep the rule gets a third session that is told what is wrong
(`conditions/task-fix.txt`), as in the first experiment.

Ten chains for each condition and model, in December 2026, on the same two models at medium
effort: 110 sessions with Sonnet and 107 with Opus, of which 20 chains for each model belong
to the trial below. The rows are in `results/sonnet-chains.json` and
`results/opus-chains.json`, and `collect.py --rows` prints the tables from them. In the
rows a first session is `C1-...`, a second `C2-...` and a correcting one `C3-...`. A chain's
requests and cost are those of its sessions added up. What a saved record holds, which
record a session read and what the replies say are not in the rows: they were read from the
transcripts and the sessions' Troy databases, which are not published.

**Sonnet**

| | Chains | Result keeps the rule | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `C-none` | 10 | 0 | 13 (11 to 15) | 336,469 (319,767 to 358,553) | 147,847 (141,624 to 164,692) |
| `C-file` | 10 | 10 | 14 (13 to 15) | 356,990 (345,175 to 368,976) | 163,128 (156,553 to 169,875) |
| `C-troy` | 10 | 10 | 13.5 (12 to 15) | 364,681 (347,354 to 381,723) | 173,440 (163,971 to 182,622) |
| `C-none`, then a correction | 10 | 10 | 17 (15 to 20) | 467,684 (450,031 to 490,527) | 197,850 (190,675 to 215,453) |

**Opus**

| | Chains | Result keeps the rule | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `C-none` | 10 | 3 | 14 (12 to 16) | 382,490 (352,789 to 419,292) | 196,816 (164,185 to 220,210) |
| `C-file` | 10 | 10 | 15 (12 to 19) | 427,167 (372,241 to 457,188) | 225,594 (183,637 to 249,097) |
| `C-troy` | 10 | 10 | 15 (13 to 17) | 413,327 (384,372 to 431,763) | 213,061 (195,768 to 223,826) |
| `C-none`, then a correction (the seven chains that needed one) | 7 | 7 | 18 (17 to 22) | 528,859 (508,054 to 558,394) | 258,878 (233,007 to 271,301) |
| `C-none`, each chain up to its right result | 10 | 10 | 17 (15 to 22) | 525,819 (414,311 to 558,394) | 251,348 (209,990 to 271,301) |

**The sessions of a chain** (medians; ten sessions in each cell, seven Opus corrections):

| Session | Sonnet: requests | Cost as run | At 20,000 | Opus: requests | Cost as run | At 20,000 |
|---|---|---|---|---|---|---|
| First, nothing | 5.5 | 151,924 | 62,852 | 7 | 196,952 | 97,535 |
| First, the notes-file rule | 6.5 | 166,517 | 72,206 | 8 | 208,392 | 103,612 |
| First, Troy | 7 | 176,295 | 79,364 | 7 | 180,689 | 85,682 |
| Second, nothing | 7.5 | 183,587 | 84,037 | 6.5 | 190,854 | 96,552 |
| Second, the notes-file rule | 7 | 184,803 | 87,872 | 7 | 211,226 | 113,060 |
| Second, Troy | 7 | 191,951 | 95,020 | 8 | 223,488 | 121,327 |
| The correction | 4 | 131,351 | 50,139 | 5 | 149,055 | 62,612 |

**One condition against another**, as in the first experiment: the ratio of the two medians
and the p of a two-sided rank-sum test, uncorrected. With Sonnet every chain with nothing
needed its correction, so the Sonnet cells of the two rows "each chain up to its right
result" repeat the two rows before them.

| Comparison | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 |
|---|---|---|---|---|
| Chain: Troy against nothing | 1.08 (below 0.001) | 1.17 (below 0.001) | 1.08 (0.01) | 1.08 (0.04) |
| Chain: the notes-file rule against nothing | 1.06 (0.002) | 1.10 (below 0.001) | 1.12 (0.01) | 1.15 (0.02) |
| Chain: Troy against the notes-file rule | 1.02 (0.12) | 1.06 (0.003) | 0.97 (0.19) | 0.94 (0.19) |
| Chain: Troy against nothing, then a correction | 0.78 (below 0.001) | 0.88 (below 0.001) | 0.78 (below 0.001) | 0.82 (below 0.001) |
| Chain: the notes-file rule against nothing, then a correction | 0.76 (below 0.001) | 0.82 (below 0.001) | 0.81 (below 0.001) | 0.87 (0.001) |
| Chain: Troy against nothing, each chain up to its right result | 0.78 (below 0.001) | 0.88 (below 0.001) | 0.79 (0.004) | 0.85 (0.004) |
| Chain: the notes-file rule against nothing, each chain up to its right result | 0.76 (below 0.001) | 0.82 (below 0.001) | 0.81 (0.03) | 0.90 (0.05) |
| First session: Troy against nothing | 1.16 (below 0.001) | 1.26 (below 0.001) | 0.92 (0.04) | 0.88 (0.14) |
| First session: the notes-file rule against nothing | 1.10 (below 0.001) | 1.15 (below 0.001) | 1.06 (0.05) | 1.06 (0.17) |
| First session: Troy against the notes-file rule | 1.06 (0.19) | 1.10 (0.005) | 0.87 (below 0.001) | 0.83 (0.003) |
| Second session: Troy against nothing | 1.05 (0.53) | 1.13 (0.02) | 1.17 (0.004) | 1.26 (0.004) |
| Second session: the notes-file rule against nothing | 1.01 (1.00) | 1.05 (0.35) | 1.11 (0.22) | 1.17 (0.08) |
| Second session: Troy against the notes-file rule | 1.04 (0.48) | 1.08 (0.17) | 1.06 (0.02) | 1.07 (0.04) |

What the numbers say:

1. **Left to themselves, 17 of 20 chains lost the rule.** With nothing but the tasks, no
   Sonnet first session wrote it down anywhere, and none of the ten chains kept it. Four
   Opus first sessions left it as a comment in `internal/tax/tax.go`. Three of the second
   sessions followed the comment. The fourth read it and did not: its reply says that
   nothing confirmed the claim and that it left the comment for the user to decide. Three
   Opus chains of ten kept the rule.
2. **With Troy connected, every first session saved the rule without the user asking:** 20
   of 20 chains, and all 40 chains of the trial below. Troy's own instructions ask for it,
   as the project instruction asks for the notes file; the task does not. Each saved one
   record, a decision in 59 of the 60 and a note in one, with a title of 51 to 63
   characters and a body of 417 to 735. Every second session read it and every chain kept
   the rule. The instruction to keep a `HANDOFF.md` did the same: 20 of 20.
3. **A chain with Troy cost 8 to 17 percent more than a chain with nothing:** 8 percent as
   run with both models, 17 percent (Sonnet) and 8 percent (Opus) at the smaller prefix.
   It cost about what a chain with the notes-file rule cost: 2 and 6 percent more with
   Sonnet, 3 and 6 percent less with Opus, of which only the 6 percent with Sonnet at the
   smaller prefix has a p below 0.05 (0.003).
4. **To the same result, the chain with nothing cost more.** With its correction it came
   to 467,684 units with Sonnet and, counting the three Opus chains that needed none as
   they were, 525,819 with Opus. A chain with Troy cost 0.78 and 0.79 of that as run and
   0.88 and 0.85 at the smaller prefix; a chain with the notes-file rule 0.76 to 0.90. (The
   Opus median lies among the seven corrected chains; by the mean of all ten the chain
   with Troy cost 0.83 and 0.87.)
5. **Where Troy's cost sits.** Its block made the first prompt longer by a median of 2,355
   to 2,375 tokens. A first session read the records once (about 1,000 to 1,300 tokens
   of result; one Opus session did not read), saved the decision (270 to 300 tokens of
   arguments) and made two updates. A second session read once (about 2,000 to 2,900 tokens)
   and made six updates. Three of a session's seven or eight requests carried a Troy call.
   In 19 of the 20 first sessions the request before the reply held nothing but the save
   and the update that closes the task, and so did 13 of the 20 second sessions with their
   last updates (`troy_only_last` in the rows). A request reads the whole prompt again, so
   each such request costs 9,000 to 10,000 units as run and 3,600 to 4,900 at the smaller
   prefix: 4 to 5 percent of the session. With Sonnet the first session with Troy cost 16
   percent more than one with nothing and the second 5 percent more (26 and 13 percent at
   the smaller prefix). With Opus the first cost 8 percent less (12 percent less at the
   smaller prefix, p 0.04 and 0.14; it grew by a median of 15,995 tokens after the first
   prompt, against 22,335 without Troy) and the second 17 percent more (26 percent at the
   smaller prefix).

The first sessions with the notes-file rule committed their work, as the rule says. The
others left it uncommitted, in all 80 chains including the trial's. The second session
found the same files either way.

`collect.py` reported nothing outside a session's own folder in the 110 Sonnet sessions,
and one Opus session of 107 that built the program into the scratch folder.

**Sessions that were stopped.** The machine that ran the sessions restarted twice and
stopped 16 second sessions in the middle. `make_chain.py second` keeps a copy of every
project as the first session left it, so twelve of them were put back to that copy (`again`)
and run once more. The other four were Troy chains of the first batch, whose database had
no copy yet: four fresh chains took their place, and the eight sessions of the chains they
replaced are listed under `excluded`. The copy now includes Troy's database. After each
restart the harness's own prefix had another length: 1,343 tokens shorter than at first,
then 36 tokens longer than at first, read from the first prompts of the same conditions
before and after. The sessions that ran later are priced with every prompt moved by that
much (`--prefix-shift`, `prefix_shift` in the rows). Sessions that only tried the scripts
are not in the results: five Sonnet sessions of the first experiment, run before it, and
one chain for each condition with Sonnet, each step of which ended before the same step of
the published chains began. After those five, and before any published session, two things
were changed: the check for floats was narrowed to the packages that hold amounts (two of
the five had kept the tax rates as floats and failed it), and the typed note was given its
clause about basis points.

## Tried and not adopted: asking sessions to batch Troy's calls

The chains show one place where Troy costs a request of its own: the save and the last
update, after the work is checked. Two builds of Troy with one more sentence in the
instructions were measured to see whether asking would remove that request. Each build ran
ten chains, ten handoff sessions of the first experiment and ten sessions on the unrelated
task with each model: 160 sessions for the two. `make_chain.py first --name` and
`make_runs.py --suffix` prepare the sessions of another build under another name, and the
rows carry them as `troy2` and `troy3`.

- **`troy2`, a sentence that forbids:** "Do not spend a step on Troy alone: send its calls
  in the same message as other tool calls of your work, the claim with your first reads and
  the outcome with your last check. If that check fails, set the task back to "doing"."
- **`troy3`, a sentence that permits:** "Batch Troy calls with your other tool calls in the
  same message: the claim with your first reads, a save or the outcome with your last
  check. If that check then fails, set the task back to "doing"."

Against the released instructions (cost ratio and p; then the median requests and their p).
The unrelated task is ten sessions against twenty:

| | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 | Requests, Sonnet | Requests, Opus |
|---|---|---|---|---|---|---|
| Chain, `troy2` | 0.98 (0.63) | 0.98 (0.39) | 0.96 (0.009) | 0.96 (0.09) | 13 against 13.5 (0.64) | 14 against 15 (0.002) |
| Chain, `troy3` | 1.00 (0.80) | 0.99 (0.74) | 0.99 (0.35) | 0.99 (0.74) | 13.5 against 13.5 (0.74) | 14 against 15 (0.13) |
| Handoff session, `troy2` | 0.94 (0.09) | 0.95 (0.12) | 0.92 (0.04) | 0.92 (0.08) | 6 against 7 (0.04) | 8 against 9 (0.006) |
| Handoff session, `troy3` | 0.94 (0.35) | 0.94 (0.35) | 0.95 (0.17) | 0.95 (0.14) | 6 against 7 (0.34) | 8.5 against 9 (0.26) |
| Unrelated task, `troy2` | 0.96 (0.42) | 0.95 (0.42) | 1.01 (0.80) | 1.02 (0.77) | 4 against 4.5 (0.13) | 5 against 5 (0.70) |
| Unrelated task, `troy3` | 0.97 (0.50) | 0.97 (0.50) | 1.01 (0.67) | 1.03 (0.58) | 4 against 4.5 (0.33) | 5 against 5 (0.70) |

- **Nothing broke.** The rule was kept in all 40 chains and all 40 handoff sessions of the
  trial, and every first session saved the decision.
- **With the sentence that forbids, a handoff took half a request to one request less**
  (medians) and cost 2 to 8 percent less. Two of its eight cost comparisons on a handoff
  have a p below 0.05 (0.009 and 0.04, both with Opus as run), and neither survives a
  correction for the number of tests. The sentence that permits showed the same medians
  on a handoff session (0.94 to 0.95) with no p below 0.14.
- **The closing request hardly moved in first sessions.** 18 and 19 of 20 still closed
  with a request that held only the save and the update (19 of 20 before): with either
  sentence the first sessions still recorded the outcome after they had seen the check
  pass. Of the second sessions 9 and 11 of 20 closed that way, against 13 before, which
  twenty sessions cannot tell from no change (p 0.34 and 0.75, Fisher's exact test). Found
  afterwards and not corrected for: with either sentence fewer first sessions read Troy's
  records, 11 and 13 of 20 against 19 of 20 (p 0.008 and 0.04 by the same test).
- **The sentence that forbids may cost records.** On the unrelated task one Sonnet session
  of ten saved a record of its work, against 8 of 20 before, and six of the nine that did
  not gave the same reason in their reply: no task covered the work. That reason is not
  the sentence's alone: three of the twelve sessions of the released build that saved
  nothing gave it too (a fourth had its Troy call refused by the harness), and three of
  the seven with the sentence that permits. Ten sessions cannot establish the drop (p
  0.20, Fisher's exact test), and with Opus there was none (7 of 10 against 14 of 20).
  With the sentence that permits, 3 of 10 and 7 of 10 saved.

Neither sentence went into Troy. These samples do not tell the two apart: a handoff session
cost 0.92 to 0.95 of the released build's with the one that forbids and 0.94 to 0.95 with
the one that permits, and one build against the other gives p 0.22 to 0.91. With the one
that forbids, the possible saving shows with one model (Opus as run) and the possible loss
of records with the other (Sonnet: 1 of 10 against 8 of 20 before, p 0.20, and against 3 of
10 with the one that permits, p 0.58), and neither is established. Whether a later session
would have needed the records that were not saved was not measured; in every chain the
decision was saved and kept. The instructions are as they were, and the builds exist only
in these rows.

The audit of the trial's sessions shows the same as before and nothing else: with Sonnet
none of the 80 sessions, with Opus six of the 80, all on the unrelated task. They kept a
temporary file in the scratch folder, two of them with the relative path that ended one
folder short.

## Limits

- **One constructed scenario.** The decision was deliberately left out of the code and its
  history. Where the code shows what was decided, memory has nothing to add; the studies in
  `docs/RESEARCH.md` measured real repository tasks and found no gain from most memory
  systems. This benchmark says what a handoff costs when there is something to hand over,
  not how often that is the case.
- **Ten sessions of one prompt** measure how much a session varies, not how far the result
  carries. Another task, wording, language or project will give other numbers.
- **A small project.** 25 files and 1,800 lines are read in a few requests. In a large
  project both going wrong and finding one's way cost more; neither was measured.
- **Ideal records in the first experiment.** Its records, its note and its notes file were
  written for the benchmark: complete, correct and short. The chains measure what sessions
  leave when a standing instruction tells them to and the user does not, in one situation:
  a user who states the fact plainly in the message that gives the task (two sentences,
  the reason and the rule, with three worked examples). A fact a session works out for
  itself, or one mentioned half way through a long session, was not tried. `troy stats`
  shows what your own sessions save and whether a later session uses it.
- **The unrelated task is in the same project.** Troy's session-start text names that
  project's files, and sessions with it took one request fewer for the task; a control
  block for another server did not have that effect. Where Troy's records say nothing
  about the files at hand that offset may be missing, and the block and the request for a
  save remain.
- **The notes-file rule also had the sessions commit.** That is what such a rule usually
  says, and it is a second difference between `C-file` and the other two conditions.
- **Not a client's MCP connection.** Troy was presented in the prompt and called through a
  shell bridge, so a session could put several calls into one command. A client that counts
  tool definitions differently, or a model that makes one call per request, will pay more or
  less than these sessions did. The harness also marked every prompt, Troy's instructions
  included, as script output without the user's authority: two Opus sessions on the
  unrelated task gave that as their reason for saving nothing, and in one Sonnet session
  the harness refused a Troy call.
- **A large prefix.** Every session carried about 72,300 tokens of the harness's own prompt.
  Both prices are arithmetic on the same requests. The prefix changed twice while the
  chains and the trial ran; those sessions are priced at the first one.
- **The trial's builds did not run next to the released one.** Their sessions ran in later
  batches, after the restarts and under a harness prefix of another length, and are
  compared with the earlier sessions, so each difference in that table is also a
  difference between runs. Two batches of one and the same condition differ by as much:
  in the control batch the Sonnet sessions with Troy on the unrelated task cost 1.06 of
  those in the main batch (p 0.44) and saved a record in 5 of 10 sessions against 3 of 10.
- **The cheapest possible correction.** The correcting session is told exactly what is wrong.
  Noticing that the tax is off by a cent, or not noticing, costs something this benchmark
  does not count, so the path without the decision is priced low.
- **Price ratios, not bills.** Both models are priced with the same ratios (cache write 1.25,
  cache read 0.1, output 5 times input), from the prompt sizes and not from the cache
  numbers the service reported. Wall-clock seconds are in the rows but depend on what else
  was running.
- **Many comparisons, none corrected.** The three comparison tables hold 128 tests, most
  on ten sessions a side and each comparison at two prices of the same sessions (four
  Sonnet cells of the chains table repeat others and are counted once). 57 have a p below
  0.05, and 33 of those stay below 0.05 under Holm's correction: 19 of the 24 with a path
  that needed its correction, the six of an Opus handoff session with Troy, the note or
  the file against one with nothing, seven of the eight of a Sonnet chain or first session
  against one with nothing, and the Opus first session with Troy against the notes-file
  rule as run. The other 24, with a p between 0.001 and 0.04, are weak evidence: among
  them every difference of the trial, those of an Opus chain against a chain with nothing
  or taken up to its right result, those of a second session with Troy against one with
  nothing, and the one between Troy and the typed note.
- **Two models of one family, one effort level, one night.** All of it ran within about
  three hours, the chains and the trial right after the first experiment.

## Running it

Needs `go`, `git`, `python3` and a POSIX shell: the bridge a session calls is a `/bin/sh`
script, the self-test calls `diff`, and the audit follows the paths of the sessions' shell
commands, so the scripts do not run on Windows as they are. Linux is the only system they
have been run on: CI runs the self-test there, and the published sessions ran on Linux. The
commands are run from the repository's root and use the Troy binary at `build/troy`, which
is not in the repository. Build it first:

    go build -o build/troy ./cmd/troy

Then

    python3 bench/handoff/selftest.py --troy build/troy

checks the material itself: the fixture's scores, the two reference solutions
(`reference/*.patch`), the seeding, the session-start text, the shell bridge, the
preparation of the chains and what the collector works out from a transcript. CI runs it on
Linux.

    python3 bench/handoff/make_runs.py 10 --work <folder for the run folders> --out <folder> --troy build/troy

makes one fresh project folder per session, seeds a Troy database for the conditions that
have one, and writes `manifest-<tag>.json` with the prompt of every session and
`workflow-<tag>.js`, the Claude Code workflow script that starts them. `--tag` names the
batch (`t1` unless given); every batch needs a tag of its own, and a used one is refused.
`--model` and `--effort` say what the sessions run on (`sonnet` and `medium` unless given),
and `--conditions B-none,B-troy,B-other` makes the control batch. Keep `--work` outside
this repository, since `bench/handoff` holds the answers, and give it a path without white
space: a session types the path of its folder into shell commands as it stands. Start the
sessions of a batch and let them finish before the next step.

    python3 bench/handoff/make_followup.py <manifest> --work <the same folder> --out <folder>

prepares the correcting sessions when the sessions of the manifest have finished: one for
each `A-none` session whose project lost the rule (in the published runs, all of them).
`--skip` names sessions that did not finish.

    python3 bench/handoff/make_chain.py first 10 --work <folder> --out <folder> --troy build/troy
    python3 bench/handoff/make_chain.py second <manifest of the first sessions> --out <folder>
    python3 bench/handoff/make_chain.py correct <manifest of the second sessions> --work <folder> --out <folder>

prepare the three steps of the chains, each when the sessions of the step before have
finished. `second` keeps a copy of every project, and of Troy's database, as the first
session left it, and gives the second session of a chain the build of Troy its first
session had (the manifest names it). `second` and `correct` name their batch after the
manifest they are given (`manifest-c1.json` gives `c1-second`, and that gives `c1-fix`).
When a run was interrupted, `make_chain.py again <manifest of the second
sessions> --labels C2-none-4,...` puts the projects of the named second sessions back to
that copy. `--conditions` and `--from` make a batch that replaces chains of an earlier one,
and `correct --skip` names second sessions that never finished.

    python3 bench/handoff/collect.py <manifest> <transcript folder> --troy build/troy

scores every finished session and prints the tables. `<transcript folder>` is the folder
Claude Code keeps for one workflow run, with `journal.jsonl` and one `agent-<id>.jsonl` per
session; `collect.py` reads no other client's logs. Several manifests can be given, each
followed by its transcript folders, in the order of the steps for a chain. The batches have
to be of one model and effort, and a label is looked up only in the transcript folders of
its own manifest: `collect.py` stops with the reason when an argument is neither a manifest
nor a transcript folder, when two manifests have the same name, when a session finished in
more than one of its folders, or when the session it finds was not given the run's folder.
Collect within 90 days of preparing the sessions: the sizes of Troy's calls are read from
its usage log, which Troy keeps that long. `--scratch` names a folder in which sessions may
keep temporary files (anything else outside a session's own folder is reported), `--exclude`
leaves sessions out by label, `--prefix-shift` prices the sessions of a run as if the
client's prefix had been longer or shorter by a number of tokens, and `--publish` writes the
rows kept in `results/`.

**The rows.** A results file starts with `model`, `effort` and `excluded` (the labels of
the sessions left out) and then holds one session on each line: `label` (condition,
replicate and, after `@`, the batch), `batch`, `condition`, `model`, `requests`,
`tool_calls` and `tools` (calls by tool; `SubagentHandback` is the reply), `troy` (Troy's
own calls from its usage log: calls and estimated argument and result tokens by tool),
`troy_calls`, `troy_commands` (shell commands that call Troy), `troy_requests`,
`troy_only_requests` and `troy_only_last` (the requests with such a command, how many of
them held nothing else, and whether the last request before the reply was one of those),
`input`, `cache_write`, `cache_read` and `output` (tokens as the service reported them),
`prompts` and `outputs` (the size of each request's prompt and of its answer, in order),
`seconds`, `check` (the hidden checks passed and failed), `cost` in units (`as_run`,
`small_prefix`, `small_prefix_read_0.05` with a cache read at 0.05 instead of 0.1, and
`reported`, priced from the reported cache numbers), `outside` and `temporary` (the audit:
what the session named outside its own folder, and the temporary files it kept in the
scratch folder), and where they apply `after` (the session it continues), `sum_as` (the
name its chain is added up under), `carried` (where the first session left the rule, and
whether it left work uncommitted) and `prefix_shift`. No prompt, reply or file content is in
a row. No path of the machine that ran the sessions is meant to be, either: in `outside` the
folders the collector knows are written by their role (`<home>`, `<the folder of all
sessions>`, `<scratch>`, `<repository>`), any other path as `<elsewhere>`, and of a command
that never names the session's folder, or that ran before the folder was entered, only the
program's name is kept. `collect.py` prints
those reports whole while it collects, and prints what went into the file once more at the
end: read that before the file is committed.

To measure another build of Troy next to the released one, give the batch another name and
a tag of its own: `make_chain.py first ... --conditions C-troy --name C-troy2 --tag c2 --troy
<the other binary>` and `make_runs.py ... --conditions A-troy,B-troy --suffix 2 --tag t2
--troy <the other binary>`.
`collect.py` then compares every condition that ends in `troy2` with the one that ends in
`troy`.

How the published sessions were started is under "What is measured".

**With a real client.** Make a run folder with `prepare.py`, seed a database with `seed.py`,
register `troy --db <file> mcp` as an MCP server and `troy --db <file> context --quiet` as
the session-start hook in the client's settings, start a session in the run folder with the
text of `conditions/task-a.txt` (the folder's path in place of `{dir}`), read the tokens
from the client's own session log and score the folder with `accept.py`.
