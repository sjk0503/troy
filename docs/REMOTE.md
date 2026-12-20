# Troy on a server

Troy normally runs on the machine where the agents run: every AI client starts `troy mcp`,
which opens the database on that machine. Remote mode puts the database on a server of the
owner's, so that sessions on other machines and in the cloud (Claude Code on the web, Codex
cloud) read and write the same memory.

One person owns a Troy server. There are no accounts: whoever holds the **owner key** is the
owner, and nobody else can do anything with it.

Three pieces:

| Piece | Runs where | What it is |
|---|---|---|
| `troy serve` | the server | MCP over HTTP (Streamable HTTP) on one database, behind the owner key. |
| `troy mcp`, with a remote set | each machine | A bridge: stdio from the AI client on one side, the server on the other. It works out the project from the working folder on its own machine and tells the server. |
| `troy remote` | each machine | Sets the server's address and the owner key for this machine, and checks them. |
| `troy ui`, `troy app`, with a remote set | each machine | The web app and the menu bar icon, showing the server's records. The app's API requests are forwarded to the server by this machine's `troy`, which adds the owner key; no browser ever holds it. Its settings and its menu switch between the local database and the server. |

A client that cannot run `troy` (a cloud session) talks to `troy serve` directly with the owner
key as `Authorization: Bearer <key>`, and names the project in its calls.

## The server: `troy serve`

    TROY_OWNER_KEY=<key> troy --db /workspace/troy.db serve [--listen :8080]

- `--listen` is the address to listen on; default `:$PORT` when `PORT` is set, else `:8080`.
- The owner key comes from `TROY_OWNER_KEY` and nowhere else (never a flag: command lines are
  visible to other processes). It must be at least 32 characters. Without one the server
  refuses to start. It is never logged or echoed.

### Routes

| Method and path | Owner key | Answer |
|---|---|---|
| `GET /healthz` | no | `200`, `ok`. Touches no database, for the platform's health checks. |
| `GET /robots.txt` | no | `User-agent: *` / `Disallow: /`. |
| `POST /mcp` | yes | One JSON-RPC message in, its reply out (below). |
| `GET /mcp` | yes | `405`, `Allow: POST, DELETE`: the server opens no stream of its own. |
| `DELETE /mcp` | yes | Ends the session the request names: `204`, or `404` when there is none. |
| `/api/...` | yes | The app's API ([HTTP-API.md](HTTP-API.md)) on the server's database, for a `troy ui` or `troy app` in remote mode (below, "The app"). |
| anything else | – | `404`, empty. |

### Signing in

- Every request to `/mcp` and `/api/` carries `Authorization: Bearer <owner key>`. The key is
  compared as SHA-256 digests in constant time, before the body is read.
- A missing or wrong key answers `401` with `WWW-Authenticate: Bearer realm="troy"` and an
  empty body. Nothing about the server (version, database, tools) is visible without the key.
- Failed attempts are limited: the first failure opens a fixed window of one minute, and after
  20 failures in it every request without the right key answers `429` with `Retry-After` until
  the window ends. A missing key counts as a failure. A request with the right key never reaches
  the limiter. (The platform's proxy hides the caller's address, so the budget is one for all.)
- A request with an `Origin` header is refused with `403` before the key is looked at, and does
  not count as a failure: no web page is meant to call `/mcp`, and a page must not be able to
  spend the budget and lock the owner out (this also stops DNS rebinding).
- `/api/` refuses, in the same way, a request with `Origin` or with `Sec-Fetch-Site` (any
  value): only a `troy` program calls it, and a recent browser sends `Sec-Fetch-Site` on every
  request, also on one that sends no `Origin` (a page that loads the address as an image).
- The checks run in this order: `Origin`, key, method, `Content-Type`, body, `Troy-Place`. On
  `/api/`: `Origin` and `Sec-Fetch-Site`, key, the bound below, then the API's own checks.

### Limits

- At most 32 requests to `/mcp` and `/api/` are in flight across the server. One more is
  answered `503` with `Retry-After: 1` at once, before anything is read (`/healthz` and
  `/robots.txt` are exempt). A bridge retries such an answer. The event streams
  (`GET /api/events`) are counted apart: at most 8 are open, and one more is answered `503`
  with `Retry-After: 5`.
