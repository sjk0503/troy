#!/usr/bin/env node
// A stand-in for `troy ui`, for developing the web app before the Go server exists.
// Development only: never embedded, made-up data, everything in memory.
//
//   node internal/web/dev/mock-server.mjs [options]
//
//   --port <n>      port on 127.0.0.1 (default 4780)
//   --lang ko|en    language of the example project (default en)
//   --empty         start with no projects: the first-run screen
//   --large         add a made-up project of about 150 records, plus small ones
//   --auth          sign in as the real server does; prints the address to open (works once)
//   --token <text>  the sign-in code of that address, with --auth (default: random)
//   --slow <ms>     delay every API answer, to look at loading states
//   --os <name>     the system the server says it runs on: darwin (default), windows or linux
//   --usage <mode>  what /api/stats answers: full (default), old (a log from before the newer
//                   counts), quiet (a log with nothing in the period) or none (no usage log)
//   --old-server    answer as a server from before `holder` and the newer usage counts existed
//
// It serves internal/web/assets at / and implements docs/HTTP-API.md over the in-memory
// store, writes included, plus /api/events, which fires on writes. Paths under /__dev/ are
// test controls and not part of the API (see the end of this file).

import { createServer } from 'node:http';
import { readFile, stat } from 'node:fs/promises';
import { readFileSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
import { dirname, extname, join, normalize, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Store, TroyError, seedProject, KINDS, STATUSES } from './mock-store.mjs';
import { mockStats } from './mock-stats.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const assetsRoot = resolve(here, '..', 'assets');
const repoRoot = resolve(here, '..', '..', '..');

// MARK: Options

const SYSTEMS = ['darwin', 'windows', 'linux'];
const USAGE_MODES = ['full', 'old', 'quiet', 'none'];

function oneOf(value, allowed, flag) {
  if (!allowed.includes(value)) throw new Error(`${flag} is one of: ${allowed.join(', ')}.`);
  return value;
}

function options(argv) {
  const result = { port: 4780, lang: 'en', empty: false, large: false, auth: false, token: null, slow: 0, os: 'darwin', usage: null, oldServer: false };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    const value = () => {
      i += 1;
      if (argv[i] == null) throw new Error(`${flag} needs a value.`);
      return argv[i];
    };
    if (flag === '--port') result.port = Number(value());
    else if (flag === '--lang') result.lang = value() === 'ko' ? 'ko' : 'en';
    else if (flag === '--empty') result.empty = true;
    else if (flag === '--large') result.large = true;
    else if (flag === '--auth') result.auth = true;
    else if (flag === '--token') result.token = value();
    else if (flag === '--slow') result.slow = Number(value());
    else if (flag === '--os') result.os = oneOf(value(), SYSTEMS, '--os');
    else if (flag === '--usage') result.usage = oneOf(value(), USAGE_MODES, '--usage');
    else if (flag === '--old-server') result.oldServer = true;
    else if (flag === '--help' || flag === '-h') result.help = true;
    else throw new Error(`Unknown option ${flag}. Try --help.`);
  }
  return result;
}

const fixtures = {
  demo: JSON.parse(readFileSync(join(here, 'fixtures', 'app-demo.json'), 'utf8')),
  large: JSON.parse(readFileSync(join(here, 'fixtures', 'app-large.json'), 'utf8')),
};

/** A store filled with the chosen fixtures. */
export function buildStore({ lang = 'en', empty = false, large = false, oldServer = false } = {}) {
  const store = new Store();
  store.sendsHolder = !oldServer;
  if (empty) return store;
  // The example project first, so its records keep the numbers the README shows.
  seedProject(store, fixtures.demo, { lang });
  if (large) {
    for (const project of fixtures.large.projects) seedProject(store, project, { lang });
  }
  return store;
}

// MARK: Setup endpoints: made-up clients, guide and meta

