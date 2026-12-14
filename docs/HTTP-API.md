# Troy local HTTP API

`troy ui` starts a small HTTP server on the loopback interface and opens the web app it serves.
The web app is the only intended client. This file is the contract between the Go server
(`internal/web`) and the web app (`internal/web/assets`).

In remote mode ([REMOTE.md](REMOTE.md), "The app") the same server forwards the endpoints of
the data to the Troy server's `/api/`, which answers them as described here, and answers those
about this machine (the sign-in code, the AI clients, the guide, where the records are kept)
itself. `GET /api/meta` then also has `remote` (the server's host) and `remoteVersion`.

Everything is JSON unless noted. Field names are camelCase. Times are integer milliseconds since
1970 (`Millis`). Ids are integers.

## Server rules

- Listens on `127.0.0.1` only, on a free port (or `--port`). Never on another interface.
- Every request must carry a `Host` header that names a loopback host: `127.0.0.1`, `localhost`
  or `[::1]`, with any port or none (so a forwarded port still works). Anything else is answered
  with 403, which stops DNS rebinding.
- **Sign-in.** A browser sends the cookies of `127.0.0.1` to every server on that address,
  whatever its port, so Troy uses no cookie at all: it neither sets nor reads one. Instead:
  - At start the server makes the **secret of the run** (32 random bytes as hex). It is kept
    only in the state file `ui.json` next to the database (readable by its owner only) and is
    never in an address or a command line. The `troy` command line signs in with it as
    `Authorization: Bearer <run secret>`.
  - `troy ui` opens `http://127.0.0.1:<port>/?t=<code>`, where `<code>` is a **sign-in code**:
    random, good **once**, for **10 minutes**. A second `troy ui` gets a fresh one from
    `POST /api/sign-in-code` (below), which only the run secret may ask for.
  - `GET /?t=<code>` with a code that is still good uses it up, makes a **secret of this
    browser's own** and answers `302` to `/#s=<browser secret>`. A fragment is never sent to
    any server. A wrong, used or expired code answers `302` to `/` and hands nothing over; so
    does a `HEAD`, which does not use a good code up. The answer is not stored (`Cache-Control: no-store`).
  - The address may also say where the app opens: `/?t=<code>&go=<route>`, where `<route>` is
    a route of the app's router (`#/p/3/now?r=42`, `#/settings`), escaped. The menu of
    `troy app` opens a record this way. A route is `#/` followed by at most 298 letters,
    digits and `/ ? = & , . _ - + %`; anything else is dropped and the app opens at its start.
    After a good code the answer is `302` to `/#s=<browser secret>&to=<route, escaped>`, and
    the app puts the route in the address in place of the secret (it checks the route the same
    way). After a code that does not sign in it is `302` to `/<route>`.
  - Before its router reads the address, the app removes the browser secret from the address
    with `history.replaceState`, so history does not keep it and the address bar does not
    show it. The page signs its own requests in with it, and once the server has accepted one
    of them the app keeps it in `localStorage` under `troy.session`. localStorage belongs to
    the origin, port included: every tab and window of that browser at the server's address
    is signed in (a reload, a link opened in a new tab, a copied link) for as long as that
    server runs, and pages of any other port or site cannot read it. A secret that no answer
    has proven is never stored, so a link that ends in `#s=` and something made up cannot
    replace the secret the other tabs use. The next run has a free port of its own unless
    `--port` names one, and new secrets in any case, so what an earlier run left in storage
    signs nothing in. A private window has storage of its own and signs in on its own. When
    storage does not work (site data is blocked or switched off) a proven secret is kept in
    memory for that page alone. A page reads the stored secret for each request, so it never
    holds a copy of its own that could go stale.
  - Every `/api/` request needs `Authorization: Bearer <secret>`: a browser secret or the run
    secret. Nothing else signs a request in: no cookie, no query parameter. Without a known
    secret the answer is 401 with the error shape below. The app then forgets the secret that
    request was made with, and storage loses it only if it still holds that very secret: if
    the browser holds another one (another tab signed in meanwhile, or the refused secret
    came from a made-up address), the request is made once more with that one instead.
    Otherwise the page shows how to open Troy again, and comes back by itself (its data, its
    route and the event stream) as soon as another tab of the browser signs in, which it
    learns from the `storage` event. A browser secret lives in the server's memory only: it
    is never written to the state file, a log line or an error message, and it ends with the
    server.
  - The app reads `/api/events` with `fetch` and a stream reader (EventSource cannot send the
    header), and fetches downloads (`/api/backup`, the exports) with the header and saves them
    through a temporary object URL under the name the server sends.
- Every `/api/` request that names where it comes from must come from the app itself: an
  `Origin` header must be the server's own origin (`http://` and the request's `Host`), and a
  `Sec-Fetch-Site` header must be `same-origin` or `none`. Otherwise the answer is 403, before
  the secret is looked at. A request without these headers (curl) is judged by its
  `Authorization` header alone.
