// Reading the usage numbers of GET /api/stats for the Insights page. Pure: no DOM, no fetch.
//
// The object grows from version to version, and an older usage log lacks the newer parts.
// Every reader here answers null for what is not there, instead of failing or passing a
// missing number off as zero: the page then shows what is known and leaves out the rest.

const number = (value) => (typeof value === 'number' && Number.isFinite(value) ? value : null);
const whole = (value) => number(value) ?? 0;
const named = (object) => (object && typeof object === 'object' && !Array.isArray(object)
  ? Object.entries(object).map(([name, count]) => ({ name, count: whole(count) })).filter((item) => item.count > 0)
  : []);
const sized = (part) => {
  const chars = number(part?.chars);
  const tokens = number(part?.tokens);
  return chars == null || tokens == null ? null : { chars, tokens };
};

/** `part` out of `total` as a number from 0 to 1; null when the total is nothing or not known. */
export function ratio(part, total) {
  const a = number(part);
  const b = number(total);
  if (a == null || b == null || b <= 0) return null;
  return Math.max(0, Math.min(1, a / b));
}

/** A ratio as a whole percentage. Something that happened never reads 0%, something left out never 100%. */
export function percent(value) {
  if (value == null) return '';
  if (value > 0 && value < 0.005) return '<1%';
  if (value < 1 && value > 0.995) return '>99%';
  return `${Math.round(value * 100)}%`;
}