function version() {
  try {
    return readFileSync(join(repoRoot, 'VERSION'), 'utf8').trim() + '-mock';
  } catch {
    return '0.0.0-mock';
  }
}

/** Where things are on each system: made-up folders of a person called "me". */
const PLACES = {
  darwin: {
    binary: '/Users/me/.local/bin/troy', database: '/Users/me/Library/Application Support/Troy/troy.db',
    usage: '/Users/me/Library/Application Support/Troy/troy-usage.db',
    files: { 'claude-code': '~/.claude/settings.json', codex: '~/.codex/hooks.json', cursor: '~/.cursor/mcp.json',
      'claude-desktop': '~/Library/Application Support/Claude/claude_desktop_config.json' },
  },
  windows: {
    binary: String.raw`C:\Users\me\AppData\Local\Programs\Troy\troy.exe`, database: String.raw`C:\Users\me\AppData\Local\Troy\troy.db`,
    usage: String.raw`C:\Users\me\AppData\Local\Troy\troy-usage.db`,
    files: { 'claude-code': String.raw`C:\Users\me\.claude\settings.json`, codex: String.raw`C:\Users\me\.codex\hooks.json`,
      cursor: String.raw`C:\Users\me\.cursor\mcp.json`, 'claude-desktop': String.raw`C:\Users\me\AppData\Roaming\Claude\claude_desktop_config.json` },
  },
  linux: {
    binary: '/home/me/.local/bin/troy', database: '/home/me/.local/share/troy/troy.db',
    usage: '/home/me/.local/share/troy/troy-usage.db',
    files: { 'claude-code': '~/.claude/settings.json', codex: '~/.codex/hooks.json', cursor: '~/.cursor/mcp.json',
      'claude-desktop': '~/.config/Claude/claude_desktop_config.json' },
  },
};

/** A path as it is written inside JSON: a backslash twice. */
const inJSON = (path) => path.replaceAll('\\', '\\\\');

function makeClients(system = 'darwin') {
  const binary = PLACES[system].binary;
  const snippet = `{\n  "mcpServers": {\n    "troy": {"command": "${inJSON(binary)}", "args": ["mcp"]}\n  }\n}`;
  return [
    { id: 'claude-code', name: 'Claude Code', installed: true, connected: true, hasHooks: true, hook: true,
      manual: `claude mcp add --transport stdio --scope user troy -- ${binary} mcp` },
    { id: 'codex', name: 'Codex', installed: true, connected: false, hasHooks: true, hook: false,
      manual: `codex mcp add troy -- ${binary} mcp` },
    { id: 'claude-desktop', name: 'Claude Desktop', installed: true, connected: false, hasHooks: false, hook: null, manual: snippet },
    { id: 'cursor', name: 'Cursor', installed: true, connected: null, hasHooks: false, hook: null, manual: snippet },
    { id: 'vscode', name: 'VS Code', installed: false, connected: false, hasHooks: false, hook: null,
      manual: `code --add-mcp '{"name":"troy","type":"stdio","command":"${inJSON(binary)}","args":["mcp"]}'` },
    { id: 'gemini', name: 'Gemini CLI', installed: false, connected: false, hasHooks: false, hook: null,
      manual: `gemini mcp add --scope user troy ${binary} mcp` },
  ];
}

const HOOK_NOTES = {
  'claude-code': 'Claude Code runs it when a session starts.',
  codex: 'Codex runs it only after you have reviewed and trusted it: /hooks in the CLI, Review hooks in the app.',
};

function connectClient(client, system) {
  const file = PLACES[system].files[client.id];
  if (!client.installed) {
    const tool = client.manual.split(' ')[0];
    throw new TroyError('invalid', `The command "${tool}" was not found. Install it, or run this yourself:\n${client.manual}`);
  }
  if (client.manual.trim().startsWith('{')) {
    client.connected = true;
    return `${client.name}: added "troy" to ${file}. Restart ${client.name} to load it.`;
  }
  let text = client.connected === true ? `${client.name}: the server "troy" is already registered.` : `${client.name}: registered the server "troy".`;
  client.connected = true;
  if (client.hasHooks) {
    text += client.hook
      ? ` The session-start hook is already in ${file}. ${HOOK_NOTES[client.id]}`
      : ` Added the session-start hook to ${file}. ${HOOK_NOTES[client.id]}`;
    client.hook = true;
  }
  return text;
}