- **Writes** (`POST`, `PATCH`, `PUT`, `DELETE`) also need the header `X-Troy: 1`. The app sends
  `X-Troy: 1` on every request.
- Static files of the app are served without signing in (they hold no data). The HTML carries
  a `Content-Security-Policy` that allows only same-origin scripts, images, fonts and
  connections, and same-origin and inline styles (the app sets styles through the DOM).
- An `OPTIONS` preflight is answered with 403 and no CORS headers.
- Records written through this API carry the agent label `app`. A status change made here is the
  person's decision and always takes over a claim.

### Errors

Any non-2xx answer has this body:

    { "error": { "kind": "notFound" | "invalid" | "conflict" | "database" | "unauthorized" | "forbidden", "message": "text for the person" } }

Status codes: 400 `invalid`, 401 `unauthorized`, 403 `forbidden`, 404 `notFound`, 409 `conflict`,
500 `database`.

## Shapes

    RecordSummary {
      id, projectId: number
      kind: "task" | "decision" | "note" | "result" | "prompt"
      status: "open" | "doing" | "done" | "dropped"
      title: string
      headline: string          // short label made from the title by the server; use it where space is tight
      preview: string           // start of the body on one line
      tags: string[]
      paths: string[]
      source: string            // who created it, for example "claude-code/a3f" or "app"
      assignee: string | null   // set only while status is "doing"
      claimedAt: Millis | null
      stale: boolean            // doing, and claimed more than 24 hours ago
      holder: "live" | "ended" | "unknown" | null
          // null unless status is "doing". "live": the session that claimed it is still running.
          // "ended": that session is gone, so nobody is working on it right now.
          // "unknown": claimed by the app, the command line or a session Troy cannot see.
      isSuperseded: boolean
      linkCount: number
      createdAt, updatedAt: Millis
    }

    Record = RecordSummary & { body: string, rev: number }

    Project { id, name, summary: string, paths: string[], status: "active" | "archived", createdAt, updatedAt: Millis }
    ProjectStats { records, openTasks, doing: number, lastActivity: Millis | null }
    ProjectSummary { project: Project, stats: ProjectStats }

    Relation = "part_of" | "depends_on" | "derived_from" | "supersedes" | "relates_to" | "conflicts_with"
    RecordLink { id, sourceId, targetId: number, relation: Relation, note, createdBy: string, createdAt: Millis }
    LinkedRecord { link: RecordLink, other: RecordSummary, isOutgoing: boolean, phrase: string }
        // phrase: "part of", "contains", "depends on", "blocks", "derived from", "led to",
        // "supersedes", "superseded by", "relates to", "conflicts with" (English; the app translates)

    Advisory { kind: "pathOverlap" | "unfinishedDependency" | "conflict", other: RecordSummary, detail: string }
    BlockedRecord { record: RecordSummary, waitingOn: RecordSummary[] }
    Collision { first, second: RecordSummary, kind: "pathOverlap" | "conflict" | "unfinishedDependency", detail: string }

    ProjectOverview {
      project: Project, stats: ProjectStats
      kindCounts: { task, decision, note, result, prompt: number }
      doing: RecordSummary[]        // oldest claim first
      ready: RecordSummary[]        // open tasks that wait on nothing
      blocked: BlockedRecord[]
      collisions: Collision[]
      decisions: RecordSummary[]    // in effect, newest first
      recent: RecordSummary[]       // most recently updated, not listed above
      parents: { [recordId: string]: number[] }   // for the records above: the ids they are part_of
      parentRecords: RecordSummary[] // the records that `parents` names, so a parent can be shown by title
    }

    GraphSnapshot { records: RecordSummary[], links: RecordLink[], truncated: boolean }
    RecordDetail { record: Record, project: { id, name }, links: LinkedRecord[], advisories: Advisory[] }
    RecordVersion { id, recordId, rev: number, actor: string, changedAt: Millis,
                    title?, body?: string, kind?, status?, tags?, paths?: string[], projectId?: number, assignee?: string }
    SearchHit { record: RecordSummary, snippet: string }
    SimilarRecord { record: RecordSummary, score: number }   // 0..1; 0.85 and above is probably the same item
    TagCount { tag: string, count: number }

