import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

import { FIXTURES, FIXTURE_NOW, WRITTEN, fixtureByName, fixtureJson } from '../../dev/graph-fixtures.mjs';
import { fixture } from './helpers.mjs';

const KINDS = ['task', 'decision', 'note', 'result', 'prompt'];
const STATUSES = ['open', 'doing', 'done', 'dropped'];
const RELATIONS = ['part_of', 'depends_on', 'derived_from', 'supersedes', 'relates_to', 'conflicts_with'];
const DAY = 24 * 3600 * 1000;

test('every fixture has the shapes of the HTTP API', () => {
  for (const name of Object.keys(FIXTURES)) {
    const f = fixture(name);
    assert.equal(f.now, FIXTURE_NOW);
    assert.equal(typeof f.truncated, 'boolean');
    const ids = new Set();
    for (const r of f.records) {
      const where = `${name} #${r.id}`;
      assert.deepEqual(
        Object.keys(r).sort(),
        ['assignee', 'claimedAt', 'createdAt', 'headline', 'holder', 'id', 'isSuperseded', 'kind', 'linkCount', 'paths', 'preview', 'projectId', 'source', 'stale', 'status', 'tags', 'title', 'updatedAt'],
        where,
      );
      assert.ok(Number.isInteger(r.id) && r.id > 0 && !ids.has(r.id), where);
      ids.add(r.id);
      assert.ok(KINDS.includes(r.kind) && STATUSES.includes(r.status), where);
      assert.ok(r.title.trim() === r.title && r.title.length > 0 && r.headline.length > 0, where);
      assert.ok(Array.isArray(r.tags) && Array.isArray(r.paths), where);
      assert.ok(Number.isInteger(r.createdAt) && Number.isInteger(r.updatedAt) && r.updatedAt >= r.createdAt && r.updatedAt <= f.now, where);
      // A claim exists exactly while the record is in progress.
      if (r.status === 'doing') {
        assert.ok(typeof r.assignee === 'string' && r.assignee && Number.isInteger(r.claimedAt) && r.claimedAt <= f.now, where);
        assert.equal(r.stale, f.now - r.claimedAt > DAY, where);
        assert.ok(['live', 'ended', 'unknown'].includes(r.holder), where);
      } else {
        assert.deepEqual([r.assignee, r.claimedAt, r.stale, r.holder], [null, null, false, null], where);
      }
    }
    const pairs = new Set();
    const replaced = new Set();
    const counts = new Map();
    for (const l of f.links) {
      const where = `${name} link ${l.id}`;
      assert.deepEqual(Object.keys(l).sort(), ['createdAt', 'createdBy', 'id', 'note', 'relation', 'sourceId', 'targetId'], where);
      assert.ok(RELATIONS.includes(l.relation), where);
      assert.ok(ids.has(l.sourceId) && ids.has(l.targetId) && l.sourceId !== l.targetId, where);
      if (l.relation === 'relates_to' || l.relation === 'conflicts_with') assert.ok(l.sourceId < l.targetId, `${where}: a symmetric link is stored with the smaller id as its source`);
      const pair = `${l.relation}:${Math.min(l.sourceId, l.targetId)}:${Math.max(l.sourceId, l.targetId)}`;
      assert.ok(!pairs.has(pair), `${where}: one link per pair and relation`);
      pairs.add(pair);
      if (l.relation === 'supersedes') replaced.add(l.targetId);
      counts.set(l.sourceId, (counts.get(l.sourceId) ?? 0) + 1);
      counts.set(l.targetId, (counts.get(l.targetId) ?? 0) + 1);
    }
    for (const r of f.records) {
      if (!f.truncated) {
        assert.equal(r.isSuperseded, replaced.has(r.id), `${name} #${r.id} isSuperseded`);
        assert.equal(r.linkCount, counts.get(r.id) ?? 0, `${name} #${r.id} linkCount`);
      } else {
        assert.ok(r.linkCount >= (counts.get(r.id) ?? 0), `${name} #${r.id}: links outside the cut still count`);
      }
    }
  }
});

test('no directed relation forms a loop, alone or together with the others', () => {
  for (const name of Object.keys(FIXTURES)) {
    const f = fixture(name);
    for (const relations of [['part_of'], ['depends_on'], ['derived_from'], ['supersedes'], ['depends_on', 'derived_from', 'supersedes']]) {
      const out = new Map();
      for (const l of f.links) {
        if (!relations.includes(l.relation)) continue;
        if (!out.has(l.sourceId)) out.set(l.sourceId, []);
        out.get(l.sourceId).push(l.targetId);
      }
      const state = new Map();
      for (const start of out.keys()) {
        if (state.get(start)) continue;
        const stack = [[start, 0]];
        state.set(start, 1);
        while (stack.length) {
          const frame = stack[stack.length - 1];
          const next = out.get(frame[0]) ?? [];
          if (frame[1] < next.length) {
            const to = next[frame[1]++];
            assert.notEqual(state.get(to), 1, `${name}: ${relations.join('+')} loops through #${to}`);
            if (!state.get(to)) {
              state.set(to, 1);
              stack.push([to, 0]);
            }
          } else {
            state.set(frame[0], 2);
            stack.pop();
          }
        }
      }
    }
  }
});

