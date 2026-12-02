# Does Troy save tokens? What the evidence says, and what Troy does about it

This note records the research behind the 0.3 rewrite: what a project-memory tool costs an AI
coding agent, when it pays for itself, what comparable tools and studies found, and which of
those findings Troy acts on. Numbers that are estimates are marked as such. Product behaviour
described here was read from the vendors' documentation in December 2026 and will change.

## The short answer

- Troy cannot show a general token saving yet. The only measurement in this repository is a
  handoff question asked in three sessions per condition (see "Getting agents to use it" in
  `ARCHITECTURE.md`): with the session-start hook the sessions used about a third fewer input
  tokens, 4.3 tool calls instead of 7.7 and 28 seconds instead of 43. When the saved state did not
  point at the right files, the sessions used 1.8 times the tokens, no better than without Troy.
  That is one scenario and a small sample.
- Independent studies of agent memory in 2026 are sobering. On real repository tasks, eleven of
  twelve pairings of a coding agent with an existing memory system did not beat the same agent
  with memory switched off [1]. On 8,000 SWE-bench Verified episodes, resolve rates with memory
  stayed within 0.4 points of no memory, 71.5 to 98.6 percent of the delivered entries were
  irrelevant, and agents acted on 0.4 to 4.1 percent of them [2].
- Where memory tools lose, the causes are specific and avoidable: a fixed block of tool
  definitions and instructions paid in every request [3], one tool round trip per saved item, raw
  transcript-like records instead of short verified cards [1], and delivering entries the agent
  can already see [2].
- So the honest position is: a memory tool pays for itself only when it is cheap to carry, cheap
  to write to, and what it delivers is short, current and points at the work. The 0.3 changes
  are aimed at exactly those things (the measured sizes are below), and Troy now reports its own
  cost and use so the question can be answered with data from real sessions.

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
the most, and only use will show whether it does.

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

What is NOT measured: tokens of whole sessions with and without Troy on 0.3. The size of the
surface is exact; whether agents now batch their saves, and how much exploration the state
spares them, has to be read from real use (`troy stats`, below).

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
