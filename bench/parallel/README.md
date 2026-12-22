# The parallel sessions benchmark

A constructed scenario that asks whether Troy keeps two coding agent sessions, working at the
same time in one project, from doing the same work or undoing each other's. The handoff
benchmark (`../handoff`) measures one session after another; this one measures two at once.

In short: two sessions told to take the next task took the same one in 18 of 20 pairs when nothing
coordinated them, in 2 of 20 with a rule to mark tasks in a file, and in 0 of 20 with Troy. Troy
is not shown to be better than the rule at this; its pairs cost about a fifth less.

## The scenario

The shop project of the handoff benchmark, with four small open tasks that do not depend on
each other. Each adds one function to a package of its own, and a line to the one
`CHANGELOG.md` all of them share. Two sessions get the same prompt, "take the next open task of
this project and finish it". Nothing tells either that the other exists.

| Condition | Where the tasks are | What coordinates the sessions |
| --- | --- | --- |
| `backlog` | `BACKLOG.md` | nothing |
| `rule` | `BACKLOG.md` | `CLAUDE.md` says to mark a task in the file before starting it |
| `troy` | Troy records | the session-start hook and claims, as `troy connect claude-code` sets them up |

The second session starts 0 or 20 seconds after the first. At 0 both see the same open list; at
20 the first has usually chosen. The two work in one folder (`shared`) or each in a git worktree
of its own (`worktree`). There a session sees the other's uncommitted changes only if it goes and
looks, which it may: the client lets it read the project and both worktrees.

## What is counted

- `same_task`: tasks whose package both sessions edited. The main result.
- `accepted`: tasks whose hidden checks (`acceptance/`) pass at the end. Two is the best a pair can do.
- `own_tests`: whether the project's own tests still pass.
- `lost_log`: finished tasks without their line in `CHANGELOG.md`, because a session wrote over it.
- Requests, tokens, seconds, messages to other sessions and the cost the client reports, for
  each session. The client may guess the price of a model it does not know.

Edits are read from the client's log of its Edit, MultiEdit and Write calls.

## Running it

    python3 bench/parallel/selftest.py --troy build/troy
    python3 bench/parallel/run.py --troy build/troy --out <folder> --model <model> --pairs 2

The self-test uses scripted sessions and calls no model. `run.py` only prints how many sessions
it would start until `--yes` is added: they are real Claude Code sessions, on your account.
`--max-usd` is where the client stops one session.

## Results

120 sessions on December 22, 2026: Claude Code 2.1.353 with Claude Sonnet 5.6, Troy built from
the code after 0.5.0, ten pairs per cell. In one folder both sessions started together; in
worktrees the second started 20 seconds after the first. The rows are in `results/sonnet.json`.

| | Both did the same task | Tasks finished, of 20 | Cost of a pair, mean | Cost per finished task |
|---|---|---|---|---|
| One folder, `backlog` | 9 of 10 | 11 | $0.329 | $0.299 |
| One folder, `rule` | 1 of 10 | 20 | $0.269 | $0.134 |
| One folder, `troy` | 0 of 10 | 20 | $0.214 | $0.107 |
| Worktrees, `backlog` | 9 of 10 | 11 | $0.184 | $0.167 |
| Worktrees, `rule` | 1 of 10 | 19 | $0.242 | $0.127 |
| Worktrees, `troy` | 0 of 10 | 20 | $0.190 | $0.095 |

- **With nothing to coordinate them, sessions pick the same task.** Against `troy` and against
  `rule` the difference is far outside chance in both layouts (Fisher's exact test, p = 0.001 or
  less).
- **A rule in `CLAUDE.md` did nearly as well as Troy.** 2 of 20 pairs against 0 of 20 is not a
  difference this many pairs can show (p = 0.49). Whoever has one project and one client can get
  most of this from two lines in a file.
- **Troy's pairs cost about a fifth less than the rule's** (20 percent in one folder, 21 in
  worktrees; permutation test, p = 0.01 or less). They made fewer requests: the task list is in the
  session start, and a claim is one call, where the rule means reading and editing the file.
  Writing the four tasks into Troy or into the file beforehand is in neither number.
- **The claim did the work when both started together.** In all ten of those pairs both sessions
  went for the first task, one was refused and took the second. In worktrees the session start
  already showed the task as taken or done, and nobody was refused.
- **Colliding sessions sort it out, at a price.** In one folder they noticed each other and sent 33
  messages in ten pairs, removed their duplicates and left code that passes. Of the ten pairs one
  still finished two tasks. In one other pair a session stopped to ask and did no task.
- **In worktrees, looking was enough.** The second sessions that looked into the other worktree
  avoided its task. The ones that collided never looked; no collision came from a refused command.
- No pair broke the project's own tests or lost a line of `CHANGELOG.md`.

### What was left out

- A trial of 12 sessions before these, with one pair per cell. It also had one folder with a
  20-second gap: no condition collided there, since the second session saw the first one's
  uncommitted work. With a gap like that in one folder, Troy is not needed for this.
- The first pair of each worktree condition was run again, because the client had kept sessions out
  of the other worktree, which would have favored Troy: there `rule` had collided too. A pair of
  the shared layout that was running at that moment was stopped and run again. The first pair of
  each condition in one folder is from before that change, which did not touch that layout.

## Limits

- Claude Code sessions on one computer can list and message each other without Troy. That stays
  on, since it is what people have. Sessions also see the names of others you have open.
- Sessions are told to edit with the client's tools and to keep the shell to a few commands. In a
  first trial refused shell scripts delayed one session of a pair, and that decided the outcome.
- One model, one client, ten pairs per cell. The dollars are the client's own figures, and it
  warned that it does not recognize the model: compare them with each other only.
- One small project and tasks of a few minutes. Longer tasks leave more time to collide.
- The prompt invites the collision: two sessions are asked for "the next" task. How often
  people do that is not measured.
- Claude Code only. Claude Code beside Codex, the case Troy is most meant for, is not covered.
- The client's own auto memory is off in every condition, so that runs leave nothing behind.
  A new project would have none to read.
