// What the mock answers to GET /api/stats: the object `troy stats --json` prints, with made-up
// numbers shaped like real use (busy weekdays, quiet weekends, a log that began some weeks
// ago). Everything is derived from one series of days, so the 7, 30 and 90 day views agree
// with each other, and nothing depends on chance: the same day always gives the same numbers.

const DAY = 86_400_000;
/** How many days ago the made-up usage log began. Earlier days are empty, as in a real log. */
const LOG_AGE_DAYS = 46;

// name, share of calls, error rate, tokens returned per call, tokens of arguments per call, median microseconds
const TOOLS = [
  ['troy_context', 0.21, 0, 640, 8, 4200],
  ['troy_save', 0.27, 0.012, 96, 142, 6100],
  ['troy_update', 0.24, 0.035, 72, 44, 3900],
  ['troy_search', 0.11, 0, 318, 12, 5200],
  ['troy_read', 0.09, 0.006, 548, 6, 1500],
  ['troy_link', 0.05, 0.02, 41, 18, 2100],
  ['troy_projects', 0.02, 0, 124, 2, 900],
  ['troy_new_project', 0.01, 0, 58, 31, 3300],
];

/** What this build adds to a session: sizes close to the real server's, rounded. */
const SURFACE = {
  instructions: { chars: 1650, tokens: 413 },
  always_loaded: { chars: 3700, tokens: 925, tools: ['troy_context', 'troy_save', 'troy_update'] },
  all_tools: { chars: 7272, tokens: 1818, tools: 8 },
};
const FIXED_PER_START = SURFACE.instructions.tokens + SURFACE.all_tools.tokens;
const HOOK_TOKENS_PER_RUN = 648;
const CLIENTS = [['claude-code', 0.58], ['codex', 0.27], ['cursor', 0.09], ['gemini-cli', 0.06]];

export const TOKENS_NOTE = "Estimated from text size for current Claude models (about 2.8 characters per token, 0.8 token per non-ASCII character), accurate to about a quarter; exact numbers are in each client's own session logs.";

/** A small repeatable generator: the same seed gives the same numbers. */
function numbers(seed) {
  let state = (seed * 2654435761) >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let value = Math.imul(state ^ (state >>> 15), 1 | state);
    value = (value + Math.imul(value ^ (value >>> 7), 61 | value)) ^ value;
    return ((value ^ (value >>> 14)) >>> 0) / 4294967296;
  };
}

/** Splits `total` by shares into whole numbers that add up to it (largest remainder first). */
export function split(total, shares) {
  const sum = shares.reduce((all, share) => all + share, 0) || 1;
  const exact = shares.map((share) => (total * share) / sum);
  const parts = exact.map(Math.floor);
  let left = total - parts.reduce((all, part) => all + part, 0);
  const order = exact.map((value, index) => [value - Math.floor(value), index]).sort((a, b) => (b[0] - a[0]) || (a[1] - b[1]));
  for (const [, index] of order) {
    if (left <= 0) break;
    parts[index] += 1;
    left -= 1;
  }
  return parts;
}

/** One made-up day of use. `index` counts days since 1970; `age` is how many days ago it was. */
function day(index, age) {
  const empty = { server_starts: 0, with_tool_call: 0, tool_calls: 0, hook_runs: 0, hook_silent: 0, hook_pending: 0 };
  if (age > LOG_AGE_DAYS) return empty;
  const next = numbers(index);
  const weekday = new Date(index * DAY).getUTCDay();
  const weekend = weekday === 0 || weekday === 6;
  // The first days of the log are quieter: one client, a few sessions.
  const settled = Math.min(1, (LOG_AGE_DAYS - age + 4) / 14);
  const starts = Math.round((weekend ? 0.3 : 1) * settled * (3 + next() * 6));
  const withCall = Math.round(starts * (0.6 + next() * 0.25));
  const calls = Math.round(withCall * (4 + next() * 5));
  // A hook runs at most starts, and again after a resume or a compaction.
  const hookRuns = Math.round(starts * 0.8 * (1 + next() * 0.5));
  const silent = Math.round(hookRuns * (0.15 + next() * 0.14));
  const pending = Math.round((hookRuns - silent) * 0.06);
  return { server_starts: starts, with_tool_call: withCall, tool_calls: calls, hook_runs: hookRuns, hook_silent: silent, hook_pending: pending };
}