- A body over 4 MiB: `413`. `Content-Type` other than `application/json`: `415`.
- Header read 10 s, whole request 60 s, reply 120 s, idle keep-alive 120 s, headers 32 KiB.
- Every answer carries `Cache-Control: no-store`, `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: no-referrer`.

### MCP over HTTP

- `POST /mcp` takes one JSON-RPC message (an object). The reply, when there is one, is `200`
  with `application/json`; a notification or a response from the client gets `202` and no
  body. The server never answers with a stream.
- **Sessions.** Each session is one `mcp.Server`, as one `troy mcp` process is on a machine:
  its own agent label (`claude-code/a3f`), its own entry in the session registry, its own
  connection to the database. A session is named, in this order, by:
  1. `Troy-Session` (the bridge sends a random one of its own): 16 to 128 characters from
     `A-Z a-z 0-9 _ -`. An unknown one starts a session only for `initialize` and for a
     request of the stateless revision; any other message for it answers `404` with an empty
     body (the server restarted, or the session expired), so that the client starts over with
     `initialize` and the session never carries on without having seen one.
  2. `Mcp-Session-Id`, which the server hands out in its answer to `initialize`. An unknown or
     expired one answers `404`, and the client starts over with `initialize` (MCP spec).
  3. Neither, on a request of the stateless protocol revision: one shared session per client
     name (`_meta` `io.modelcontextprotocol/clientInfo`), so stateless calls of one client keep
     one label.
  A request that names no session and is neither `initialize` nor stateless answers `400`
  ("start with initialize"). The three kinds of name never collide: they are kept apart inside.
- Requests of one session run one at a time, in the order they arrive. Sessions run side by
  side.
- At most 64 sessions are kept. A session unused for 12 hours ends, and so does the one unused
  longest when a 65th starts. Ending a session closes its `mcp.Server`: its registry entry
  shows that it ended, so its claims read `session ended`.
- `Troy-Place` (from the bridge): where the client works, as `base64url(JSON)` without padding
  of an `mcp.Place`. Taken on every request. A place that does not decode answers `400`, and so
  does one with a path no client could have sent: every path field (`folder`, `canonical`,
  `root`, `enclosing`, `worktree`, `undetermined`, `link`, `home`), when not empty, must be
  absolute and already clean in the style of the place's `system` (`/...`, or a Windows drive
  or UNC path), so never an unexpanded `~`, and be at most 4096 bytes (a `~` inside a name, such
  as a Windows short name `PROGRA~1`, is part of a real path); `enclosing` has at most 64 entries;
  `root` and `link` are neither the top of a file system nor the home folder.
- `Troy-Agent` (from the bridge): the client's `TROY_AGENT`, which replaces the agent label.
  At most 64 characters from `A-Z a-z 0-9 . _ / -`, else `400`. Sending the value the session
  already has changes nothing. Every label a session wrote with stays held in the session
  registry (an open, locked file) until the session ends, so a session may use at most 4
  distinct values; a fifth answers `400`. A value it has used before is taken up again without
  opening anything new.
- `Troy-Request` (from the bridge): a number, 1 to 20 digits (else `400`), unique within its
  session and the same on every retry of one message. The session keeps the number and the full
  answer (`200` with its JSON, or `202`) of the last request it finished. A request that
  carries that number gets the same answer again and does not run: a retry after the first
  try was committed (a proxy timed out, a connection broke after the request was written) never
  applies a message twice. Requests of a session run one at a time, so a retry that arrives while
  the first try is still running waits for it and then gets its answer. A request without the
  header is simply run, and clears the stored number. Only the last request is remembered, and
  a session that is gone (restarted server, expiry) remembers nothing: its next message answers
  `404`, and the bridge starts the session over (below).
- On `SIGTERM` or `SIGINT` the server stops taking requests, ends every session and exits.

### The app's API