function disconnectClient(client, system) {
  if (client.connected !== true) throw new TroyError('notFound', `${client.name} has no server named "troy".`);
  client.connected = false;
  let text = `${client.name}: removed the server "troy".`;
  if (client.hasHooks && client.hook) {
    client.hook = false;
    text += ` Removed the session-start hook from ${PLACES[system].files[client.id]}.`;
  }
  return text;
}

// The section for AGENTS.md or CLAUDE.md, as Sources/TroyMCP/AgentGuide.swift has it.
const GUIDE_INSTRUCTIONS = `## Troy (project memory)

This project keeps its tasks, decisions and findings in Troy, a local memory graph shared by every AI tool on this machine (MCP server \`troy\`).

- At the start of a session call \`troy_context\` and read what is in progress, ready and blocked.
- Claim a task before working on it: \`troy_update {id, status: "doing"}\`. Do not work on a task another session holds.
- Save decisions (with the reason), findings and results with \`troy_save\` as they happen, not at the end.
- Link what you save: \`parent\` for sub-tasks, \`links\` for depends_on, derived_from, supersedes, relates_to and conflicts_with.
- Finish with \`troy_update {id, status: "done", append: "Outcome: ..."}\`.`;

const guideHook = (system) => `{
  "hooks": {
    "SessionStart": [
      { "hooks": [ { "type": "command", "command": "${inJSON(PLACES[system].binary)} context --quiet", "timeout": 10 } ] }
    ]
  }
}`;

const GUIDE_ALLOW_RULE = '{ "permissions": { "allow": ["mcp__troy"] } }';

// MARK: HTTP helpers

const MIME = {
  '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8', '.json': 'application/json; charset=utf-8', '.svg': 'image/svg+xml',
  '.png': 'image/png', '.ico': 'image/x-icon', '.txt': 'text/plain; charset=utf-8', '.md': 'text/markdown; charset=utf-8',
};

const STATUS_OF = { invalid: 400, unauthorized: 401, forbidden: 403, notFound: 404, conflict: 409, database: 500 };

class HttpError extends Error {
  constructor(kind, message) {
    super(message);
    this.kind = kind;
  }
}

function sendJSON(response, status, value) {
  const body = JSON.stringify(value);
  response.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store', 'Content-Length': Buffer.byteLength(body) });
  response.end(body);
}

function sendError(response, kind, message) {
  sendJSON(response, STATUS_OF[kind] ?? 500, { error: { kind, message } });
}

async function readBody(request) {
  const chunks = [];
  let size = 0;
  for await (const chunk of request) {
    size += chunk.length;
    if (size > 2_000_000) throw new HttpError('invalid', 'The request is too large.');
    chunks.push(chunk);
  }
  if (size === 0) return {};
  try {
    const value = JSON.parse(Buffer.concat(chunks).toString('utf8'));
    if (value == null || typeof value !== 'object' || Array.isArray(value)) throw new Error('not an object');
    return value;
  } catch {
    throw new HttpError('invalid', 'The request body is not a JSON object.');
  }
}

function intParam(text, name) {
  if (text == null || text === '') return null;
  if (!/^[0-9]{1,15}$/.test(text)) throw new HttpError('invalid', `"${text}" is not a number for ${name}.`);
  return Number(text);
}

function listParam(text, allowed, name) {
  if (text == null || text === '') return [];
  const items = text.split(',').map((item) => item.trim()).filter(Boolean);
  for (const item of items) {
    if (!allowed.includes(item)) throw new HttpError('invalid', `"${item}" is not a ${name}. Use one of: ${allowed.join(', ')}.`);
  }
  return items;
}

