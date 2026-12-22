# The parallel sessions benchmark

A constructed scenario that asks whether Troy keeps two coding agent sessions, working at the
same time in one project, from doing the same work or undoing each other's. The handoff
benchmark (`../handoff`) measures one session after another; this one measures two at once.

No results yet: this folder holds the scenario and the scripts.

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

## Limits known before the first full run

- Claude Code sessions on one computer can list and message each other without Troy. That stays
  on, since it is what people have. Sessions also see the names of others you have open.
- Sessions are told to edit with the client's tools and to keep the shell to a few commands. In a
  first trial refused shell scripts delayed one session of a pair, and that decided the outcome.
- One small project and tasks of a few minutes. Longer tasks leave more time to collide.
- The prompt invites the collision: two sessions are asked for "the next" task. How often
  people do that is not measured.
- Claude Code only. Claude Code beside Codex, the case Troy is most meant for, is not covered.
- The client's own auto memory is off in every condition, so that runs leave nothing behind.
  A new project would have none to read.