test('the demo project is the one from DemoData.swift, record for record', () => {
  for (const [name, title1, title10] of [
    ['demo-en', 'Ship offline mode', 'Resolve edits made offline on two devices'],
    ['demo-ko', '오프라인 모드 출시', '두 기기에서 오프라인으로 고친 내용 병합'],
  ]) {
    const f = fixture(name);
    assert.equal(f.records.length, 19);
    assert.equal(f.links.length, 21);
    assert.equal(f.records[0].title, title1);
    assert.equal(f.records[9].title, title10);
    assert.deepEqual(f.records.map((r) => r.kind[0]).join(''), 'tnddttddntttrttnptt');
    assert.deepEqual(f.records.filter((r) => r.status !== 'open').map((r) => [r.id, r.status]), [[5, 'done'], [6, 'doing'], [10, 'doing'], [18, 'dropped'], [19, 'done']]);
    assert.deepEqual(f.records.filter((r) => r.status === 'doing').map((r) => r.assignee), ['claude-code/a3f', 'codex/7c1']);
    assert.deepEqual(f.records.filter((r) => r.status === 'doing').map((r) => r.holder), ['live', 'live'], 'both sessions are running, so the two collide');
    assert.deepEqual(f.records.filter((r) => r.isSuperseded).map((r) => r.id), [3]);
    const say = (l) => `${l.sourceId} ${l.relation} ${l.targetId}`;
    assert.deepEqual(f.links.map(say), [
      '4 derived_from 2', '4 supersedes 3', '5 part_of 1', '4 relates_to 5', '6 part_of 1', '6 depends_on 5', '7 conflicts_with 8',
      '7 relates_to 9', '10 part_of 1', '10 depends_on 6', '10 derived_from 8', '9 relates_to 10', '11 part_of 1', '11 depends_on 6',
      '12 part_of 1', '13 derived_from 6', '15 part_of 14', '15 depends_on 5', '15 relates_to 16', '10 relates_to 17', '6 relates_to 18',
    ]);
    assert.deepEqual(f.records[5].paths, ['App/Sync']);
    assert.deepEqual(f.records[9].paths, ['App/Sync/ConflictResolver.swift']);
  }
});

test('the generated projects have the sizes they are meant to have', () => {
  const size = (name) => [fixture(name).records.length, fixture(name).links.length];
  const sparse = fixture('sparse');
  assert.equal(sparse.records.length, 200);
  assert.ok(sparse.links.length < 40, 'few links');
  const settled = sparse.records.filter((r) => (r.kind === 'result' || r.kind === 'note') && (r.status === 'done' || r.kind === 'note')).length;
  assert.ok(settled > 120, 'mostly finished results and notes');
  const [records, links] = size('dense');
  assert.ok(records >= 480 && records <= 580, `dense has ${records} records`);
  assert.ok(links >= 760 && links <= 860, `dense has ${links} links`);
  assert.deepEqual(size('dense-ko'), size('dense'), 'the Korean twin has the same structure');
  const dense = fixture('dense');
  assert.ok(dense.records.filter((r) => r.status === 'doing').length >= 4, 'several agents at work');
  assert.ok(dense.records.some((r) => r.stale), 'one stale claim');
  const holders = (f) => f.records.filter((r) => r.status === 'doing').map((r) => r.holder);
  for (const holder of ['live', 'ended', 'unknown']) assert.ok(holders(dense).includes(holder), `dense has a claim whose holder is ${holder}`);
  assert.deepEqual(holders(fixture('dense-ko')), holders(dense));
  assert.ok(dense.records.filter((r) => r.stale).every((r) => r.holder !== 'ended'), 'the stale claim is one nobody can check');
  assert.deepEqual(holders(sparse), ['unknown']);
  assert.ok(dense.links.filter((l) => l.relation === 'conflicts_with').length >= 3);
  const huge = fixture('huge');
  assert.equal(huge.records.length, 2000);
  assert.equal(huge.truncated, true);
  assert.ok(huge.links.length > 2500);
  assert.deepEqual(size('empty'), [0, 0]);
  assert.equal(fixture('no-links').links.length, 0);
});

test('a fixture is the same every time it is generated', () => {
  for (const name of ['demo-ko', 'sparse', 'dense']) assert.deepEqual(fixtureByName(name), fixtureByName(name), name);
});

test('the JSON files in dev/fixtures are what the generator writes', () => {
  for (const name of WRITTEN) {
    const path = fileURLToPath(new URL(`../../dev/fixtures/graph-${name}.json`, import.meta.url));
    const text = readFileSync(path, 'utf8');
    assert.equal(text, fixtureJson(fixtureByName(name)), `${name}: run "node internal/web/dev/graph-fixtures.mjs --write"`);
    assert.deepEqual(JSON.parse(text), JSON.parse(JSON.stringify(fixtureByName(name))));
  }
});