/** Microseconds as a short duration: "0.9 ms", "4.2 ms", "38 ms", "1.3 s". */
export function duration(micros) {
  const value = number(micros);
  if (value == null) return '';
  const ms = value / 1000;
  if (ms < 10) return `${Math.round(ms * 10) / 10} ms`;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${Math.round(ms / 100) / 10} s`;
}

/** True when the log exists and has something in the period. */
export function hasUsage(stats) {
  return stats?.exists === true && whole(stats.rows) > 0;
}

/**
 * What this build adds to a session, from `surface`: the instructions, the tool definitions
 * a client loads up front, and all of them for a client that loads every definition.
 * `every` is what any session carries (instructions plus the definitions loaded up front),
 * `everything` what a client that loads all definitions carries. null when the server does
 * not say.
 */
export function surfaceFigures(stats) {
  const surface = stats?.surface;
  const instructions = sized(surface?.instructions);
  const alwaysLoaded = sized(surface?.always_loaded);
  const allTools = sized(surface?.all_tools);
  if (!instructions || !alwaysLoaded) return null;
  const tools = Array.isArray(surface.always_loaded.tools) ? surface.always_loaded.tools.filter((name) => typeof name === 'string') : [];
  return {
    instructions,
    alwaysLoaded: { ...alwaysLoaded, tools },
    allTools: allTools ? { ...allTools, tools: number(surface.all_tools.tools) } : null,
    every: { chars: instructions.chars + alwaysLoaded.chars, tokens: instructions.tokens + alwaysLoaded.tokens },
    everything: allTools ? { chars: instructions.chars + allTools.chars, tokens: instructions.tokens + allTools.tokens } : null,
  };
}

/** What the log measured per server start for instructions and definitions, when it did. */
export function measuredPerStart(stats) {
  const value = number(stats?.tokens?.fixed_per_server_start);
  return value != null && value > 0 ? value : null;
}

/**
 * The session-start hook in the period. `silent` is how many runs printed nothing (null when
 * neither the newer count nor the older by-state count is there), `printed` the rest, and
 * `perRun` the tokens of one run that printed something.
 */
export function hookFigures(stats) {
  const sessions = stats?.sessions ?? {};
  const runs = whole(sessions.hook_runs);
  const states = named(sessions.hook_by_state);
  const silent = number(sessions.hook_silent) ?? (states.length > 0 ? (states.find((item) => item.name === 'none')?.count ?? 0) : null);
  const printed = silent == null ? null : Math.max(0, runs - silent);
  const tokens = number(stats?.tokens?.hook);
  const basis = printed ?? runs;
  return {
    runs, silent, printed, tokens,
    perRun: tokens != null && basis > 0 ? Math.round(tokens / basis) : null,
    sources: named(sessions.hook_by_source),
    states,
  };
}

/** The tools as rows, most called first, with their sums. */
export function toolRows(stats) {
  const rows = (Array.isArray(stats?.tools) ? stats.tools : []).filter((tool) => tool && typeof tool.name === 'string').map((tool) => ({
    name: tool.name, calls: whole(tool.calls), errors: whole(tool.errors),
    resultTokens: whole(tool.result_tokens), argumentTokens: whole(tool.argument_tokens),
    medianMicros: number(tool.median_micros), p95Micros: number(tool.p95_micros),
  })).sort((a, b) => (b.calls - a.calls) || a.name.localeCompare(b.name));
  const total = rows.reduce((sum, row) => ({
    calls: sum.calls + row.calls, errors: sum.errors + row.errors,
    resultTokens: sum.resultTokens + row.resultTokens, argumentTokens: sum.argumentTokens + row.argumentTokens,
  }), { calls: 0, errors: 0, resultTokens: 0, argumentTokens: 0 });
  return { rows, total, protocolErrors: whole(stats?.protocol_errors) };
}

/**
 * The two measures of whether Troy is used: of the records shown to agents, how many the same
 * session followed up; of the records saved, how many a later session used again. Each is
 * `{ part, of, ratio }`, or null when the log does not count it.
 */
export function useFigures(stats) {
  const use = stats?.use;
  const pair = (part, of) => {
    const a = number(part);
    const b = number(of);
    return a == null || b == null ? null : { part: Math.min(a, b), of: b, ratio: ratio(Math.min(a, b), b) };
  };
  return { followedUp: pair(use?.followed_up, use?.shown), reused: pair(use?.reused, use?.saved) };
}

/** Sessions in the period: how many, by which client, and how many made a tool call. */
export function sessionFigures(stats) {
  const sessions = stats?.sessions ?? {};
  const starts = whole(sessions.server_starts);
  const withCall = number(sessions.with_tool_call);
  const clients = named(sessions.by_client).sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name))
    .map((item) => ({ ...item, ratio: ratio(item.count, starts) }));
  return { starts, withCall, withCallRatio: ratio(withCall, starts), clients, runningBefore: whole(sessions.running_from_before) };
}

/** Claims, refusals, takeovers and warnings in the period. */
export function coordinationFigures(stats) {
  const c = stats?.coordination ?? {};
  return {
    claims: whole(c.claims), refused: whole(c.refused_claims), takeovers: whole(c.takeovers),
    saves: whole(c.saves), updates: whole(c.updates),
    warned: whole(c.saves_with_advisories) + whole(c.updates_with_advisories),
    kinds: named(c.advisories_by_kind).sort((a, b) => (b.count - a.count) || a.name.localeCompare(b.name)),
    similar: whole(c.saves_with_similar), duplicates: whole(c.duplicate_saves),
  };
}

/** What was created in the period, read from the database. null when it could not be read. */
export function growthFigures(stats, kinds = ['task', 'decision', 'note', 'result', 'prompt']) {
  const growth = stats?.growth;
  if (!growth || typeof growth !== 'object') return null;
  const byKind = growth.records_by_kind ?? {};
  return {
    records: whole(growth.records), links: whole(growth.links), projects: whole(growth.projects),
    kinds: kinds.map((kind) => ({ kind, count: whole(byKind[kind]) })).filter((item) => item.count > 0),
  };
}

/** The tokens of the period by where they came from, largest question first: what is fixed, then what was asked for. */
export function tokenParts(stats) {
  const tokens = stats?.tokens;
  if (!tokens || typeof tokens !== 'object') return null;
  const parts = [
    ['fixed', whole(tokens.instructions_and_tools)],
    ['hook', whole(tokens.hook)],
    ['results', whole(tokens.tool_results)],
    ['arguments', whole(tokens.tool_arguments)],
  ];
  const sum = parts.reduce((all, [, value]) => all + value, 0);
  const total = number(tokens.total) ?? sum;
  return { total, parts: parts.map(([key, value]) => ({ key, tokens: value, ratio: ratio(value, sum) ?? 0 })) };
}

/** The days of the period, oldest first, for the chart of tool calls. */
export function dailySeries(stats) {
  const days = (Array.isArray(stats?.daily) ? stats.daily : []).filter((item) => item && typeof item.date === 'string').map((item) => ({
    date: item.date, calls: whole(item.tool_calls), starts: whole(item.server_starts), tokens: whole(item.tokens),
  }));
  return { days, max: days.reduce((most, item) => Math.max(most, item.calls), 0) };
}

/**
 * A round number at or above `value` for the top of a chart: 1, 2, 5 times a power of ten,
 * so the axis reads "50" and not "47".
 */
export function niceCeiling(value) {
  if (!(value > 0)) return 1;
  const power = 10 ** Math.floor(Math.log10(value));
  for (const step of [1, 2, 5, 10]) {
    if (step * power >= value) return step * power;
  }
  return 10 * power;
}