// The policy the Go server sends with the app's files. The mock sends the same one, so that
// something the policy forbids (an inline script, a file from elsewhere) fails here too.
const APP_POLICY = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; font-src 'self'; "
  + "connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'";

async function serveFile(response, root, relative, method, { policy = false } = {}) {
  const target = normalize(join(root, relative));
  if (target !== root && !target.startsWith(root + sep)) return sendError(response, 'forbidden', 'Outside the served folder.');
  try {
    const info = await stat(target);
    if (info.isDirectory()) return sendError(response, 'notFound', 'No such file.');
    const data = await readFile(target);
    response.writeHead(200, {
      'Content-Type': MIME[extname(target).toLowerCase()] ?? 'application/octet-stream',
      'Content-Length': data.length,
      'Cache-Control': 'no-store',
      'X-Content-Type-Options': 'nosniff',
      ...(policy ? { 'Content-Security-Policy': APP_POLICY, 'Referrer-Policy': 'no-referrer', 'X-Frame-Options': 'DENY' } : {}),
    });
    response.end(method === 'HEAD' ? undefined : data);
  } catch {
    sendError(response, 'notFound', 'No such file.');
  }
  return undefined;
}

// MARK: The server

/**
 * Starts the mock. Returns `{ server, store, url, runToken, signInUrl, close }`; tests and scripts use it
 * directly, the command line below prints where it listens.
 */
