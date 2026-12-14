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
| anything else | – | `404`, empty. |

### Signing in

- Every request to `/mcp` carries `Authorization: Bearer <owner key>`. The key is compared as
  SHA-256 digests in constant time, before the body is read.
- A missing or wrong key answers `401` with `WWW-Authenticate: Bearer realm="troy"` and an
  empty body. Nothing about the server (version, database, tools) is visible without the key.
- Failed attempts are limited: after 20 failures within a minute every request without the
  right key answers `429` until the minute is over. A request with the right key is never
  limited. (The platform's proxy hides the caller's address, so the budget is one for all.)
- A request with an `Origin` header is refused with `403`: no web page is meant to call `/mcp`
  (this also stops DNS rebinding).

### Limits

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
     `A-Z a-z 0-9 _ -`; an unknown one starts a session.
  2. `Mcp-Session-Id`, which the server hands out in its answer to `initialize`. An unknown or
     expired one answers `404`, and the client starts over with `initialize` (MCP spec).
  3. Neither, on a request of the stateless protocol revision: one shared session per client
     name (`_meta` `io.modelcontextprotocol/clientInfo`), so stateless calls of one client keep
     one label.
- Requests of one session run one at a time, in the order they arrive. Sessions run side by
  side.
- At most 64 sessions are kept. A session unused for 12 hours ends, and so does the one unused
  longest when a 65th starts. Ending a session closes its `mcp.Server`: its registry entry
  shows that it ended, so its claims read `session ended`.
- `Troy-Place` (from the bridge): where the client works, as `base64url(JSON)` without padding
  of an `mcp.Place`. Taken on every request. A place that does not decode answers `400`.
- `Troy-Agent` (from the bridge): the client's `TROY_AGENT`, which replaces the agent label.
- On `SIGTERM` or `SIGINT` the server stops taking requests, ends every session and exits.

### No folders on the server

A server must never take its own file system for the client's. In remote mode the
`mcp.Server` (`ServerOptions.Remote`):

- reads no environment of its own process for agent behaviour (`TROY_AGENT` comes from the
  `Troy-Agent` header only), and runs no `git`;
- has, as its working folder, the place the request carries, or none;
- accepts a folder in a tool's arguments (`"project": "/Users/me/dev/shop"`, the `path` of
  `troy_new_project`) only when it names the place's own folder or its project root; any other
  folder is refused with a tool error that says to name the project by id or name;
- with no place, needs the project named in each call by id or exact name, and its server
  instructions say so.

### Moving a database in

At start, when `<db>.import` exists next to the database (for example
`/workspace/troy.db.import`), the server checks that it is a Troy database it can open, moves
the current database and its `-wal` and `-shm` files aside as `<db>.replaced-<UTC time>`, and
renames the import into place. It logs one line saying so. Upload the file, then restart.

## On each machine: `troy remote`

    troy remote set https://troy-example.onpod.ai     # the server's address
    troy remote new-key                               # a new owner key, kept on this machine
    troy remote key --env-file <file>                 # writes TROY_OWNER_KEY=<key> (mode 0600) for the server's settings
    troy remote key --copy                            # copies the key to the clipboard, prints nothing
    troy remote set-key                               # reads a key from stdin (a second machine)
    troy remote status                                # checks the address and the key
    troy remote off                                   # back to the local database

The settings are kept in `remote.json` in Troy's data folder (the folder of the default
database), readable by the owner only, written whole and renamed into place. The key is never
printed. `TROY_REMOTE` (address) and `TROY_REMOTE_KEY` override the file. A command run with
an explicit `--db` always works on that local database.

### The bridge

With a remote set, `troy mcp` does not open a database. It:

- works out the place once, from its working folder (`mcp.ExaminePlace`), and sends it with
  every request as `Troy-Place`, with a `Troy-Session` of its own and `Troy-Agent` when
  `TROY_AGENT` is set;
- sends each line from stdin as one `POST /mcp` and writes the reply as one line to stdout,
  one request at a time (a reply in `text/event-stream` is written one `data` event per line);
- retries a request that could not reach the server, or got `502`, `503` or `504`, for up to
  30 seconds (a server waking from sleep), then answers a request that has an id with a
  JSON-RPC error that names the server and the problem;
- at the end of stdin sends `DELETE /mcp` for its session.

### The session-start hook

`troy context --quiet` with a remote set asks the server for `troy_context` with this
machine's place (a one-off session it ends at once), within 8 seconds, and prints the text. Like
the local hook it prints nothing and fails silently when there is nothing to say or the server
cannot be reached.

### Commands that read the local database

`now`, `search`, `read`, `projects`, `export`, `backup`, `stats`, `ui` and `app` still read the
local database. With a remote set they first print one line to stderr saying that the remote
holds the current records.

## Cloud sessions

A cloud session reaches the server directly:

- Claude Code (also on the web): a custom connector at `https://<host>/mcp` with the header
  `Authorization: Bearer <owner key>`, or an `.mcp.json` server of type `http` whose header
  reads the key from an environment variable.
- Codex: `[mcp_servers.troy]` with `url = "https://<host>/mcp"` and
  `bearer_token_env_var = "TROY_REMOTE_KEY"`.

Such a session has no place: it names the project (id or exact name) in its calls.
