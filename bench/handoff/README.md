# The handoff benchmark

A constructed scenario that measures what Troy costs a session and what it buys when one
session takes over the work of another. The numbers in `docs/RESEARCH.md` ("A handoff
benchmark on 0.3") come from here.

It was run as two experiments. In the first, a session takes over work whose records were
written for the benchmark. In the second ("Chains" below), nobody writes the handoff: a
first session is told a fact in passing, and a second session needs it. A third part
("Tried and not adopted") measures two changes to Troy's instructions that were not kept.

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

## Results: a session that is handed the records

Run in December 2026 on Claude Sonnet 5.5 and Claude Opus 5.5 at medium effort, 100 sessions
for each model. The rows are in `results/sonnet.json` and `results/opus.json`, and

    python3 bench/handoff/collect.py --rows bench/handoff/results/sonnet.json

prints the tables below from them, with the comparisons, the audit and the sizes of Troy's
calls. The same files hold the 40 sessions for each model of the trial described under
"Tried and not adopted" (conditions that end in `troy2` and `troy3`). Costs are medians in
input-token units, with the cheapest and the dearest session in brackets. A unit is one
input token at the model's own price, so the units of one model cannot be compared with the
other's.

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

**One condition against another.** The ratio of the two median costs, and in brackets the p
of a two-sided rank-sum test (exact for ten sessions against ten, the normal approximation
beyond that). Nothing is corrected for the number of comparisons.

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
   (about 2,400 tokens written to the cache once and read in four later requests), which is
   3 percent of such a session as run and 6 to 7 percent at the smaller prefix. In the measured
   sessions something offset it: sessions with Troy grew by fewer tokens after the first
   prompt (a median of 8,417 against 12,067 with Sonnet, 10,629 against 12,157 with Opus).
   Whether the block is the reason was not tested. No session on the unrelated task read a
   record; 8 of 20 with Sonnet and 14 of 20 with Opus saved one record of what they had done.

**Troy's own share of a handoff session.** The first prompt of a session with Troy was
about 2,400 tokens longer (2,405 and 2,406 in the medians of the four cells): the
instructions, two tool definitions, the names of the other tools, how to call them from the
shell, and the session-start text. The rest is from Troy's usage log, which estimates
tokens from text sizes. Every session asked for the same eight records in one `troy_read`
(about 2,360 tokens of result; one Opus session of the twenty read a second time later, 280
tokens more) and then made 6 `troy_update` calls with Sonnet and 7 with Opus (medians),
each about 37 to 56 tokens of arguments and 46 of result, in a median of three shell
commands. Together that is about 5,300 to 5,500 tokens, in sessions whose prompts ran from
75,000 to about 110,000 tokens.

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
prefix), and carrying Troy through a session that had no use for it costs about 4,000 units
by the price model at either prefix. Dividing the one by the other, Troy pays for itself when one
session in about 30 as run, or one in about 11 at the smaller prefix, would otherwise have
needed a correction that a record prevents. That is arithmetic on one scenario, not a
measurement of how often it happens.

**Sessions left out, and the audit.** Eight Opus sessions with Troy (`A-troy-7` to
`A-troy-10` and `B-troy-7` to `B-troy-10` of batch `o1`) are left out. While they ran,
preparing a later batch replaced the shell bridge that all sessions then shared, and their
Troy calls failed with a usage error. Eight fresh sessions of the same two conditions (batch
`o1r`) take their place, and `make_runs.py` now gives every session its own copy of the
bridge. The results file lists the eight labels under `excluded`.

`collect.py` also reports every tool call that names something outside the session's own
folder, and the rows keep what it found (`outside`, `temporary`). With Sonnet it reports
one session of 100, for a command that was the single word `true` and touched nothing.
With Opus 21 sessions of 100 (19 of them on the unrelated task) kept a temporary file in a
scratch folder that every session could see: a stock file to try their command on, or the
program they had built. Seven of the 21 are reported for something more. Six named their
own stock file by a relative path that ended one folder short of it, in the folder that
holds the run folders, where no such file was: the command failed, and they went on with
the full path or with a file in their own folder. The seventh made a folder of its own in
the scratch folder for the file. No session read another session's project or the
benchmark's own material.

## Chains: nobody writes the handoff

In the first experiment the records, the note and the notes file were written for the
benchmark. The second experiment takes that away and asks whether a session leaves the
fact behind by itself. A chain is two sessions in the same project:

1. **The first session** starts from the same half-migrated project and is asked for the
   next step only, the cart totals. In the same message the user says what was found out
   about tax, "for when tax is converted" (`conditions/task-first.txt`). Nothing asks the
   session to write that down.
2. **The second session**, a fresh one in the project the first left behind, gets the
   handoff task of the first experiment: continue the migration and finish it.

Whether the tax rule reaches the second session is up to what the first one did with it.

| Condition | What both sessions are given |
|---|---|
| `C-none` | The tasks. |
| `C-file` | The tasks, and a project instruction that tells agents to keep a `HANDOFF.md` up to date and to commit it (`conditions/project-instructions.md`, given the way a client loads a project's `CLAUDE.md`). |
| `C-troy` | The tasks, and Troy as in the first experiment. The database starts with the ten records from before the tax rule was decided (`seed.py --before-decision`), and the second session gets the session-start text that the database gives after the first. |

A chain whose result does not keep the rule gets a third session that is told what is wrong
(`conditions/task-fix.txt`), as in the first experiment.

Ten chains for each condition and model, in December 2026, on the same two models at medium
effort: 110 sessions with Sonnet and 107 with Opus, of which 20 chains for each model belong
to the trial below. The rows are in `results/sonnet-chains.json` and
`results/opus-chains.json`, and `collect.py --rows` prints the tables from them. In the
rows a first session is `C1-...`, a second `C2-...` and a correcting one `C3-...`.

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
and the p of a two-sided rank-sum test, uncorrected.

| Comparison | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 |
|---|---|---|---|---|
| Chain: Troy against nothing | 1.08 (below 0.001) | 1.17 (below 0.001) | 1.08 (0.01) | 1.08 (0.04) |
| Chain: the notes-file rule against nothing | 1.06 (0.002) | 1.10 (below 0.001) | 1.12 (0.01) | 1.15 (0.02) |
| Chain: Troy against the notes-file rule | 1.02 (0.12) | 1.06 (0.003) | 0.97 (0.19) | 0.94 (0.19) |
| Chain: Troy against nothing, then a correction | 0.78 (below 0.001) | 0.88 (below 0.001) | 0.78 (below 0.001) | 0.82 (below 0.001) |
| Chain: the notes-file rule against nothing, then a correction | 0.76 (below 0.001) | 0.82 (below 0.001) | 0.81 (below 0.001) | 0.87 (0.001) |
| Chain: Troy against nothing, each chain up to its right result | the row above | the row above | 0.79 (0.004) | 0.85 (0.004) |
| Chain: the notes-file rule against the same | the row above | the row above | 0.81 (0.03) | 0.90 (0.05) |
| First session: Troy against nothing | 1.16 (below 0.001) | 1.26 (below 0.001) | 0.92 (0.04) | 0.88 (0.14) |
| First session: the notes-file rule against nothing | 1.10 (below 0.001) | 1.15 (below 0.001) | 1.06 (0.05) | 1.06 (0.17) |
| First session: Troy against the notes-file rule | 1.06 (0.19) | 1.10 (0.005) | 0.87 (below 0.001) | 0.83 (0.003) |
| Second session: Troy against nothing | 1.05 (0.53) | 1.13 (0.02) | 1.17 (0.004) | 1.26 (0.004) |
| Second session: the notes-file rule against nothing | 1.01 (1.00) | 1.05 (0.35) | 1.11 (0.22) | 1.17 (0.08) |
| Second session: Troy against the notes-file rule | 1.04 (0.48) | 1.08 (0.17) | 1.06 (0.02) | 1.07 (0.04) |

What the numbers say:

1. **Left to themselves, the sessions lost the rule.** With nothing but the tasks, no
   Sonnet first session wrote it down anywhere, and none of the ten chains kept it. Four
   Opus first sessions left it as a comment in `internal/tax/tax.go`. Three of the second
   sessions followed the comment. The fourth read it and did not: its reply says that
   nothing confirmed the claim and that it left the comment for the user to decide. Three
   Opus chains of ten kept the rule.
2. **With Troy connected, every first session saved the rule without being asked:** 20 of
   20 chains, and all 40 chains of the trial below. Each saved one record, a decision in 59
   of the 60 and a note in one, with a title of 51 to 63 characters and a body of 417 to
   803. Every second session read it and every chain kept the rule. The instruction to keep
   a `HANDOFF.md` did the same: 20 of 20.
3. **A chain with Troy cost about 8 percent more than a chain with nothing** as run with
   both models (17 and 8 percent more at the smaller prefix), and about what a chain with
   the notes-file rule cost: 2 and 6 percent more with Sonnet, 3 and 6 percent less with
   Opus. Only the 6 percent with Sonnet at the smaller prefix stands out from the spread.
4. **To the same result, the chain with nothing cost more.** With its correction it came
   to 467,684 units with Sonnet and, counting the three Opus chains that needed none as
   they were, 525,819 with Opus. A chain with Troy cost 0.78 and 0.79 of that as run and
   0.88 and 0.85 at the smaller prefix; a chain with the notes-file rule 0.76 to 0.90.
5. **Where Troy's cost sits.** Its block made the first prompt longer by a median of 2,355
   to 2,375 tokens. A first session read the records once (about 1,000 to 1,300 tokens
   of result; one Opus session did not read), saved the decision (270 to 300 tokens of
   arguments) and made two updates. A second session read once (about 2,000 to 2,900 tokens)
   and made six updates. Three of a session's seven or eight requests carried a Troy call.
   In 19 of the 20 first sessions the request before the reply held nothing but the save
   and the update that closes the task, and so did 11 of the 20 second sessions with their
   last updates. A request reads the whole prompt again, so each such request costs 9,000
   to 10,000 units as run and 3,600 to 4,900 at the smaller prefix: 4 to 5 percent of the
   session. With Sonnet the first session with Troy cost 16 percent more than one with
   nothing and the second 5 percent more. With Opus the first cost 8 percent less (it grew
   by a median of 15,995 tokens after the first prompt, against 22,335 without Troy) and
   the second 17 percent more.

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
much (`--prefix-shift`, `prefix_shift` in the rows). One chain for each condition was run
beforehand with Sonnet to try the scripts and is not in the results.

## Tried and not adopted: asking sessions to batch Troy's calls

The chains show one place where Troy costs a request of its own: the save and the last
update, after the work is checked. Two builds of Troy with one more sentence in the
instructions were measured to see whether asking would remove that request. Each build ran
ten chains, ten handoff sessions of the first experiment and ten sessions on the unrelated
task with each model: 160 sessions for the two. `make_chain.py first --name` and
`make_runs.py --suffix` prepare such a batch under another name, and the rows carry them as
`troy2` and `troy3`.

- **`troy2`, a sentence that forbids:** "Do not spend a step on Troy alone: send its calls
  in the same message as other tool calls of your work, the claim with your first reads and
  the outcome with your last check. If that check fails, set the task back to "doing"."
- **`troy3`, a sentence that permits:** "Batch Troy calls with your other tool calls in the
  same message: the claim with your first reads, a save or the outcome with your last
  check. If that check then fails, set the task back to "doing"."

Against the released instructions (cost ratio and p; then the median requests):

| | Sonnet, as run | Sonnet, at 20,000 | Opus, as run | Opus, at 20,000 | Requests, Sonnet | Requests, Opus |
|---|---|---|---|---|---|---|
| Chain, `troy2` | 0.98 (0.63) | 0.98 (0.39) | 0.96 (0.009) | 0.96 (0.09) | 13 against 13.5 (0.64) | 14 against 15 (0.002) |
| Chain, `troy3` | 1.00 (0.80) | 0.99 (0.74) | 0.99 (0.35) | 0.99 (0.74) | 13.5 against 13.5 (0.74) | 14 against 15 (0.13) |
| Handoff session, `troy2` | 0.94 (0.09) | 0.95 (0.12) | 0.92 (0.04) | 0.92 (0.08) | 6 against 7 (0.04) | 8 against 9 (0.006) |
| Handoff session, `troy3` | 0.94 (0.35) | 0.94 (0.35) | 0.95 (0.17) | 0.95 (0.14) | 6 against 7 (0.34) | 8.5 against 9 (0.26) |
| Unrelated task, `troy2` | 0.96 (0.42) | 0.95 (0.42) | 1.01 (0.81) | 1.02 (0.77) | 4 against 4.5 (0.11) | 5 against 5 (0.54) |
| Unrelated task, `troy3` | 0.97 (0.50) | 0.97 (0.50) | 1.01 (0.68) | 1.03 (0.58) | 4 against 4.5 (0.26) | 5 against 5 (0.54) |

- **Nothing broke.** The rule was kept in all 40 chains and all 40 handoff sessions of the
  trial, and every first session saved the decision.
- **The sentence that forbids took half a request to one request off a handoff** (medians)
  and 2 to 8 percent off its cost. Two of its eight cost comparisons on a handoff stand out
  from the spread, both with Opus as run. The sentence that permits changed nothing that
  these samples can show.
- **Where the calls fall hardly moved in first sessions.** 18 and 19 of 20 still closed
  with a request that held only the save and the update (19 of 20 before). A session
  records an outcome after it has seen the check pass, whatever it is told. Of the second
  sessions 8 and 6 of 20 closed that way, against 11 before.
- **The sentence that forbids may cost records.** On the unrelated task one Sonnet session
  of ten saved a record of its work, against 8 of 20 before, and six of the nine that did
  not gave the same reason in their reply: no task covered the work. Ten sessions cannot
  establish that drop (p 0.20, Fisher's exact test), and with Opus there was none (7 of 10
  against 14 of 20). With the sentence that permits, 3 of 10 and 7 of 10 saved.

Neither sentence went into Troy. The one that permits bought nothing. The one that forbids
bought a few percent of a handoff with one model and, on the same evidence, may make
sessions skip the record that the next session would have needed. The instructions are as
they were, and the builds exist only in these rows.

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
  leave by themselves, but in one situation: a user who states the fact in one clear
  sentence, in the message that gives the task. A fact a session works out for itself, or
  one mentioned half way through a long session, was not tried. `troy stats` shows what your
  own sessions save and whether a later session uses it.
- **The notes-file rule also had the sessions commit.** That is what such a rule usually
  says, and it is a second difference between `C-file` and the other two conditions.
- **Not a client's MCP connection.** Troy was presented in the prompt and called through a
  shell bridge, so a session could put several calls into one command. A client that counts
  tool definitions differently, or a model that makes one call per request, will pay more or
  less than these sessions did.
- **A large prefix.** Every session carried about 72,300 tokens of the harness's own prompt.
  The price at 20,000 tokens is arithmetic on the same requests, not a second measurement.
  The prefix changed twice while the chains and the trial ran; those sessions are priced at
  the first one.
- **The cheapest possible correction.** The correcting session is told exactly what is wrong.
  Noticing that the tax is off by a cent, or not noticing, costs something this benchmark
  does not count, so the path without the decision is priced low.
- **Price ratios, not bills.** Both models are priced with the same ratios (cache write 1.25,
  cache read 0.1, output 5 times input), from the prompt sizes and not from the cache
  numbers the service reported. Wall-clock seconds are in the rows but depend on what else
  was running.
- **Many comparisons, none corrected.** The tables hold several dozen tests on ten sessions
  a side. A single p near 0.05 among them is weak evidence.
- **Two models of one family, one effort level, one night.** All of it ran within about
  three hours, the chains and the trial right after the first experiment.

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

    python3 bench/handoff/make_chain.py first 10 --work <folder> --out <folder> --troy build/troy
    python3 bench/handoff/make_chain.py second <manifest of the first sessions> --out <folder> --troy build/troy
    python3 bench/handoff/make_chain.py correct <manifest of the second sessions> --work <folder> --out <folder>

prepare the three steps of the chains, each when the sessions of the step before have
finished. `second` keeps a copy of every project, and of Troy's database, as the first
session left it. `again` puts the projects of named second sessions back to that copy when
a run was interrupted, `--conditions` and `--from` make a batch that replaces chains of an
earlier one, and `correct --skip` names second sessions that never finished.

    python3 bench/handoff/collect.py <manifest> <transcript folder> --troy build/troy

scores every finished session and prints the tables. Several manifests can be given, each
followed by its transcript folders, in the order of the steps for a chain. `--scratch`
names a folder in which sessions may keep temporary files (anything else outside a
session's own folder is reported), `--exclude` leaves sessions out by label,
`--prefix-shift` prices the sessions of a run as if the client's prefix had been longer or
shorter by a number of tokens, and `--publish` writes the rows kept in `results/`.

To measure another build of Troy next to the released one, give the batch another name:
`make_chain.py first ... --conditions C-troy --name C-troy2 --troy <the other binary>` and
`make_runs.py ... --conditions A-troy,B-troy --suffix 2 --troy <the other binary>`.
`collect.py` then compares every condition that ends in `troy2` with the one that ends in
`troy`.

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
at a time. The chains and the trial were started the same way, each step as a batch of its
own. A session counts only when the workflow recorded its reply: one that was stopped left
a transcript without one, and `collect.py` passes it over.

**With a real client.** Make a run folder with `prepare.py`, seed a database with `seed.py`,
register `troy --db <file> mcp` as an MCP server and `troy --db <file> context --quiet` as
the session-start hook in the client's settings, start a session in the run folder with the
text of `conditions/task-a.txt`, read the tokens from the client's own session log and score
the folder with `accept.py`.
