# Does Troy save tokens? What the evidence says, and what Troy does about it

This note records the research behind the 0.3 rewrite: what a project-memory tool costs an AI
coding agent, when it pays for itself, what comparable tools and studies found, and which of
those findings Troy acts on. Numbers that are estimates are marked as such. Product behaviour
described here was read from the vendors' documentation in December 2026 and will change.

## The short answer

- Inside one session Troy saves no tokens. In the handoff benchmark on 0.3 (below) a session
  that took over half-finished work with Troy cost about the same as a session that was
  handed the same facts in a committed notes file (4 to 10 percent more with the writing of
  the records counted), and 3 to 26 percent more than a session that was given nothing.
- What it buys is a session that is not needed. The scenario was built so that a session
  given nothing could not know a decision the code did not show (0 of 20 kept it, against
  60 of 60 with Troy, a typed note or a notes file), and reaching the same result took a
  second session to correct them: 1.3 to 1.6 times the cost of the one session with Troy
  (1.2 to 1.6 with the writing of the records counted). On a task the records had nothing
  to do with, sessions with Troy connected cost what sessions without it cost, within the
  spread: the net of one request fewer for the task (cause not tested) and a request spent
  on saving a record in 8 of 20 and 12 of 20 sessions.
- Sessions leave the record without the user asking, when a standing instruction tells
  them to. In chains of two sessions in which no person wrote a handoff, every first
  session with Troy connected saved a decision the user had stated for later in the task
  message, as Troy's instructions tell it to, and every chain kept it (20 of 20); a project
  rule to keep a notes file did the same (20 of 20). With nothing but the tasks, 17 of 20
  chains lost it. A chain with Troy cost 8 to 17 percent more than a chain with nothing
  (about 8 percent as run, 17 percent with Sonnet at the smaller prefix), about what a
  chain cost whose project tells agents to keep a notes file, and 12 to 22 percent less
  than a chain with nothing and the session that corrects it.
- That is one constructed scenario in which there was something to hand over. Independent
  studies of agent memory in 2026 are sobering about how often that is so on real work. On
  real repository tasks, eleven of twelve pairings of a coding agent with an existing memory
  system did not beat the same agent with memory switched off [1]. On 8,000 SWE-bench
  Verified episodes, resolve rates with memory stayed within 0.4 points of no memory, 71.5 to
  98.6 percent of the delivered entries were irrelevant, and agents acted on 0.4 to 4.1
  percent of them [2].
- Where memory tools lose, the causes are specific and avoidable: a fixed block of tool
  definitions and instructions paid in every request [3], one tool round trip per saved item,
  raw transcript-like records instead of short verified cards [1], and delivering entries the
  agent can already see [2].
- So the honest position is: a memory tool pays for itself only when it is cheap to carry,
  cheap to write to, and what it delivers is short, current and something the code does not
  already show. The 0.3 changes are aimed at exactly those things (the measured sizes are
  below), and Troy reports its own cost and use so the question can be answered with data
  from real sessions.

## What a memory tool costs

Three kinds of cost, in the order they matter.

**1. Round trips.** Every tool call is a model request, and every request re-reads the whole
conversation so far (from the prompt cache at a reduced price, but all of it). With a 60,000
token conversation, one extra round trip costs about as much input as 3,000 to 6,000 uncached
tokens on current Claude models, before counting the call's own arguments and result. Writing
arguments is output, which costs about five times input. "Save each finding as it happens, one
record per call" is therefore the most expensive habit a memory tool can teach.

**2. The fixed block.** Server instructions, always-loaded tool definitions and the
session-start text sit in every request of the session. Cached, a block costs a small fraction
of its size per request, but it is paid in every request, written to the cache again after each
compaction or idle expiry, and paid again by every sub-agent that loads the server. Over a
50-request session a fixed block costs roughly four to eight times its uncached price: four
when a cache read costs 0.05 times input and the cache is never rewritten, eight at 0.1 with
two rewrites.

**3. What is delivered.** A reply the agent does not act on is pure cost, and text that pushes
out more relevant context is worse than that.

A worked example, with stated assumptions (Claude Sonnet-class pricing ratios: cache write 1.25
times input, cache read 0.05 to 0.1 times input, output 5 times input; 50 requests per session;
average conversation 60,000 tokens; two cache rewrites; a Troy call returns 300 tokens and takes
150 tokens of arguments, and its result stays in the conversation for 25 more requests). The
fixed blocks are the sizes measured below with the session start added, at 2.8 characters per
token:

| Design | Fixed block | Round trips by the model | Relative session cost |
|---|---|---|---|
| Troy 0.2 at its limits: instructions, three always-loaded tools, 6,000 character session start, 12 saves and 4 reads | about 3,800 tokens | 16 | 100 |
| Troy 0.2, typical: the example project's session start (1,813 characters), 8 saves and 3 reads | about 2,300 tokens | 11 | about 67 |
| Troy 0.3: shorter instructions, two always-loaded tools, session start at its 2,400 character limit, one batched save, 2 reads | about 2,150 tokens | 3 | about 27 |

These are estimates from text sizes, not measurements of real sessions, and the round trips of
the 0.3 row assume that agents do batch their saves. The point is the shape: most of the cost
is round trips, then the fixed block. The instructions and the definitions loaded up front
shrank by a fifth (the measured table below); the round trips are where the design can save
the most. The handoff benchmark below gives a first measured point: its sessions that took
over work with Troy made seven or eight Troy calls (medians: one read, then status updates)
in a median of three shell commands, and its block of about 6,000 characters measured about
2,400 tokens, about 12 percent more than 2.8 characters per token gives.

**Break-even.** Under the same assumptions, and taking one exploration round trip (a file
read, a search) as a 2,000-token result, the 0.2 design has to spare the agent about 7 to 11
such round trips per session to pay for itself; the 0.3 design about 3.

The arithmetic is in `Scripts/cost-model.py`, which prints these numbers.

## What was measured in this repository

Sizes are characters of the text a model is given, measured on the built binaries of 0.2 (the
Go port at parity with the Swift version) and 0.3, with the example project (`troy demo`).
A tool definition is counted as its name, its description and its input schema, which is how
`troy stats` counts it, so the 0.3 column can be read from any build. Tokens are estimated at
2.8 characters per token for this mostly English text.

| What | 0.2 | 0.3 | Change |
|---|---|---|---|
| Server instructions | 1,650 | 1,030 | 38% less |
| Tool definitions loaded up front | 2,963 (three tools) | 2,533 (two tools) | 15% less |
| All eight tool definitions | 5,676 | 5,258 | 7% less |
| Fixed block where the client defers the other tools (Claude Code): instructions, the definitions loaded up front, the names of the rest | 4,679, about 1,670 tokens | 3,643, about 1,300 tokens | 22% less |
| Fixed block where the client loads every tool: instructions and all definitions | 7,326, about 2,620 tokens | 6,288, about 2,250 tokens | 14% less |
| Session-start text, example project | 1,813 | 1,483 | 18% less |
| Session-start text, upper limit for a large project | 6,000 | 2,400 | 60% less |
| Session-start text when a session resumes and nothing changed | 1,813 | 0 | all of it |
| Tool calls to save three related records | 3, plus calls to link them | 1 | at least 2 fewer round trips |
| Tool calls to take over a task whose session ended | 2 (refused, then again with takeover) | 1 | 1 fewer round trip |

### A handoff benchmark on 0.3