Relations read "source <relation> target":

| Relation | Source is | Flow of work (earlier to later) |
|---|---|---|
| `part_of` | the sub-task, target is the parent | none; containment |
| `depends_on` | the dependent, target is the prerequisite | target to source |
| `derived_from` | the product, target is the origin | target to source |
| `supersedes` | the newer record, target is the replaced one | target to source |
| `relates_to` | either (stored with the smaller id as source) | none; symmetric |
| `conflicts_with` | either (stored with the smaller id as source) | none; symmetric |

## Endpoints

### State

    GET /api/meta
      -> { version, os: "windows" | "darwin" | "linux", dbPath, usageLogPath: string,
           ftsAvailable: boolean, dataVersion: number,
           remote?: string, remoteVersion?: string }     // remote mode: the server's host and version;
                                                         // dbPath and usageLogPath are the server's

    GET /api/now
      -> { dataVersion: number,
           doing: [{ record: RecordSummary, projectName: string }],   // every active project, oldest claim first
           projects: ProjectSummary[] }                               // active projects, most recently active first

    GET /api/events                       (text/event-stream)
      event: change   data: { "dataVersion": number }    sent when the database changed, at most about once a second
      A comment line every 15 seconds keeps the connection open. Like every request it needs
      Authorization: Bearer, so the app reads it with fetch, not EventSource: it reopens a
      stream that dropped (after 1, 2, 5, then 10 seconds), takes 45 silent seconds for a
      dropped stream, stops on 401 (and opens it again when the page is signed in once more,
      by any tab of the browser) and closes the stream when the page goes away.

    POST /api/sign-in-code              (Authorization: Bearer <the run secret from ui.json>, X-Troy: 1)
      -> { code: string }              // a fresh sign-in code for /?t=, good once, for 10 minutes
                                       // what a second `troy ui` opens; 403 with a browser's secret

    GET /api/mode?check=1
      -> Mode                          // where this machine's Troy keeps its records; never the owner key
    PUT /api/mode  { mode: "local" }
                 | { mode: "remote", server?: string, key?: string }
      -> Mode                          // switches as `troy remote off` / `on`, `set`, `set-key` do, and
                                       // switches the app at once (REMOTE.md, "Switching in the app")
      Mode = { mode: "local" | "remote",         // what the app shows now
               saved: "local" | "remote",        // what the settings say: what new AI sessions use
               server: string, host: string,     // the saved server, also while the database is used; "" for none
               hasKey: boolean,                  // an owner key is saved (the key itself is never sent)
               database: string,                 // the local database
               fixed: "" | "database" | "environment",   // why this app cannot switch (--db or TROY_DB;
                                                          // TROY_REMOTE or TROY_REMOTE_KEY)
               problem?: string,                 // what is wrong with the saved settings
               check?: { reachable: boolean, keyAccepted: boolean, version?: string, problem?: string } }
                                                 // with ?check=1 and a server to check
      PUT answers 400 for an address or key that is not one, 409 when the server cannot be reached
      or refuses the key (nothing is saved then) and when the app cannot switch. Answered by this
      machine in every mode; troy serve has neither route.

### Projects

    GET    /api/projects?archived=1            -> ProjectSummary[]
    POST   /api/projects                       { name, summary?, paths?: string[] } -> Project
    PATCH  /api/projects/{id}                  { name?, summary?, status?, paths? } -> Project     (paths replaces the list)
    DELETE /api/projects/{id}                  -> 204
    GET    /api/projects/{id}/overview         -> ProjectOverview
    GET    /api/projects/{id}/brief?sessionStart=0|1
      -> { text: string, chars: number, tokens: number }
         // exactly what troy_context returns (or, with sessionStart=1, what the session-start hook
         // prints) for this project, with its estimated token count
    GET    /api/projects/{id}/export           -> text/markdown, as an attachment
    GET    /api/export                         -> every project as one Markdown attachment