`/api/` is the API of [HTTP-API.md](HTTP-API.md) on the server's database, for the app of a
machine in remote mode (below, "The app"). It has the endpoints of the data only: the sign-in
code, the AI clients, the guide and `/api/run` are about a machine and answer `404` here. It
writes with the agent label `app`, as the app on a machine does. The brief is made by a runtime
of the server (no folder, home or environment of the server's own), the usage summary reads the
server's usage log, and whether the session holding a record has ended comes from the server's
session registry. Writes need `X-Troy: 1`, as in the app's own server. The database is opened
for the API at its first request, not before.

### No folders on the server

A server must never take its own file system for the client's. In remote mode the
`mcp.Server` (`ServerOptions.Remote`):

- reads no environment of its own process for agent behaviour (`TROY_AGENT` comes from the
  `Troy-Agent` header only), and runs no `git`;
- has, as its working folder, the place the request carries, or none;
- accepts a folder in a tool's arguments (`"project": "/Users/me/dev/shop"`, the `path` of
  `troy_new_project`) only when it names the place's own folder or its project root (the
  repository root, or for a worktree or repository whose main folder git cannot name, the folder
  that holds its `.git` file); any other folder is refused with a tool error that says to name
  the project by id or exact name (for `path`: that the server can link only the session's
  folder or its project root);
- links a new project to the folder's canonical spelling as the client's machine gave it, since
  a server cannot canonicalize a stored link later;
- with no place, needs the project named in each call by id or exact name, and its server
  instructions say so. `troy_context` without a project answers that, followed by the list of
  projects; `troy_search` searches every project; `troy_new_project` creates the project
  without a folder and says why;
- reads `TROY_USAGE` and `TROY_TRACE` from the environment it is given, never `TROY_AGENT` or
  `TROY_PROJECT`.

Paths are compared as the server's `internal/core` compares them, so a client on another kind
of system than the server (a Windows client of a Linux server) is not supported yet.

### Moving a database in

At start, when `<db>.import` exists next to the database (for example
`/workspace/troy.db.import`), the server checks that it is a Troy database it can open, moves
the current database and its `-wal` and `-shm` files aside as `<db>.replaced-<UTC time>`, and
renames the import into place. It logs one line saying so. Upload the file, then restart.
The import must be one complete file, as `troy backup` writes it: an `<db>.import-wal` or
`-shm` next to it is refused, before the import is opened at all (SQLite would replay and then
delete a stray log). An import that is not a Troy database stops the server from
starting and changes nothing.

## On each machine: `troy remote`

    troy remote set https://troy.example.com          # the server's address
    troy remote new-key                               # a new owner key, kept on this machine
    troy remote key --env-file <file>                 # writes TROY_OWNER_KEY=<key> (mode 0600) for the server's settings; refuses a file that exists
    troy remote key --copy                            # copies the key to the clipboard, prints only "Copied"
    troy remote set-key                               # reads a key from stdin (a second machine)
    troy remote status                                # checks the address and the key
    troy remote off                                   # back to the local database; the address and the key stay saved
    troy remote on                                    # back to the saved server
    troy remote forget                                # deletes the saved address and key (the local database is used)

The local database and the server are separate stores: switching between them moves, copies
and deletes no record. A `troy mcp` that is running keeps what it started with; sessions
started after a switch use the new choice.