const iso = (moment) => new Date(moment).toISOString().slice(0, 19) + 'Z';
const share = (value, part) => Math.round(value * part);

/**
 * The stats of the last `days` days.
 *
 * mode "full" is a current server; "old" leaves out what older logs do not have (`surface`,
 * `use`, the hook's sources and silent runs); "quiet" is a log with nothing in the period;
 * "none" is no usage log at all.
 *
 * @param {{ days?: number, now?: number, store?: object, mode?: 'full'|'old'|'quiet'|'none', log?: string }} options
 */
export function mockStats({ days = 7, now = Date.now(), store = null, mode = 'full', log = '/Users/me/Library/Application Support/Troy/troy-usage.db' } = {}) {
  if (mode === 'none') return { exists: false, log, days };
  const since = now - days * DAY;
  const today = Math.floor(now / DAY);
  const series = [];
  for (let age = days; age >= 0; age -= 1) {
    const index = today - age;
    const figures = mode === 'quiet' ? day(index, Infinity) : day(index, age);
    series.push({ date: new Date(index * DAY).toISOString().slice(0, 10), ...figures });
  }
  const total = (field) => series.reduce((sum, item) => sum + item[field], 0);
  const starts = total('server_starts');
  const calls = total('tool_calls');
  const hookRuns = total('hook_runs');
  const hookSilent = total('hook_silent');
  const hookPending = total('hook_pending');
  const hookPrinted = hookRuns - hookSilent;

  const perTool = split(calls, TOOLS.map((tool) => tool[1]));
  const tools = TOOLS.map(([name, , errorRate, resultTokens, argumentTokens, median], index) => {
    const count = perTool[index];
    return {
      name, calls: count, errors: share(count, errorRate),
      result_chars: count * Math.round(resultTokens * 3.7), result_tokens: count * resultTokens,
      argument_tokens: count * argumentTokens, median_micros: median, p95_micros: Math.round(median * 3.1),
    };
  }).filter((tool) => tool.calls > 0).sort((a, b) => (b.calls - a.calls) || a.name.localeCompare(b.name));
  const tool = (name) => tools.find((item) => item.name === name) ?? { calls: 0, errors: 0 };

  const resultTokens = tools.reduce((sum, item) => sum + item.result_tokens, 0);
  const argumentTokens = tools.reduce((sum, item) => sum + item.argument_tokens, 0);
  const tokens = {
    instructions_and_tools: starts * FIXED_PER_START,
    hook: hookPrinted * HOOK_TOKENS_PER_RUN,
    tool_results: resultTokens,
    tool_arguments: argumentTokens,
    fixed_per_server_start: starts > 0 ? FIXED_PER_START : 0,
  };
  tokens.total = tokens.instructions_and_tools + tokens.hook + tokens.tool_results + tokens.tool_arguments;
  const perCall = calls > 0 ? (resultTokens + argumentTokens) / calls : 0;

  const saves = tool('troy_save').calls - tool('troy_save').errors;
  const updates = tool('troy_update').calls - tool('troy_update').errors;
  const claims = share(updates, 0.42);
  const savesWarned = share(saves, 0.06);
  const updatesWarned = share(updates, 0.09);
  const duplicates = share(saves, 0.02);
  const [overlap, waiting, conflict] = split(savesWarned + updatesWarned, [0.55, 0.35, 0.1]);
  const bySource = split(hookRuns, [0.71, 0.17, 0.12]);
  const byClient = split(starts, CLIENTS.map((client) => client[1]));
  const named = (pairs) => Object.fromEntries(pairs.filter(([, count]) => count > 0));

  const shown = hookPrinted * 11 + tool('troy_context').calls * 11 + tool('troy_search').calls * 4;
  const saved = Math.max(0, saves - duplicates);
  const recordsRead = share(tool('troy_read').calls, 1.8);

  // What grew is read from the store itself, as the real command reads it from the database.
  let growth = null;
  let busiest = [];
  if (store) {
    const byKind = {};
    for (const record of store.records) {
      if (record.createdAt >= since) byKind[record.kind] = (byKind[record.kind] ?? 0) + 1;
    }
    growth = {
      records: Object.values(byKind).reduce((sum, count) => sum + count, 0), records_by_kind: byKind,
      links: store.links.filter((link) => link.createdAt >= since).length,
      projects: store.projects.filter((project) => project.createdAt >= since).length,
    };
    const active = store.projects.filter((project) => project.status === 'active')
      .map((project) => ({ project, records: store.records.filter((record) => record.projectId === project.id).length }))
      .filter((item) => item.records > 0).sort((a, b) => b.records - a.records).slice(0, 5);
    const weights = active.map((item) => item.records);
    const callsBy = split(calls, weights);
    const savesBy = split(saves, weights);
    busiest = active.map((item, index) => ({
      id: item.project.id, name: item.project.name, calls: callsBy[index], saves: savesBy[index], tokens: Math.round(callsBy[index] * perCall),
    })).filter((item) => item.calls > 0);
  }

  const stats = {
    exists: true, log, days, since: iso(since), until: iso(now), rows: starts + calls + hookRuns,
    tokens_note: TOKENS_NOTE,
    surface: SURFACE,
    sessions: {
      server_starts: starts, with_tool_call: total('with_tool_call'), running_from_before: starts > 0 && days < LOG_AGE_DAYS ? 1 : 0,
      hook_runs: hookRuns, hook_silent: hookSilent,
      client_processes: share(starts, 0.9), hook_processes: bySource[0], hook_processes_with_tool_call: share(bySource[0], 0.74),
      by_client: named(CLIENTS.map((client, index) => [client[0], byClient[index]])),
      hook_by_state: named([['project', hookPrinted - hookPending], ['pending', hookPending], ['none', hookSilent]]),
      hook_by_source: named([['startup', bySource[0]], ['resume', bySource[1]], ['compact', bySource[2]]]),
    },
    tools,
    protocol_errors: share(calls, 0.004),
    tokens,
    use: { shown, followed_up: share(shown, 0.23), saved, reused: share(saved, 0.61) },
    coordination: {
      claims, refused_claims: tool('troy_update').errors, takeovers: share(claims, 0.03), saves, updates,
      saves_with_advisories: savesWarned, updates_with_advisories: updatesWarned,
      saves_with_similar: share(saves, 0.08), duplicate_saves: duplicates,
      advisories_by_kind: named([['pathOverlap', overlap], ['unfinishedDependency', waiting], ['conflict', conflict]]),
    },
    memory: {
      context_reads: tool('troy_context').calls, context_with_records: share(tool('troy_context').calls, 0.88),
      context_pending: share(tool('troy_context').calls, 0.05),
      searches: tool('troy_search').calls, searches_with_hits: share(tool('troy_search').calls, 0.79),
      searches_without_hits: tool('troy_search').calls - share(tool('troy_search').calls, 0.79),
      records_read: recordsRead, records_read_foreign: share(recordsRead, 0.64),
    },
    projects: { created_on_save: growth?.projects ?? 0, created_with_tool: 0, busiest },
    growth,
    daily: series.map((item) => ({
      date: item.date, server_starts: item.server_starts, tool_calls: item.tool_calls,
      tokens: Math.round(item.server_starts * FIXED_PER_START + (item.hook_runs - item.hook_silent) * HOOK_TOKENS_PER_RUN + item.tool_calls * perCall),
    })),
  };
  if (mode === 'old') {
    // A log written before these were counted, read by a server that does not know them.
    delete stats.surface;
    delete stats.use;
    delete stats.sessions.hook_silent;
    delete stats.sessions.hook_by_source;
  }
  return stats;
}