### Records

    GET    /api/records?project=&kind=task,decision&status=open,doing&tag=&superseded=1&sort=updated|created&limit=&offset=
      -> RecordSummary[]                        // project omitted means every project; limit default 200, at most 1000
                                                // superseded=1 includes records another one replaced; they are left out otherwise
    GET    /api/records/{id}                   -> RecordDetail
    GET    /api/records/{id}/versions          -> RecordVersion[]   (newest first)
    POST   /api/records
      { projectId, kind, title, body?, tags?, paths?, status?, parent?: number,
        links?: [{ to: number, relation: Relation, note?: string }] }
      -> { record: Record, links: RecordLink[], deduplicated: boolean, similar: SimilarRecord[], advisories: Advisory[] }
    PATCH  /api/records/{id}
      { title?, body?, append?, kind?, status?, tags?, paths?, projectId?, expectedRev?: number }
      -> { record: Record, changed: boolean, advisories: Advisory[], movedFrom: number | null }
    DELETE /api/records/{id}                   -> 204

    GET    /api/search?q=&project=&kind=&status=&tag=&limit=      -> SearchHit[]     (limit default 20, at most 100)
    GET    /api/similar?title=&tags=a,b&project=&exclude=1,2      -> SimilarRecord[]   (project is required)
    GET    /api/tags?project=                  -> TagCount[]

### Links

    POST   /api/links                          { from, to: number, relation: Relation, note?: string } -> RecordLink
    DELETE /api/links/{id}                     -> 204

### Graph

    GET    /api/graph?project=                 -> GraphSnapshot     (project omitted means every project)

### Usage and cost

    GET    /api/stats?days=7                   (days 1 to 90)
      -> { exists: false, log: string, days: number, surface }    when there is no usage log yet
                                                                    (surface as below)
      -> the object `troy stats --json` prints. Keys are snake_case, as on the command line:
         {
           exists: true, log: string, days: number, since, until: string (ISO 8601), rows: number,
           tokens_note: string,          // how tokens are estimated, to show next to every token number
           surface: {                    // what this build adds to a session, measured from the build itself
             instructions:  { chars, tokens: number },
             always_loaded: { chars, tokens: number, tools: string[] },   // definitions sent up front where the client defers the rest
             all_tools:     { chars, tokens: number, tools: number }      // every definition, for clients that load them all
           },
           sessions: { server_starts, with_tool_call, running_from_before, hook_runs, hook_silent,
                       client_processes, hook_processes, hook_processes_with_tool_call: number,
                       by_client, hook_by_state, hook_by_source: { [name: string]: number } },
           tools: [{ name: string, calls, errors, result_chars, result_tokens, argument_tokens,
                     median_micros, p95_micros: number }],
           protocol_errors: number,
           tokens: { instructions_and_tools, hook, tool_results, tool_arguments, total, fixed_per_server_start: number },
                                         // instructions_and_tools is estimated from the handshake replies as they were
                                         // sent (the tool listing with titles and annotations), so it is larger than
                                         // surface, which counts what a model is given
           use: {                        // is what Troy shows and stores actually used?
             shown: number,              // records listed to agents (session start, troy_context, troy_search)
             followed_up: number,        // of those, records the same session then read, updated or linked
             saved: number,              // records saved in the period
             reused: number              // of those, records a later session was shown, read, updated or linked
           },
           coordination: { claims, refused_claims, takeovers, saves, updates, saves_with_advisories,
                           updates_with_advisories, saves_with_similar, duplicate_saves: number,
                           advisories_by_kind: { [kind: string]: number } },
           memory: { context_reads, context_with_records, context_pending, searches, searches_with_hits,
                     searches_without_hits, records_read, records_read_foreign: number },
           projects: { created_on_save, created_with_tool: number,
                       busiest: [{ id: number, name: string, calls, saves, tokens: number }] },
           growth: { records, links, projects: number, records_by_kind: { [kind: string]: number } } | null,
           daily: [{ date: string, server_starts, tool_calls, tokens: number }]
         }

### Setup

    GET    /api/clients
      -> [{ id: string, name: string, installed: boolean,
            connected: boolean | null,        // null: cannot tell
            hasHooks: boolean,                // this client supports a session-start hook
            hook: boolean | null,             // the hook is installed
            manual: string }]                 // what to paste when connecting by hand
    POST   /api/clients/{id}/connect           -> { message: string }
    POST   /api/clients/{id}/disconnect        -> { message: string }
    GET    /api/guide
      -> { instructions: string,   // section for AGENTS.md or CLAUDE.md
           hook: string,           // the session-start hook as JSON
           allowRule: string }     // the Claude Code permission rule
    POST   /api/demo                           { language: "en" | "ko" } -> { project: Project }
                                               // when the example project exists already, that one is returned
    GET    /api/backup                         -> the database as one file, as an attachment (a consistent copy)

Attachments carry `Content-Disposition` with a file name.