export async function startMock(given = {}) {
  const config = { port: 4780, lang: 'en', empty: false, large: false, auth: false, token: null, slow: 0, os: 'darwin', usage: null, oldServer: false, ...given };
  // Nothing was ever saved in an empty database, so no agent has started a usage log either.
  config.usage ??= config.empty ? 'none' : config.oldServer ? 'old' : 'full';
  let store = buildStore(config);
  let clients = makeClients(config.os);
  // Sign-in as the real server does it (docs/HTTP-API.md, "Server rules"): the address carries
  // a code that works once and expires; it is traded at / for a secret of the browser's own,
  // handed over in the fragment (/#s=<secret>); every API request then carries that secret
  // as Authorization: Bearer. No cookie is set or read. `runToken` stands for the secret of
  // the run the command line has: it alone may ask for a fresh code.
  const CODE_LIFE = 10 * 60_000;
  const codes = new Map();
  const sessions = new Set();
  const runToken = randomBytes(32).toString('hex');
  const newCode = (given = null) => {
    const code = given ?? randomBytes(32).toString('hex');
    codes.set(code, Date.now() + CODE_LIFE);
    return code;
  };
  const takeCode = (code) => {
    const expires = codes.get(code);
    codes.delete(code);
    return expires != null && Date.now() < expires;
  };
  const bearer = (request) => {
    const header = request.headers.authorization ?? '';
    return header.startsWith('Bearer ') ? header.slice(7).trim() : '';
  };
  const signedIn = (request) => {
    const given = bearer(request);
    return given !== '' && (given === runToken || sessions.has(given));
  };
  let firstUrl = null;
  const streams = new Set();

  // At most one change event a second, as the real server promises.
  let lastSent = 0;
  let pending = null;
  const broadcast = () => {
    pending = null;
    lastSent = Date.now();
    const frame = `event: change\ndata: ${JSON.stringify({ dataVersion: store.dataVersion })}\n\n`;
    for (const stream of streams) stream.write(frame);
  };
  const changed = () => {
    if (pending) return;
    const wait = Math.max(0, 1000 - (Date.now() - lastSent));
    pending = setTimeout(broadcast, Math.min(wait, 1000));
  };
  const watch = () => store.onChange(changed);
  watch();
  const keepAlive = setInterval(() => {
    for (const stream of streams) stream.write(': keep-alive\n\n');
  }, 15_000);

  const origin = () => `http://127.0.0.1:${config.port}`;

  async function api(request, response, url) {
    const method = request.method;
    const path = url.pathname;
    const query = url.searchParams;
    const parts = path.split('/').filter(Boolean).slice(1); // after "api"
    const id = (text, what) => {
      const value = intParam(text, what);
      if (value == null) throw new HttpError('notFound', `No ${what} ${text}.`);
      return value;
    };
    const ok = (value) => sendJSON(response, 200, value);
    const done = () => {
      response.writeHead(204, { 'Cache-Control': 'no-store' });
      response.end();
    };
    const route = `${method} ${parts[0] ?? ''}`;

    // State
    if (route === 'GET meta' && parts.length === 1) {
      return ok({
        version: version(), os: config.os, dbPath: PLACES[config.os].database, usageLogPath: PLACES[config.os].usage,
        ftsAvailable: true, dataVersion: store.dataVersion,
      });
    }
    if (route === 'POST sign-in-code' && parts.length === 1) {
      if (bearer(request) !== runToken) throw new HttpError('forbidden', 'Only the troy command line may ask for a sign-in code.');
      return ok({ code: newCode() });
    }
    if (route === 'GET now' && parts.length === 1) return ok(store.now());
    if (route === 'GET events' && parts.length === 1) {
      response.writeHead(200, { 'Content-Type': 'text/event-stream; charset=utf-8', 'Cache-Control': 'no-store', Connection: 'keep-alive' });
      response.write(': connected\n\n');
      streams.add(response);
      request.on('close', () => streams.delete(response));
      return undefined;
    }

    // Projects
    if (parts[0] === 'projects') {
      if (parts.length === 1 && method === 'GET') return ok(store.projectList(query.get('archived') === '1'));
      if (parts.length === 1 && method === 'POST') return ok(store.createProject(await readBody(request)));
      const projectId = id(parts[1], 'project');
      if (parts.length === 2 && method === 'PATCH') return ok(store.updateProject(projectId, await readBody(request)));
      if (parts.length === 2 && method === 'DELETE') {
        store.deleteProject(projectId);
        return done();
      }
      if (parts.length === 3 && method === 'GET' && parts[2] === 'overview') return ok(store.overview(projectId));
      if (parts.length === 3 && method === 'GET' && parts[2] === 'brief') return ok(store.brief(projectId, query.get('sessionStart') === '1'));
      if (parts.length === 3 && method === 'GET' && parts[2] === 'export') {
        return sendDownload(response, `${store.project(projectId).name}.md`, 'text/markdown; charset=utf-8', store.exportMarkdown(projectId));
      }
    }
    // Not in docs/HTTP-API.md yet: every project in one Markdown file (the old app could do this).
    if (route === 'GET export' && parts.length === 1) {
      return sendDownload(response, 'Troy.md', 'text/markdown; charset=utf-8', store.exportMarkdown(null));
    }

    // Records
    if (parts[0] === 'records') {
      if (parts.length === 1 && method === 'GET') {
        return ok(store.list({
          projectId: intParam(query.get('project'), 'project'),
          kinds: listParam(query.get('kind'), KINDS, 'kind'),
          statuses: listParam(query.get('status'), STATUSES, 'status'),
          tag: query.get('tag'),
          includeSuperseded: query.get('superseded') === '1',
          sort: query.get('sort') === 'created' ? 'created' : 'updated',
          limit: intParam(query.get('limit'), 'limit') ?? 200,
          offset: intParam(query.get('offset'), 'offset') ?? 0,
        }));
      }
      if (parts.length === 1 && method === 'POST') return ok(store.create(await readBody(request), 'app'));
      const recordId = id(parts[1], 'record');
      if (parts.length === 2 && method === 'GET') return ok(store.detail(recordId));
      if (parts.length === 2 && method === 'PATCH') {
        const patch = await readBody(request);
        // A status change made in the app is the person's decision and takes over a claim.
        return ok(store.update(recordId, patch, 'app', { takeover: patch.status != null }));
      }
      if (parts.length === 2 && method === 'DELETE') {
        store.deleteRecord(recordId);
        return done();
      }
      if (parts.length === 3 && method === 'GET' && parts[2] === 'versions') return ok(store.versionsOf(recordId));
    }
    if (route === 'GET search' && parts.length === 1) {
      return ok(store.search({
        text: query.get('q') ?? '',
        projectId: intParam(query.get('project'), 'project'),
        kinds: listParam(query.get('kind'), KINDS, 'kind'),
        statuses: listParam(query.get('status'), STATUSES, 'status'),
        tag: query.get('tag'),
        limit: intParam(query.get('limit'), 'limit') ?? 20,
      }));
    }
    if (route === 'GET similar' && parts.length === 1) {
      const projectId = intParam(query.get('project'), 'project');
      if (projectId == null) throw new HttpError('invalid', 'Similar records are looked up in one project: pass project.');
      store.project(projectId);
      return ok(store.similar({
        title: query.get('title') ?? '',
        tags: (query.get('tags') ?? '').split(',').map((tag) => tag.trim()).filter(Boolean),
        projectId,
        exclude: (query.get('exclude') ?? '').split(',').filter(Boolean).map((item) => intParam(item, 'exclude')),
      }));
    }
    if (route === 'GET tags' && parts.length === 1) return ok(store.tags(intParam(query.get('project'), 'project')));

    // Links
    if (route === 'POST links' && parts.length === 1) return ok(store.link(await readBody(request), 'app'));
    if (route === 'DELETE links' && parts.length === 2) {
      store.unlink(id(parts[1], 'link'));
      return done();
    }

    // Graph
    if (route === 'GET graph' && parts.length === 1) return ok(store.graph(intParam(query.get('project'), 'project')));

    // Usage and cost: this mock has no usage log.
    if (route === 'GET stats' && parts.length === 1) {
      const days = query.has('days') ? intParam(query.get('days'), 'days') : 7;
      if (days == null || days < 1 || days > 90) throw new HttpError('invalid', 'days must be between 1 and 90 (the log keeps 90 days).');
      return ok(mockStats({ days, store, mode: config.usage, log: PLACES[config.os].usage }));
    }

    // Setup
    if (parts[0] === 'clients') {
      if (parts.length === 1 && method === 'GET') return ok(clients.map((client) => ({ ...client })));
      if (parts.length === 3 && method === 'POST') {
        const client = clients.find((item) => item.id === parts[1]);
        if (!client) throw new HttpError('notFound', `No client "${parts[1]}".`);
        if (parts[2] === 'connect') return ok({ message: connectClient(client, config.os) });
        if (parts[2] === 'disconnect') return ok({ message: disconnectClient(client, config.os) });
      }
    }
    if (route === 'GET guide' && parts.length === 1) {
      return ok({ instructions: GUIDE_INSTRUCTIONS, hook: guideHook(config.os), allowRule: GUIDE_ALLOW_RULE });
    }
    if (route === 'POST demo' && parts.length === 1) {
      const body = await readBody(request);
      return ok({ project: seedProject(store, fixtures.demo, { lang: body.language === 'ko' ? 'ko' : 'en' }) });
    }
    if (route === 'GET backup' && parts.length === 1) {
      const day = new Date().toISOString().slice(0, 10);
      return sendDownload(response, `Troy ${day}.db`, 'application/octet-stream',
        'This is the mock server. The real one sends a consistent copy of the database here.\n');
    }

    throw new HttpError('notFound', `No such endpoint: ${method} ${path}.`);
  }

  function sendDownload(response, name, type, body) {
    const data = Buffer.from(body, 'utf8');
    // RFC 5987, so a Korean project name survives as a file name.
    const fallback = name.replace(/[^\x20-\x7e]/g, '_').replace(/["\\]/g, '_');
    response.writeHead(200, {
      'Content-Type': type,
      'Content-Length': data.length,
      'Content-Disposition': `attachment; filename="${fallback}"; filename*=UTF-8''${encodeURIComponent(name)}`,
      'Cache-Control': 'no-store',
    });
    response.end(data);
    return undefined;
  }

  // Test controls. Not part of the API; the real server has nothing like them.
  async function control(request, response, url) {
    const body = request.method === 'POST' ? await readBody(request) : {};
    if (url.pathname === '/__dev/agent' && request.method === 'POST') {
      // What an agent in another process would do through MCP: { agent, action, id?, draft?, patch? }.
      const agent = String(body.agent ?? 'codex/7c1');
      if (body.action === 'save') return sendJSON(response, 200, store.create(body.draft, agent));
      if (body.action === 'claim') return sendJSON(response, 200, store.update(body.id, { status: 'doing' }, agent, { takeover: !!body.takeover }));
      if (body.action === 'done') return sendJSON(response, 200, store.update(body.id, { status: 'done', append: body.append ?? undefined }, agent, { takeover: !!body.takeover }));
      if (body.action === 'update') return sendJSON(response, 200, store.update(body.id, body.patch ?? {}, agent, { takeover: !!body.takeover }));
      if (body.action === 'link') return sendJSON(response, 200, store.link(body.link, agent));
      if (body.action === 'end') {
        // The agent's session is over (the client was closed): what it claimed has nobody behind it.
        store.endSession(agent);
        return sendJSON(response, 200, { ended: agent });
      }
      throw new HttpError('invalid', 'action is one of: save, claim, done, update, link, end.');
    }
    if (url.pathname === '/__dev/reset' && request.method === 'POST') {
      // Start over with other fixtures: { fixture: "demo" | "large" | "empty", lang }.
      const previous = store.dataVersion;
      store = buildStore({
        lang: body.lang === 'ko' ? 'ko' : body.lang === 'en' ? 'en' : config.lang, empty: body.fixture === 'empty', large: body.fixture === 'large', oldServer: config.oldServer,
      });
      store.dataVersion = previous + 1000;
      clients = makeClients(config.os);
      watch();
      changed();
      return sendJSON(response, 200, { dataVersion: store.dataVersion });
    }
    if (url.pathname === '/__dev/sign-in' && request.method === 'POST') {
      // What a second `troy ui` prints: a fresh address that signs one more browser in, once.
      return sendJSON(response, 200, { url: signInUrl() });
    }
    if (url.pathname === '/__dev/sign-out' && request.method === 'POST') {
      // What a restart of `troy ui` does to an open page: its session is no longer valid.
      config.auth = true;
      sessions.clear();
      codes.clear();
      for (const stream of streams) stream.end();
      return sendJSON(response, 200, { url: signInUrl() });
    }
    if (url.pathname === '/__dev/usage' && request.method === 'POST') {
      // What /api/stats answers from now on: { mode: "full" | "old" | "quiet" | "none" }.
      if (!USAGE_MODES.includes(body.mode)) throw new HttpError('invalid', `mode is one of: ${USAGE_MODES.join(', ')}.`);
      config.usage = body.mode;
      changed();
      return sendJSON(response, 200, { usage: config.usage });
    }
    if (url.pathname === '/__dev/state') {
      return sendJSON(response, 200, {
        dataVersion: store.dataVersion, projects: store.projects.length, records: store.records.length, links: store.links.length,
        streams: streams.size, auth: config.auth, sessions: sessions.size, url: config.auth ? signInUrl() : origin() + '/',
      });
    }
    throw new HttpError('notFound', 'No such test control.');
  }

  const server = createServer(async (request, response) => {
    try {
      // Only this machine, under its own name: anything else is a rebinding attempt.
      const host = request.headers.host ?? '';
      if (host !== `127.0.0.1:${config.port}` && host !== `localhost:${config.port}`) {
        return sendError(response, 'forbidden', 'Troy answers only on 127.0.0.1.');
      }
      const url = new URL(request.url, `http://${host}`);
      const method = request.method ?? 'GET';

      if (url.pathname.startsWith('/__dev/')) return await control(request, response, url);

      if (url.pathname.startsWith('/api/') || url.pathname === '/api') {
        if (config.auth && !signedIn(request)) {
          return sendError(response, 'unauthorized', 'This page is not signed in. Run "troy ui" to open Troy again.');
        }
        if (method !== 'GET' && method !== 'HEAD') {
          if (request.headers['x-troy'] !== '1') return sendError(response, 'forbidden', 'Writes need the X-Troy header.');
          const from = request.headers.origin;
          if (from && from !== `http://${host}`) return sendError(response, 'forbidden', 'Writes are accepted from the Troy app only.');
        }
        if (config.slow > 0) await new Promise((wake) => setTimeout(wake, config.slow));
        return await api(request, response, url);
      }

      if (method !== 'GET' && method !== 'HEAD') return sendError(response, 'notFound', 'No such endpoint.');

      // Sign-in: the address `troy ui` opens carries a code that works once. Only GET uses it.
      if (url.pathname === '/' && url.searchParams.has('t')) {
        let location = '/';
        if (method === 'GET' && takeCode(url.searchParams.get('t'))) {
          const session = randomBytes(32).toString('hex');
          sessions.add(session);
          location = `/#s=${session}`;
        }
        response.writeHead(302, { Location: location, 'Cache-Control': 'no-store' });
        return response.end();
      }
      // The graph engineer's harness and fixtures, as files.
      if (url.pathname.startsWith('/dev/')) return await serveFile(response, here, decodeURIComponent(url.pathname.slice('/dev/'.length)), method);
      const relative = url.pathname === '/' ? 'index.html' : decodeURIComponent(url.pathname.slice(1));
      return await serveFile(response, assetsRoot, relative, method, { policy: true });
    } catch (error) {
      if (error instanceof TroyError || error instanceof HttpError) return sendError(response, error.kind, error.message);
      console.error(error);
      return sendError(response, 'database', String(error?.message ?? error));
    }
  });

  await new Promise((ready, failed) => {
    server.once('error', failed);
    server.listen(config.port, '127.0.0.1', ready);
  });
  config.port = server.address().port;
  // The address to print: it signs one browser in, once.
  function signInUrl() {
    return `${origin()}/?t=${newCode()}`;
  }
  if (config.auth) firstUrl = `${origin()}/?t=${newCode(config.token)}`;

  return {
    server,
    get store() { return store; },
    /** The secret of the run, as the command line has it: Authorization: Bearer, and POST /api/sign-in-code. */
    get runToken() { return runToken; },
    /** The address printed at start. With --auth it signs one browser in, once. */
    get url() { return config.auth ? (firstUrl ??= signInUrl()) : `${origin()}/`; },
    /** A fresh address that signs one more browser in, once (what a second `troy ui` prints). */
    signInUrl,
    close: () => new Promise((closed) => {
      clearInterval(keepAlive);
      if (pending) clearTimeout(pending);
      for (const stream of streams) stream.end();
      server.close(closed);
      server.closeAllConnections?.();
    }),
  };
}

// MARK: Command line

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  let config;
  try {
    config = options(process.argv.slice(2));
  } catch (error) {
    console.error(error.message);
    process.exit(2);
  }
  if (config.help) {
    console.log(readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n').slice(1, 21).map((line) => line.replace(/^\/\/ ?/, '')).join('\n'));
    process.exit(0);
  }
  const mock = await startMock(config);
  console.log(`Troy mock server: ${mock.url}`);
  console.log(`${mock.store.projects.length} projects, ${mock.store.records.length} records. Made-up data, kept in memory only.`);
}