The settings are kept in `remote.json` in the folder of the default database (which follows
`TROY_DB`), readable by the owner only, written whole and renamed into place: `url`, `key`, and
`off` (true after `off`: the address and the key are kept and not used; `on` and `set` clear
it). The key is never
printed. `TROY_REMOTE` (address) and `TROY_REMOTE_KEY` override the file, but the saved key belongs to
the saved address: when `TROY_REMOTE` names another address, the saved key is not used, and only
`TROY_REMOTE_KEY` can supply one (with none, `status` says the key is "not set" and the bridge
fails with a clear message). No HTTP client of Troy follows a redirect, so the key never goes
to an address other than the one set; a 3xx answer is an error that names its status. Troy's
child processes (git, the clipboard program, the browser, an AI client's own commands) are
started without `TROY_REMOTE_KEY` and `TROY_OWNER_KEY` in their environment. A remote is active
when an address is set and neither `--db` nor `TROY_DB` names a database: a run with either
always works on that local database. An address that is not valid makes `troy mcp` fail rather
than quietly fall back to the local database.

### The bridge

With a remote set, `troy mcp` does not open a database. It:

- works out the place once, from its working folder (`mcp.ExaminePlace`), and sends it with
  every request as `Troy-Place`, with a `Troy-Session` of its own and `Troy-Agent` when
  `TROY_AGENT` is set;
- sends each line from stdin as one `POST /mcp` and writes the reply as one line to stdout,
  one request at a time (a reply in `text/event-stream` is written one `data` event per line);
  each message carries a `Troy-Request` number, counted up from 1;
- retries a request that could not reach the server, or got `502`, `503` or `504`, for up to
  30 seconds (a server waking from sleep), with the same `Troy-Request` number on every try, so
  that a message the server already ran is answered from its stored answer and never applied
  twice; then answers a request that has an id with a JSON-RPC error that names the server
  and the problem;
- remembers the client's last `initialize` line, and its `notifications/initialized` when it
  sent one after it. On a `404` (the server lost the session) it sends that `initialize` again
  (the reply is discarded), then `notifications/initialized`, and tries the message once more,
  once; if that fails too the client gets the error;
- answers a stdin line over 4 MiB, which it drops, with a JSON-RPC error with `"id": null`,
  code `-32600`, so the client is not left waiting (and says so on stderr);
- at the end of stdin, and on `SIGTERM`, `SIGINT` or `SIGHUP`, sends `DELETE /mcp` for its
  session (once); after a signal it then exits, so a killed client's session ends at once.

### The session-start hook

`troy context --quiet` with a remote set asks the server for `troy_context` with this
machine's place (a one-off session it ends at once), within 8 seconds, and prints the text. Like
the local hook it prints nothing and fails silently when there is nothing to say or the server
cannot be reached.

### The app: `troy ui` and `troy app`

With a remote set, `troy ui` and `troy app` (the menu bar icon) show the server's records and
open no database. The browser never talks to the server and never holds the owner key:

- The local `troy` serves the web app on `127.0.0.1` as in local mode, and the browser signs in
  to it as in local mode (a sign-in code, then a secret of the browser's own).
- Its `/api/` endpoints of the data are forwarded to the server's `/api/`, with the owner key
  added by the local `troy`. A request is forwarded only once it has passed every local check
  (host, sign-in, origin, `X-Troy` on writes) and matched a route of the API; it goes to the
  path of that route, rebuilt from its parts with each value escaped (a value `.` or `..` is
  refused), with its query. Only `Accept`, `Content-Type` and `X-Troy` are sent along, and only
  `Content-Type`, `Content-Length`, `Content-Disposition` and `Retry-After` come back: never the
  browser's own secret or cookies, never the server's other headers. A request body is read
  here first, at most 2 MiB.
- The endpoints about this machine are answered here and never forwarded: the sign-in code,
  the AI clients and connecting them, the guide, and `GET /api/run` (which a second `troy ui`
  asks). The server has none of them. `GET /api/meta` is the server's, with this machine's
  `version` and `os`, and `remote` (the server's host) and `remoteVersion` added; the settings
  page then says the data is on that server.
- An answer the browser must not take for its own: the server refusing the key (`401`) is
  answered `502` with a message that names `troy remote status`; too many failed sign-ins
  (`429`) `503`; a redirect, an empty `404` (a server too old to have the API) or any answer
  that is not the API's JSON `502` with a message of its own. An error of the API (JSON) is
  passed on as it is.
- A request that only reads is tried again for up to 20 seconds when the server cannot be
  reached or answers `502`, `503` or `504` (a server waking up); a write is sent once.
- `GET /api/events` is the server's event stream, passed on as it arrives; it ends when the
  browser goes away, the local server stops, or nothing came for 45 seconds, and the app opens
  it again.
- The menu bar icon reads `GET /api/now` of the server and follows its event stream: a change
  is shown at once, and the menu is read again every minute besides. While the server cannot
  be reached the menu keeps the records of the last reading and says `Cannot reach <host>`.

The state file of a running `troy ui` or `troy app` names the server it shows, and a second
`troy ui` opens a running one only when it shows the same (the local database, or the same
server). A server of a release before remote mode has no `GET /api/run`; it is asked its
`/api/meta` instead and taken for the local database it names, so an upgrade does not start a
second app next to a running one.

A remote set without an owner key (after `troy remote set`, before `set-key`) is still the
remote: the app starts, sends nothing, and every request of the data says that no owner key is
saved and where to enter it; the menu says `No owner key for <host>`. Settings that cannot be
read leave the app on the local database, and its settings page says what is wrong.

The app follows the remote also when `--db` names the default database, because the entry that
starts `troy app` at login and `--detach` name it so (`troy --db <default> app --no-open`). A
`--db` naming another database, or `TROY_DB`, keeps it on that database.

### Switching in the app

The settings page has a section "Where records are kept" (`#/settings/mode`), and the menu of
the icon says where the records are (`Records: this computer` or `Records: Troy server <host>`)
with one item to switch: to this computer's database, to the saved server when an address and
a key are saved, or `Use a Troy Server…`, which opens that section. Both make the change that
`troy remote off`, `on`, `set` and `set-key` make, through `GET` and `PUT /api/mode` of the
local `troy` (docs/HTTP-API.md):

- Going to the server checks it first (`/healthz`, then a ping with the key); a server that
  cannot be reached or refuses the key changes nothing, and the answer says why. The address
  follows the rules of `troy remote set` (https; http only for this machine); a key typed in
  follows those of `set-key` (one line of at least 32 characters, no spaces). Without a typed
  address or key the saved ones are used.
- Going to this computer saves `off`: the address and the key stay saved.
- The owner key goes one way: from the page's password field to the local `troy`, which writes
  it to `remote.json`. No answer holds it (`GET /api/mode` says only `hasKey`), the page never
  fills the field in, and it empties the field once the switch is made. `/api/mode` passes the
  same checks as every endpoint of the app (host, sign-in, origin, `X-Troy` on writes), and is
  answered by this machine only: it is not forwarded and troy serve has no such route.
- The running app switches at once and keeps its port and the sign-in of its browsers. Its
  event streams end, the browsers open them again on the new store and load what they show
  again, and the old store is closed once no request uses it. The state file is written again
  with what the app shows.
- The app also follows a change made with `troy remote` in a terminal: it looks at
  `remote.json` every 2 seconds.
- An app started with `--db` naming another database, `TROY_DB`, `TROY_REMOTE` or
  `TROY_REMOTE_KEY` cannot switch: the page says why and shows no switch, and the menu shows
  where the records are without the item.

### Commands that read the local database

`now`, `search`, `read`, `projects`, `export`, `backup` and `stats` still read the local
database. With a remote active they first print one line to stderr: `Troy is set to the remote
server <host>; this command reads the local database, which the remote does not update.`

## Cloud sessions

A cloud session reaches the server directly:

- Claude Code (also on the web): a custom connector at `https://<host>/mcp` with the header
  `Authorization: Bearer <owner key>`, or an `.mcp.json` server of type `http` whose header
  reads the key from an environment variable.
- Codex: `[mcp_servers.troy]` with `url = "https://<host>/mcp"` and
  `bearer_token_env_var = "TROY_REMOTE_KEY"`.

Such a session has no place: it names the project (id or exact name) in its calls.

## Running it in a container

The `Dockerfile` at the top of the repository builds a static `troy` on alpine and runs
`troy serve` with the database at `/workspace/troy.db` (`TROY_DB`), listening on `$PORT`
(8080), with `GOMEMLIMIT=320MiB` for a 512 MB container. `/workspace` must be a persistent
volume. Give the owner key as the environment variable `TROY_OWNER_KEY`, from a file rather
than a command line (`troy remote key --env-file <file>` writes one), and delete the file
afterwards.

To move a database in: `troy backup <file>` on the machine that has it, copy the file to
`/workspace/troy.db.import`, restart the container.

`.dockerignore` lists by name what is not sent to the build (version control, agents' and
editors' state, key files, databases, docs) rather than excluding everything with `*` and
letting `go.mod`, `go.sum`, `cmd` and `internal` back in with `!` exceptions: a builder that
packs the folder itself, as some hosting services' build commands do, may not handle the exceptions and would then
send nothing but the Dockerfile.