`bench/handoff` holds a constructed scenario and everything needed to run it again: a small
Go project half way through a migration, a decision the earlier session took that the code
does not show, hidden checks, and the scripts that score what a session left behind and read
its tokens from its transcript. In December 2026 it was run on Claude Sonnet 5.5 and Claude
Opus 5.5 in three parts: a first experiment of 200 sessions in which the handoff was
written for the benchmark (80 that take over the work, 20 that correct one that got it
wrong and 100 on an unrelated task), 137 sessions in chains where nobody writes the
handoff, and 160 sessions that tried two wordings of a change to Troy's instructions.
[The benchmark's README](../bench/handoff/README.md) has the conditions, every number and
the limits, and the rows are in `bench/handoff/results/`.

**A session that is handed the records.**

A session took over the migration with nothing, with Troy (the earlier session's eleven
records), with a note the user typed, or with a notes file the earlier session committed. A
second task had nothing to do with the records. Costs are medians in input-token units,
priced from the prompt and the output of every request (cache write 1.25, cache read 0.1,
output 5): once as run, under the client's own system prompt and tool list of about 72,300
tokens (its prefix), and once with the same requests moved to a prefix of 20,000 tokens.
Ten sessions per cell unless a row says more.

| Session | Sonnet: decision kept | Cost as run | At 20,000 | Opus: decision kept | Cost as run | At 20,000 |
|---|---|---|---|---|---|---|
| Handoff with nothing | 0 of 10 | 192,150 | 90,114 | 0 of 10 | 208,572 | 107,391 |
| Handoff with Troy | 10 of 10 | 197,097 | 98,852 | 10 of 10 | 246,964 | 135,011 |
| Handoff with a typed note | 10 of 10 | 182,064 | 90,494 | 10 of 10 | 262,011 | 154,753 |
| Handoff with a committed notes file | 10 of 10 | 197,385 | 97,965 | 10 of 10 | 237,594 | 129,673 |
| Handoff with nothing, then a session that corrects it | 10 of 10 | 323,839 | 140,698 | 10 of 10 | 367,119 | 177,683 |
| Unrelated task with nothing (20 sessions) | | 146,532 | 60,578 | | 150,905 | 64,575 |
| Unrelated task with Troy connected (20 sessions) | | 141,844 | 58,123 | | 152,501 | 66,171 |

What it shows:

- **No saving inside a session.** A session with Troy cost 3 to 10 percent more than one
  with nothing on Sonnet (not a difference ten sessions can establish) and 18 to 26 percent
  more on Opus. Most of that is the work the decision asks for, not Troy: Opus sessions that
  got the decision from the committed file cost 14 to 21 percent more than sessions without
  it (26 to 44 percent with the typed note, about half of it for reading the whole source
  in one step).
- **The saving is the session that is not needed.** Without the decision every session
  finished the migration with the wrong tax rule. Corrected by a second session that was
  told exactly what was wrong, that path cost 1.3 to 1.6 times one session with Troy (1.2 to
  1.6 with the writing of the records counted); put the other way, Troy came to 0.61 to
  0.76 of it.
- **A notes file does the same.** Troy cost 1.00 to 1.04 of the session with the committed
  file, a difference these samples cannot tell from none. Writing is where they differ: by
  Troy's own estimate from text sizes, the eleven records took about 1,790 tokens of
  arguments, the notes file about 270. With that counted, the handoff through Troy cost 4
  to 10 percent more than through the file. What Troy adds was not measured here: the
  records carry status, links and who holds what, and a person can read them in the app.
  That nobody has to remember to write the file is not a difference: in the chains below a
  project rule had every first session write it (20 of 20).
- **Carrying it showed no net cost on this task.** Troy's block made every prompt about
  2,400 tokens longer, which the price model puts at about 4,000 units in a session of five
  requests. On the unrelated task the measured difference ran from about 4,700 units less
  to 1,600 more (0.96 to 1.02 of the cost without Troy), inside the spread between
  sessions. No such session read a record. Inside that net, 8 of 20 Sonnet and 14 of 20
  Opus sessions saved a record of their work and cost 10,000 and 13,500 units more than
  the ones that did not; sessions with Troy made up for it with one request fewer for the
  task itself, for a reason that was not tested (the task is in the same project, whose
  files Troy's session-start text names).
- **Troy's own share of a handoff session** was about 5,300 to 5,500 tokens: the block
  (measured) and, by Troy's estimate from text sizes, one read of eight records (about
  2,360 tokens) and six or seven status updates of about 85 to 105 tokens each.

On these numbers alone (what a prevented correction saves, less the 9,000 units its records
cost to save, divided by what carrying Troy's block through a session of five requests
costs), Troy pays for itself when one session in about 28 to 29 under the large prefix, or
one in about 8 under the small one, would otherwise have needed a correction that a record
prevents. With the request that 8 and 12 of 20 unrelated-task sessions spent on saving a
record priced in as well, and nothing set against it, that becomes one in about 11 to 15
and one in about 5 to 6; the measured sessions with Troy cost no more than those without.
That is arithmetic on one scenario, not a measurement of how often it happens.

**Chains: nobody writes the handoff.** The records of the first part were written for it.
In the second part a first session is asked for the next step of the migration only, and
the user states the tax rule in the same message, for later. A second, fresh session is
then asked to finish the migration. Both sessions get nothing but the tasks, or a project
instruction to keep a `HANDOFF.md`, or Troy with the records from before the rule was
decided. Ten chains per cell; costs are the two sessions together, and in the last row also
the correcting session where a chain needed one (all ten with Sonnet, seven of ten with
Opus).

| Chain | Sonnet: rule kept | Cost as run | At 20,000 | Opus: rule kept | Cost as run | At 20,000 |
|---|---|---|---|---|---|---|
| Nothing but the tasks | 0 of 10 | 336,469 | 147,847 | 3 of 10 | 382,490 | 196,816 |
| A project rule to keep a notes file | 10 of 10 | 356,990 | 163,128 | 10 of 10 | 427,167 | 225,594 |
| Troy | 10 of 10 | 364,681 | 173,440 | 10 of 10 | 413,327 | 213,061 |
| Nothing, with a correcting session where the result was wrong | 10 of 10 | 467,684 | 197,850 | 10 of 10 | 525,819 | 251,348 |

- **Left alone, the rule was lost in 17 of 20 chains.** No Sonnet session without Troy or
  the notes-file rule wrote it down. Four Opus sessions left it as a comment in the code;
  three of the sessions after them followed it, and the fourth declined to act on a claim
  nothing confirmed.
- **With Troy, every first session saved it without the user asking** (Troy's instructions
  and its session-start text ask for it), as one record with a title of 51 to 63 characters
  and a body of 417 to 735, and every second session read it. That held in 60 chains of 60,
  counting the 40 of the trial below. The project rule to keep a notes file did the same in
  its 20 chains.
- **The price of that is 8 to 17 percent of a chain** against a chain with nothing (about 8
  percent as run, 17 percent with Sonnet at the smaller prefix). Against the notes-file
  rule Troy cost 0.94 to 1.06. To the same result, a Troy chain cost 0.78 to 0.88 of the
  chain with nothing and its correction.
- **Where the cost sits.** Besides the block, a first session spends one read, one save and
  two updates, and a second session one read and six updates. In 19 of 20 first sessions the
  save and the closing update were a request of their own, the last before the reply. Such
  a request reads the whole prompt again: 4 to 5 percent of the session.

**A change that was tried and not kept.** Two builds with one more sentence in the
instructions asked sessions to send Troy's calls together with their other tool calls.
With the one that forbids ("Do not spend a step on Troy alone") a handoff took half a
request to one request less and cost 2 to 8 percent less, which stood out from the spread
only with Opus as run (two of eight comparisons, neither of which survives a correction for
the number of tests), in sessions that ran in later batches than the released build's. On
unrelated work one Sonnet session of ten then saved a record, against 8 of 20 before, and
six of the nine that did not said no task covered the work (as did three of the twelve that
saved nothing before). That drop is not established by ten sessions (p 0.20), and whether a
later session needs such a record was not measured. The one that permits ("Batch Troy calls
with your other tool calls") is not told apart from the other by these samples: its handoff
sessions cost 0.94 to 0.95 of the released build's (no p below 0.14), and 3 of 10 Sonnet
sessions saved a record on unrelated work (p 0.58 against 1 of 10). Neither went into Troy.

What it does not show. The scenario was built so that there is something to hand over. In
the chains the user states the fact plainly in the message that gives the task (two
sentences, the reason and the rule, with three worked examples); a fact a session works out
for itself, or one buried in a long session, was not tried. How often real work has a
decision the code does not show, and what happens in a large project, are not measured.
Troy was presented in the prompt and called through a shell bridge, not over a client's own
MCP connection, and the correction was the cheapest one possible. The comparison tables
hold 128 tests, none corrected for their number; 57 have a p below 0.05 and 33 of those
survive a correction. Eight Opus sessions were replaced after preparing a later batch
overwrote the bridge they shared, and two restarts of the machine stopped 16 sessions of
the chains: twelve were run again from a kept copy of their project, and four chains were
replaced. The benchmark's README lists the limits.

### A parallel sessions benchmark after 0.5

`bench/parallel` puts two Claude Code sessions on one project at the same time and tells both to
take the next open task. In December 2026, on Claude Sonnet 5.6 and ten pairs per cell, both did
the same task in 18 of 20 pairs with a task file alone, in 2 of 20 with a rule to mark tasks in
that file, and in 0 of 20 with Troy. Troy and the rule cannot be told apart on collisions with
this many pairs; Troy's pairs cost about a fifth less. [Its README](../bench/parallel/README.md)
has the numbers, what was left out and the limits.

### An earlier measurement on 0.2

Before 0.3 the only measurement was a handoff question asked of Codex in three sessions per
condition (the numbers are under "Getting agents to use it" in `ARCHITECTURE.md`; the
sessions themselves are not in the repository): with the session-start hook the sessions
used about a third fewer input tokens, 4.3 tool calls instead of 7.7 and 28 seconds instead
of 43. When the saved state did not point at the right files, the sessions used 1.8 times
the input tokens, no better than without Troy. Those sessions answered a question about the
handoff, so that measurement says what the state spares in reading, and the benchmark above
says what it spares in redoing.

What is still not measured: sessions of a real client over its own MCP connection, a large
project, and facts that nobody states plainly. `troy stats` (below) shows for your
own use what sessions save and whether a later session uses it.

## What other tools and studies show

| Source | Finding | Weight |
|---|---|---|
| VibeMemBench [1] | 11 of 12 agent and memory-system pairings fail to beat memory-off on real repository tasks. The dominant failure (69 percent) is "form degradation": the relevant history was reached but the useful part was buried in transcript-like records. Ranking misses were about 1 percent. Injecting frozen, verified experience instead raised resolution on four of five agents by 1.1 to 4.5 points (the intervals cross zero) and lowered steps on all five. | Paper, September 2026, not yet replicated |
| Delivered, Not Used [2] | Memory changed resolve rates by at most 0.4 points; most delivered entries were irrelevant; two systems mostly restated content the agent could still see. | Paper, November 2026 |
| A test of a popular memory plugin [3] | The plugin added about 5,200 tokens to every request, almost all of it tool definitions; the injected memory itself was about 250 tokens. On a small task the memory runs processed about twice the context of simply retyping the rule. | One author, three runs |
| Vendor documentation [4][5] | Claude Code defers MCP tool definitions by default (tool search) and loads only tool names and server instructions at session start, except tools marked always-load. Session-start hook output is capped, and the hook is told whether the session is starting, resuming or was just compacted. | First party |
| Anthropic engineering posts [6] | Keep the smallest set of high-signal tokens; fetch details just in time; few, consolidated tools; concise results by default. | First party guidance |

What works in the tools people keep using: state injected by a hook rather than left to the
agent's judgment; a "ready" query that needs no ranking model; an index first and details on
demand; short structured records; replacing instead of appending; and a board that shows a
person what is in progress.

## What Troy 0.3 does about it

| Finding | Change |
|---|---|
| The fixed block is paid in every request | Shorter server instructions; only `troy_save` and `troy_update` are loaded up front; a test pins the size of the whole MCP surface so it cannot grow unnoticed. |
| Session-start text should be small and current | The hook prints a lean state (2,400 characters at most instead of 6,000): in progress, what can start, a few blocked, collisions, recent decisions, with a pointer to the rest. When a session resumes it prints nothing unless the project changed while the session was away. |
| Each save is a round trip | `troy_save` takes up to ten records in one call and can link them to each other; replies are shorter; the instructions say that several records fit in one call. |
| Transcript-like records hurt | A title over 80 characters or a body over 2,000 gets a one-line nudge; the state is titles only, cut at 90 characters; bodies are read on demand. |
| Stale state misleads agents and people | A running session holds a lock that the operating system releases when it ends, so "in progress" distinguishes a live holder from one whose session is gone, and a task left by an ended session can be claimed without the refusal and retry. |
| Read-only commands should not wait | The session-start hook and every command that only reads no longer take the database's write lock on the way out. |
| Nobody measures | `troy stats` and the app's Insights page show what Troy adds to a session (instructions, definitions, session start, calls) and whether what it shows is used: how many shown records the session followed up on, and how many saved records a later session used again. |

Not done, on purpose: no model calls inside Troy, no embeddings (ranking was not where memory
systems lost [1]), no capture of conversations.

## How to check it on your own sessions

    troy stats                 cost of the surface, calls, and the two use ratios
    troy stats --days 30 --json

`troy stats` prints two things. The cost side is exact in characters: what this build adds to
a session, what each tool returned, how often the session-start hook printed nothing. The use
side is two ratios: of the records Troy showed to agents, how many the same session then read,
updated or linked; and of the records saved, how many a later session was shown or used. A low
first ratio means state is delivered and ignored. A low second ratio means memory is written
and never read. Neither is a saving in tokens, and Troy does not claim one; together they say
whether the cost buys anything.

Exact token counts are in each client's own session logs; Troy estimates from text size
(about 2.8 characters per token and 0.8 token per non-ASCII character, accurate to about a
quarter, less for Korean).

## Sources

1. Fan et al., "VibeMemBench: Evaluating Memory Systems for Coding Agents on Real Repository Coding Tasks", arXiv 2609.23570, September 2026. https://arxiv.org/abs/2609.23570
2. Xu, Li and Xu, "Delivered, Not Used: Evaluating Agent Memory at Its Point of Use", arXiv 2611.01718, November 2026. https://arxiv.org/abs/2611.01718
3. I. Choudhary, "Claude-Mem Tested: Perfect Recall, but at a Cost of 5,200 Tokens Per Request", HackerNoon, November 2026. https://hackernoon.com/claude-mem-tested-perfect-recall-but-at-a-cost-of-5200-tokens-per-request
4. Claude Code documentation, "Connect Claude Code to tools via MCP". https://code.claude.com/docs/en/mcp
5. Claude Code documentation, "Hooks reference". https://code.claude.com/docs/en/hooks
6. Anthropic, "Effective context engineering for AI agents" and "Writing effective tools for agents", 2025. https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents , https://www.anthropic.com/engineering/writing-tools-for-agents
