// The Insights page reads GET /api/stats through usage.js. An older usage log lacks the
// newer parts, so every reader has to answer "not known" instead of failing or showing zero.

import test from 'node:test';
import assert from 'node:assert/strict';
import {
  coordinationFigures, dailySeries, duration, growthFigures, hasUsage, hookFigures, measuredPerStart, niceCeiling, percent, ratio,
  sessionFigures, surfaceFigures, tokenParts, toolRows, useFigures,
} from '../assets/js/usage.js';
import { mockStats } from '../dev/mock-stats.mjs';
import { buildStore } from '../dev/mock-server.mjs';

const NOW = Date.UTC(2026, 11, 2, 12, 0, 0);

test('ratios, percentages, durations and chart tops', () => {
  assert.equal(ratio(1, 4), 0.25);
  assert.equal(ratio(5, 4), 1, 'never more than all');
  assert.equal(ratio(1, 0), null);
  assert.equal(ratio(null, 4), null);
  assert.equal(percent(0.25), '25%');
  assert.equal(percent(0), '0%');
  assert.equal(percent(0.001), '<1%', 'something that happened never reads 0%');
  assert.equal(percent(0.999), '>99%', 'something left out never reads 100%');
  assert.equal(percent(1), '100%');
  assert.equal(percent(null), '');
  assert.equal(duration(900), '0.9 ms');
  assert.equal(duration(42_000), '42 ms');
  assert.equal(duration(1_300_000), '1.3 s');
  assert.equal(duration(undefined), '');
  assert.deepEqual([0, 1, 3, 47, 50, 51, 999].map(niceCeiling), [1, 1, 5, 50, 50, 100, 1000]);
});

test('a current log: every figure is there and adds up', () => {
  const stats = mockStats({ days: 30, now: NOW, store: buildStore({ large: true }) });
  assert.ok(hasUsage(stats));
  const surface = surfaceFigures(stats);
  assert.equal(surface.every.tokens, stats.surface.instructions.tokens + stats.surface.always_loaded.tokens);
  assert.equal(surface.everything.chars, stats.surface.instructions.chars + stats.surface.all_tools.chars);
  assert.deepEqual(surface.alwaysLoaded.tools, stats.surface.always_loaded.tools);
  const hook = hookFigures(stats);
  assert.equal(hook.silent, stats.sessions.hook_silent);
  assert.equal(hook.printed, stats.sessions.hook_runs - stats.sessions.hook_silent);
  assert.equal(hook.perRun, Math.round(stats.tokens.hook / hook.printed));
  assert.deepEqual(hook.sources.map((item) => item.name), ['startup', 'resume', 'compact']);
  const { rows, total } = toolRows(stats);
  assert.deepEqual(rows.map((row) => row.calls), [...rows.map((row) => row.calls)].sort((a, b) => b - a), 'most called first');
  assert.equal(total.calls, stats.tools.reduce((sum, tool) => sum + tool.calls, 0));
  const use = useFigures(stats);
  assert.deepEqual([use.followedUp.part, use.followedUp.of], [stats.use.followed_up, stats.use.shown]);
  assert.deepEqual([use.reused.part, use.reused.of], [stats.use.reused, stats.use.saved]);
  const parts = tokenParts(stats);
  assert.equal(parts.total, stats.tokens.total);
  assert.ok(Math.abs(parts.parts.reduce((sum, part) => sum + part.ratio, 0) - 1) < 1e-9);
  const sessions = sessionFigures(stats);
  assert.equal(sessions.clients.reduce((sum, client) => sum + client.count, 0), stats.sessions.server_starts);
  assert.equal(coordinationFigures(stats).warned, stats.coordination.saves_with_advisories + stats.coordination.updates_with_advisories);
  assert.ok(growthFigures(stats).kinds.every((item) => item.count > 0));
  assert.equal(dailySeries(stats).days.length, stats.daily.length);
});

test('an older log: what it lacks is not known, never zero', () => {
  const stats = mockStats({ days: 7, now: NOW, mode: 'old' });
  assert.equal(surfaceFigures(stats), null);
  assert.equal(measuredPerStart(stats), stats.tokens.fixed_per_server_start);
  assert.deepEqual(useFigures(stats), { followedUp: null, reused: null });
  const hook = hookFigures(stats);
  assert.equal(hook.silent, stats.sessions.hook_by_state.none ?? 0, 'silent runs come from the older count by state');
  assert.deepEqual(hook.sources, []);
  // A log with neither count says nothing about silent runs.
  assert.equal(hookFigures({ sessions: { hook_runs: 3 }, tokens: { hook: 300 } }).silent, null);
  assert.equal(hookFigures({ sessions: { hook_runs: 3 }, tokens: { hook: 300 } }).perRun, 100);
  assert.equal(growthFigures({ growth: null }), null);
});

test('no log, an empty period, and nonsense do not break the readers', () => {
  assert.equal(hasUsage({ exists: false }), false);
  assert.equal(hasUsage(mockStats({ days: 7, now: NOW, mode: 'quiet' })), false);
  for (const value of [null, undefined, {}, { tools: 'x', daily: {}, sessions: [], use: 4, tokens: 'no' }]) {
    assert.equal(surfaceFigures(value), null);
    assert.deepEqual(toolRows(value).rows, []);
    assert.deepEqual(dailySeries(value).days, []);
    assert.equal(hookFigures(value).runs, 0);
    assert.equal(sessionFigures(value).starts, 0);
    assert.deepEqual(useFigures(value), { followedUp: null, reused: null });
  }
  assert.deepEqual(useFigures({ use: { shown: 10, followed_up: 12, saved: 0, reused: 0 } }).followedUp, { part: 10, of: 10, ratio: 1 },
    'more followed up than shown is cut to all of them');
  assert.equal(useFigures({ use: { shown: 0, followed_up: 0, saved: 0, reused: 0 } }).reused.ratio, null);
});
