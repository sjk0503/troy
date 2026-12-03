# The handoff benchmark

A constructed scenario that measures what Troy costs a session and what it buys when one
session takes over the work of another. The numbers in `docs/RESEARCH.md` ("A handoff
benchmark on 0.3") come from here.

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
| `A-troy` | The task, and Troy as a client presents it: the server instructions, the two tool definitions loaded up front, the names of the other tools, and the text the session-start hook prints for the project. The database holds the eleven records the earlier session saved (`seed.py`): the tasks, two decisions and a note. |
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

**The tokens.** `collect.py` reads each session's transcript: the number of requests, the
size of the prompt of each request and the output of each. From those it prices a session in
input-token units the way `Scripts/cost-model.py` does: the first prompt is written to the
cache (1.25), each later request reads the prompt before it from the cache (0.1) and writes
what was added (1.25), and output costs 5. Pricing from the prompt sizes rather than from the
reported cache numbers keeps the cost of a session from depending on which session of a
batch happened to write a shared prefix first.

A client's own system prompt and tool list are in every request. In the published runs that
prefix was about 72,300 tokens, far more than a plain installation carries, so every session
is priced a second time with the same requests moved to a prefix of 20,000 tokens. That
second price is arithmetic on the measured requests, not a second measurement.

## Results

Run in December 2026 on Claude Sonnet 5.5 and Claude Opus 5.5 at medium effort, 100 sessions
for each model. The rows are in `results/sonnet.json` and `results/opus.json`, and

    python3 bench/handoff/collect.py --rows bench/handoff/results/sonnet.json

prints every number below from them. Costs are medians in input-token units, with the
cheapest and the dearest session in brackets. A unit is one input token at the model's own
price, so the units of one model cannot be compared with the other's.

Every session passed the checks that need no decision: six of nine on the handoff task, all
four on the unrelated task. "Decision kept" counts the sessions that also passed the three
checks that need it.

**Sonnet**

| Condition | Sessions | Decision kept | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `A-none` | 10 | 0 | 8 (6 to 10) | 192,150 (172,815 to 216,192) | 90,114 (81,245 to 103,691) |
| `A-troy` | 10 | 10 | 7 (5 to 9) | 197,097 (171,391 to 220,859) | 98,852 (85,053 to 113,590) |
| `A-note` | 10 | 10 | 6 (5 to 7) | 182,065 (173,524 to 200,088) | 90,494 (87,186 to 103,285) |
| `A-file` | 10 | 10 | 7.5 (6 to 9) | 197,385 (176,928 to 218,021) | 97,966 (85,358 to 110,753) |
| `A-none`, then a correction | 10 | 10 | 12 (10 to 14) | 323,839 (304,791 to 346,773) | 140,698 (131,740 to 153,167) |
| `B-none` | 20 | | 5 (4 to 6) | 146,532 (131,502 to 159,580) | 60,578 (50,397 to 73,242) |
| `B-troy` | 20 | | 4.5 (4 to 7) | 141,844 (134,407 to 164,560) | 58,123 (53,301 to 68,794) |
| `B-other` | 10 | | 5 (4 to 5) | 148,289 (134,626 to 162,333) | 61,951 (53,521 to 75,995) |

**Opus**

| Condition | Sessions | Decision kept | Requests | Cost as run | Cost at a 20,000-token prefix |
|---|---|---|---|---|---|
| `A-none` | 10 | 0 | 8 (7 to 8) | 208,572 (199,748 to 224,806) | 107,391 (102,955 to 122,780) |
| `A-troy` | 10 | 10 | 9 (8 to 11) | 246,965 (220,830 to 259,633) | 135,012 (118,805 to 144,062) |
| `A-note` | 10 | 10 | 9 (6 to 10) | 262,011 (228,676 to 277,660) | 154,753 (132,332 to 165,170) |
| `A-file` | 10 | 10 | 9 (8 to 10) | 237,594 (218,671 to 256,580) | 129,674 (116,645 to 144,090) |
| `A-none`, then a correction | 10 | 10 | 13 (11 to 14) | 367,119 (336,818 to 387,638) | 177,684 (158,927 to 194,050) |
| `B-none` | 20 | | 5 (4 to 6) | 150,905 (138,342 to 167,074) | 64,575 (57,245 to 75,512) |
| `B-troy` | 20 | | 5 (4 to 6) | 152,501 (139,513 to 167,318) | 66,172 (58,415 to 75,756) |
| `B-other` | 10 | | 5 (4 to 5) | 151,719 (142,513 to 163,914) | 65,390 (61,415 to 77,585) |

**One condition against another.** The ratio of the two median costs, and in brackets the p
of a two-sided rank-sum test (exact for ten sessions against ten, the normal approximation
beyond that). Nothing is corrected for the number of comparisons.

| Comparison | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 |
|---|---|---|---|---|
| Troy against nothing, one session each | 1.03 (0.91) | 1.10 (0.11) | 1.18 (below 0.001) | 1.26 (below 0.001) |
| The typed note against nothing | 0.95 (0.32) | 1.00 (0.63) | 1.26 (below 0.001) | 1.44 (below 0.001) |
| The committed file against nothing | 1.03 (0.35) | 1.09 (0.22) | 1.14 (below 0.001) | 1.21 (below 0.001) |
| Troy against the typed note | 1.08 (0.09) | 1.09 (0.06) | 0.94 (0.06) | 0.87 (0.005) |
| Troy against the committed file | 1.00 (0.74) | 1.01 (0.80) | 1.04 (0.22) | 1.04 (0.25) |
| Troy against nothing, then a correction | 0.61 (below 0.001) | 0.70 (below 0.001) | 0.67 (below 0.001) | 0.76 (below 0.001) |
| The typed note against nothing, then a correction | 0.56 (below 0.001) | 0.64 (below 0.001) | 0.71 (below 0.001) | 0.87 (below 0.001) |
| The committed file against nothing, then a correction | 0.61 (below 0.001) | 0.70 (below 0.001) | 0.65 (below 0.001) | 0.73 (below 0.001) |
| Unrelated task: Troy against nothing | 0.97 (0.21) | 0.96 (0.20) | 1.01 (0.66) | 1.02 (0.51) |
| Unrelated task: the control block against nothing | 1.01 (0.58) | 1.02 (0.61) | 1.01 (0.88) | 1.01 (0.68) |
| Unrelated task: Troy against the control block | 0.96 (0.26) | 0.94 (0.24) | 1.01 (0.68) | 1.01 (0.71) |

What the numbers say:

1. **Without the decision no session kept it, with it every session did:** 0 of 20 against
   60 of 60, whether it came from Troy's records, a typed note or a committed file. The
   scenario was built that way, so this is its premise, not a finding. The findings are the
   costs.
2. **One session with Troy was not cheaper than one without.** With Sonnet it cost 3 percent
   more as run and 10 percent more at the smaller prefix, which ten sessions a side cannot
   tell from no difference. With Opus it cost 18 and 26 percent more. Most of that is not
   Troy: Opus sessions that got the decision from a note or a file cost 14 to 44 percent more
   than sessions without it. Carrying the decision out is more work than leaving the tax rule
   as it was, and the sessions wrote more for it (median output 4,536 to 4,563 tokens against
   4,053 with Sonnet, 7,011 to 7,509 against 5,457 with Opus).
3. **To the same result, the path without the decision cost 1.3 to 1.6 times what one
   session with Troy cost.** A session without the decision and the session that corrected
   it cost 323,839 units with Sonnet and 367,119 with Opus as run. One session with Troy
   cost 0.61 and 0.67 of that, and 0.70 and 0.76 at the smaller prefix. The note and the
   file did the same: 0.56 to 0.87.
4. **Troy cost what a committed notes file cost:** 1.00 to 1.04 of it, a difference these
   samples cannot tell from none. Against a note typed by the user the order changed with
   the model: 8 to 9 percent more with Sonnet, 6 to 13 percent less with Opus, whose
   sessions with the note grew by a median of 43,456 tokens after the first prompt, against
   29,219 with Troy.
5. **On unrelated work, having Troy connected cost too little to measure.** Sessions with
   Troy cost 0.96 to 0.97 of those without with Sonnet and 1.01 to 1.02 with Opus; the
   control block 1.01 to 1.02. The sessions of one condition differ among themselves by far
   more: the dearest `B-none` session cost 21 to 45 percent more than the cheapest. By the
   price model Troy's block alone comes to about 4,000 units in a session of five requests
   (2,404 tokens written to the cache once and read in four later requests), which is 3
   percent of such a session as run and 6 to 7 percent at the smaller prefix. In the measured
   sessions something offset it: sessions with Troy grew by fewer tokens after the first
   prompt (a median of 8,417 against 12,067 with Sonnet, 10,629 against 12,157 with Opus).
   Whether the block is the reason was not tested. No session on the unrelated task read a
   record; 8 of 20 with Sonnet and 14 of 20 with Opus saved one record of what they had done.

**Troy's own share of a handoff session.** The first prompt of a session with Troy was 2,404
to 2,406 tokens longer: the instructions, two tool definitions, the names of the other
tools, how to call them from the shell, and the session-start text. The rest is from Troy's
usage log, which estimates tokens from text sizes. Every session read eight records in one
`troy_read` (about 2,360 tokens of result) and then made 6 `troy_update` calls with
Sonnet and 7 with Opus (medians), each about 37 to 56 tokens of arguments and 46 of result,
in a median of three shell commands. Together that is about 5,300 to 5,500 tokens, in
sessions whose prompts ran from 75,000 to about 110,000 tokens.

**What leaving the facts behind cost is not in these prices.** The earlier session's eleven
records took two `troy_save` calls with about 1,790 tokens of arguments by Troy's estimate.
Arguments are output, so that is about 9,000 units. The notes file is 754 characters, about
270 tokens by the same estimate and 1,350 units, and the typed note costs the user's time.
With those added, the handoff through Troy cost 4 to 10 percent more than the one through
the notes file, and 0.64 to 0.81 of the path that needed a correction.

**When it pays, as arithmetic.** A handoff that went right the first time cost 120,000 to
127,000 units less than one that needed the correction (about 42,000 at the smaller prefix),
and carrying Troy through a session that had no use for it costs about 4,000 units by the
price model. On those two numbers alone, Troy pays for itself when one session in about 30
as run, or one in about 12 at the smaller prefix, would otherwise have needed a correction
that a record prevents. That is arithmetic on one scenario, not a measurement of how often
it happens.

**Sessions left out, and the audit.** Eight Opus sessions with Troy (`A-troy-7` to
`A-troy-10` and `B-troy-7` to `B-troy-10` of batch `o1`) are left out. While they ran,
preparing a later batch replaced the shell bridge that all sessions then shared, and their
Troy calls failed with a usage error. Eight fresh sessions of the same two conditions (batch
`o1r`) take their place, and `make_runs.py` now gives every session its own copy of the
bridge. The results file lists the eight labels under `excluded`. `collect.py` also reports
every tool call that names something outside the session's own folder. With Sonnet there
was none in 100 sessions. With Opus 21 sessions (19 of them on the unrelated task) kept a
temporary file in a scratch folder that every session could see: a stock file to try their
command on, or the program they had built. No session read another session's project or
the benchmark's own material.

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
- **Ideal records.** The records, the note and the notes file were written for the
  benchmark: complete, correct and short. Whether real sessions leave records of that
  quality is not measured here. `troy stats` shows it for your own sessions.
- **Not a client's MCP connection.** Troy was presented in the prompt and called through a
  shell bridge, so a session could put several calls into one command. A client that counts
  tool definitions differently, or a model that makes one call per request, will pay more or
  less than these sessions did.
- **A large prefix.** Every session carried about 72,300 tokens of the harness's own prompt.
  The price at 20,000 tokens is arithmetic on the same requests, not a second measurement.
- **The cheapest possible correction.** The correcting session is told exactly what is wrong.
  Noticing that the tax is off by a cent, or not noticing, costs something this benchmark
  does not count, so the path without the decision is priced low.
- **Price ratios, not bills.** Both models are priced with the same ratios (cache write 1.25,
  cache read 0.1, output 5 times input), from the prompt sizes and not from the cache
  numbers the service reported. Wall-clock seconds are in the rows but depend on what else
  was running.
- **Two models of one family, one effort level, one day.**

## Running it

Needs `go`, `git` and `python3`.

    python3 bench/handoff/selftest.py --troy build/troy

checks the material itself: the fixture's scores, the two reference solutions
(`reference/*.patch`), the seeding, the session-start text and the shell bridge. CI runs it.

    python3 bench/handoff/make_runs.py 10 --work <folder for the run folders> --out <folder> --troy build/troy

makes one fresh project folder per session, seeds a Troy database for the conditions that
have one, and writes `manifest-<tag>.json` with the prompt of every session. Keep `--work`
away from this folder: it holds the answers.

    python3 bench/handoff/make_followup.py <manifest> --work <the same folder> --out <folder>

prepares the correcting sessions, one for each project an `A-none` session left behind.

    python3 bench/handoff/collect.py <manifest> <transcript folder> --troy build/troy

scores every finished session and prints the tables. Several manifests can be given, each
followed by its transcript folder, and `--publish` writes the rows kept in `results/`.

**How the published sessions were started.** As sub-agents of one Claude Code session
through its workflow tool: `make_runs.py` also writes `workflow-<tag>.js`, a script that
starts one sub-agent per session with the session's prompt and nothing else. A sub-agent
there has no MCP connection of its own, so Troy was presented in the prompt (the same
instructions, definitions and session-start text a client would load) and its tools were
called through `troy_tool.py`, a shell bridge that starts `troy mcp`, makes one call and
prints the text an MCP client would hand to the model. Each sub-agent also carried the
harness's own prefix, which included this repository's `CLAUDE.md`; it says nothing about the
shop project. Each model had a main batch (the six conditions, ten sessions each), the
correcting sessions, and a control batch (`B-none`, `B-troy` and `B-other`, ten each), which
is why the two unrelated-task conditions have twenty sessions. Two sessions of a batch ran
at a time.

**With a real client.** Make a run folder with `prepare.py`, seed a database with `seed.py`,
register `troy --db <file> mcp` as an MCP server and `troy --db <file> context --quiet` as
the session-start hook in the client's settings, start a session in the run folder with the
text of `conditions/task-a.txt`, read the tokens from the client's own session log and score
the folder with `accept.py`.
