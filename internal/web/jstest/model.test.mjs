import test from 'node:test';
import assert from 'node:assert/strict';
import {
  blockedIds, displayState, groupLinks, linkGroupKey, linkRequest, historyEntries, waitingOn, collisionsOf,
  overviewIndex, recordMarkdown, isFinished, LINK_GROUPS, titleParts, holderOf, hasEnded, isLive, byHolder, packColumns,
} from '../assets/js/model.js';

function record(id, fields = {}) {
  return {
    id, projectId: 1, kind: 'task', status: 'open', title: `Record ${id}`, headline: `Record ${id}`, preview: '', tags: [],
    paths: [], source: 'app', assignee: null, claimedAt: null, stale: false, isSuperseded: false, linkCount: 0,
    createdAt: 1, updatedAt: 1, ...fields,
  };
}

function link(id, sourceId, relation, targetId, note = '') {
  return { id, sourceId, targetId, relation, note, createdBy: 'app', createdAt: 1 };
}

test('open tasks are ready or blocked once the links are known', () => {
  const records = [
    record(1), record(2, { status: 'done' }), record(3), record(4, { status: 'doing', assignee: 'codex/7c1' }),
    record(5), record(6, { kind: 'decision' }), record(7, { isSuperseded: true }), record(8, { status: 'dropped' }), record(9),
  ];
  const links = [
    link(1, 1, 'depends_on', 2), // waits on finished work: ready
    link(2, 3, 'depends_on', 4), // waits on work in progress: blocked
    link(3, 4, 'depends_on', 5), // in progress and waiting: still shown as in progress
    link(4, 6, 'depends_on', 5), // a decision is never ready or blocked
    link(5, 9, 'depends_on', 8), // waits on dropped work: ready
    link(6, 5, 'depends_on', 99), // the other end is not in the snapshot
    link(7, 1, 'relates_to', 3),
  ];
  const blocked = blockedIds(records, links);
  assert.deepEqual([...blocked].sort(), [3, 4]);
  const states = Object.fromEntries(records.map((item) => [item.id, displayState(item, blocked)]));
  assert.deepEqual(states, { 1: 'ready', 2: 'done', 3: 'blocked', 4: 'doing', 5: 'ready', 6: 'open', 7: 'open', 8: 'dropped', 9: 'ready' });
  // Without link knowledge an open task is just open.
  assert.equal(displayState(records[0]), 'open');
  assert.equal(displayState(records[3]), 'doing');
  assert.equal(isFinished('done') && isFinished('dropped') && !isFinished('doing') && !isFinished('open'), true);
});

test('links are grouped by what they mean from this record', () => {
  const other = record(2);
  const linked = (id, relation, isOutgoing) => ({ link: link(id, 1, relation, 2), other, isOutgoing, phrase: '' });
  const all = [
    linked(1, 'relates_to', true), linked(2, 'supersedes', false), linked(3, 'depends_on', false), linked(4, 'part_of', true),
    linked(5, 'depends_on', true), linked(6, 'conflicts_with', false), linked(7, 'derived_from', true), linked(8, 'part_of', false),
    linked(9, 'derived_from', false), linked(10, 'supersedes', true), linked(11, 'depends_on', true),
  ];
  const groups = groupLinks(all);
  assert.deepEqual(groups.map((group) => group.key),
    ['conflicts', 'needs', 'unblocks', 'partOf', 'contains', 'cameFrom', 'ledTo', 'replaces', 'replacedBy', 'related']);
  assert.deepEqual(groups.find((group) => group.key === 'needs').items.map((item) => item.link.id), [5, 11]);
  assert.equal(groups.find((group) => group.key === 'needs').side, 'before');
  assert.equal(groups.find((group) => group.key === 'unblocks').side, 'after');
  assert.equal(linkGroupKey(linked(1, 'conflicts_with', true)), 'conflicts');
  assert.equal(linkGroupKey(linked(1, 'conflicts_with', false)), 'conflicts');
  assert.deepEqual(groupLinks([]), []);
  assert.deepEqual(groupLinks(undefined), []);
});

test('a link is requested in the direction its phrase reads', () => {
  assert.deepEqual(linkRequest('needs', 10, 20), { from: 10, to: 20, relation: 'depends_on' });
  assert.deepEqual(linkRequest('unblocks', 10, 20), { from: 20, to: 10, relation: 'depends_on' });
  assert.deepEqual(linkRequest('partOf', 10, 20), { from: 10, to: 20, relation: 'part_of' });
  assert.deepEqual(linkRequest('contains', 10, 20), { from: 20, to: 10, relation: 'part_of' });
  assert.deepEqual(linkRequest('cameFrom', 10, 20), { from: 10, to: 20, relation: 'derived_from' });
  assert.deepEqual(linkRequest('ledTo', 10, 20), { from: 20, to: 10, relation: 'derived_from' });
  assert.deepEqual(linkRequest('replaces', 10, 20), { from: 10, to: 20, relation: 'supersedes' });
  assert.deepEqual(linkRequest('replacedBy', 10, 20), { from: 20, to: 10, relation: 'supersedes' });
  assert.deepEqual(linkRequest('related', 10, 20), { from: 10, to: 20, relation: 'relates_to' });
  assert.deepEqual(linkRequest('conflicts', 10, 20), { from: 10, to: 20, relation: 'conflicts_with' });
  assert.equal(linkRequest('nonsense', 1, 2), null);
  // Every group can be requested, and every request round-trips to its group.
  for (const group of LINK_GROUPS) {
    const request = linkRequest(group.key, 1, 2);
    const seen = { link: { relation: request.relation }, isOutgoing: request.from === 1 };
    assert.equal(linkGroupKey(seen), group.key);
  }
});

test('history: each version holds what a change replaced', () => {
  const current = { title: 'Sync engine v3', body: 'third body', kind: 'task', status: 'done', tags: ['sync', 'v2'], paths: ['App/Sync'], projectId: 2 };
  const versions = [
    // Newest first, as the server sends them.
    { id: 5, recordId: 1, rev: 5, actor: 'app', changedAt: 500, projectId: 1 },
    { id: 4, recordId: 1, rev: 4, actor: 'codex/7c1', changedAt: 400, status: 'doing', body: 'second body!', assignee: 'codex/7c1' },
    { id: 3, recordId: 1, rev: 3, actor: 'codex/7c1', changedAt: 300, assignee: 'claude-code/a3f' },
    { id: 2, recordId: 1, rev: 2, actor: 'claude-code/a3f', changedAt: 200, title: 'Sync engine v2', status: 'open', tags: ['sync'] },
    { id: 1, recordId: 1, rev: 1, actor: 'claude-code/a3f', changedAt: 100, title: 'Sync engine', body: 'first' },
  ];
  const entries = historyEntries(versions, current);
  assert.deepEqual(entries.map((entry) => entry.id), [5, 4, 3, 2, 1]);
  assert.deepEqual(entries[0].changes, [{ field: 'project', old: 1, new: 2 }]);
  assert.deepEqual(entries[1].changes, [
    { field: 'status', old: 'doing', new: 'done' },
    { field: 'body', previous: 'second body!', delta: -2 },
  ], 'a release is told by the status change alone');
  assert.deepEqual(entries[2].changes, [{ field: 'holder', previous: 'claude-code/a3f' }], 'a takeover has no other trace');
  assert.deepEqual(entries[3].changes, [
    { field: 'title', old: 'Sync engine v2', new: 'Sync engine v3' },
    { field: 'status', old: 'open', new: 'doing' },
    { field: 'tags', added: ['v2'], removed: [] },
  ]);
  assert.deepEqual(entries[4].changes, [
    { field: 'title', old: 'Sync engine', new: 'Sync engine v2' },
    { field: 'body', previous: 'first', delta: 7 },
  ]);
  assert.equal(entries[1].actor, 'codex/7c1');
  assert.equal(entries[1].changedAt, 400);

  // The order of the input does not matter, and a version that changed nothing visible is left out.
  const shuffled = historyEntries([versions[3], versions[0], versions[4], versions[2], versions[1]], current);
  assert.deepEqual(shuffled.map((entry) => entry.id), [5, 4, 3, 2, 1]);
  assert.deepEqual(historyEntries([{ id: 9, recordId: 1, rev: 1, actor: 'app', changedAt: 1, title: 'Same' }], { ...current, title: 'Same' }), []);
  assert.deepEqual(historyEntries([], current), []);
  assert.deepEqual(historyEntries(undefined, current), []);
  // A list that only changed its order still counts as a change, with nothing added or removed.
  assert.deepEqual(
    historyEntries([{ id: 1, recordId: 1, rev: 1, actor: 'app', changedAt: 1, tags: ['v2', 'sync'] }], current)[0].changes,
    [{ field: 'tags', added: [], removed: [] }]);
});

test('overview helpers', () => {
  const a = record(6, { status: 'doing', assignee: 'claude-code/a3f', paths: ['App/Sync'] });
  const b = record(10, { status: 'doing', assignee: 'codex/7c1', paths: ['App/Sync/ConflictResolver.swift'] });
  const queue = record(11);
  const parent = record(1);
  const overview = {
    doing: [a, b], ready: [record(12)],
    blocked: [{ record: b, waitingOn: [a] }, { record: queue, waitingOn: [a] }],
    collisions: [
      { first: a, second: b, kind: 'pathOverlap', detail: 'App/Sync/ConflictResolver.swift' },
      { first: record(7, { kind: 'decision' }), second: record(8, { kind: 'decision' }), kind: 'conflict', detail: 'pick one' },
    ],
    decisions: [record(4, { kind: 'decision' })], recent: [record(13, { kind: 'result' })],
    parents: { 6: [1], 10: [1] }, parentRecords: [parent],
  };
  assert.deepEqual(waitingOn(overview, 10).map((item) => item.id), [6]);
  assert.deepEqual(waitingOn(overview, 6), []);
  assert.deepEqual(waitingOn(null, 6), []);
  const collisions = collisionsOf(overview, 6);
  assert.equal(collisions.length, 1);
  assert.equal(collisions[0].other.id, 10);
  assert.equal(collisionsOf(overview, 8)[0].other.id, 7);
  assert.deepEqual(collisionsOf(overview, 12), []);
  const index = overviewIndex(overview);
  assert.deepEqual([...index.keys()].sort((x, y) => x - y), [1, 4, 6, 7, 8, 10, 11, 12, 13]);
  assert.equal(index.get(1), parent);
  assert.equal(overviewIndex(null).size, 0);
  // A server that does not send parentRecords still works; the parent is simply not known by name.
  assert.equal(overviewIndex({ ...overview, parentRecords: undefined }).has(1), false);
});

test('a record as Markdown', () => {
  const detail = {
    record: { ...record(6, { title: 'Local-first sync engine', status: 'doing', assignee: 'claude-code/a3f', tags: ['sync'], paths: ['App/Sync'] }), body: 'Every device writes first.', rev: 3 },
    project: { id: 1, name: 'Mango Notes' },
    links: [
      { link: link(1, 6, 'depends_on', 5), other: record(5, { title: 'Pick the local database' }), isOutgoing: true, phrase: 'depends on' },
      { link: link(2, 11, 'depends_on', 6, 'needs the change log'), other: record(11, { title: 'Queue writes while offline' }), isOutgoing: false, phrase: 'blocks' },
    ],
    advisories: [],
  };
  assert.equal(recordMarkdown(detail), [
    '# Local-first sync engine',
    '',
    '#6, task, doing by claude-code/a3f, tags: sync',
    '',
    'Every device writes first.',
    '',
    'Paths:',
    '- `App/Sync`',
    '',
    'Links:',
    '- depends on #5 Pick the local database',
    '- blocks #11 Queue writes while offline (needs the change log)',
  ].join('\n'));
  const bare = { record: { ...record(2, { kind: 'note' }), body: '', rev: 1 }, links: [], advisories: [] };
  assert.equal(recordMarkdown(bare), '# Record 2\n\n#2, note, open');
});

test('a title is its core and the rest', async () => {
  const { headline } = await import('../dev/headline.mjs');
  const parts = (title) => titleParts({ title, headline: headline(title) });
  assert.deepEqual(parts('Ship offline mode'), { head: 'Ship offline mode', tail: '', rest: '', clause: false });
  assert.deepEqual(parts('Oversell guard: refuse the order when stock is zero at payment time and offer an alert'), {
    head: 'Oversell guard', tail: ': refuse the order when stock is zero at payment time and offer an alert',
    rest: 'refuse the order when stock is zero at payment time and offer an alert', clause: true,
  });
  assert.deepEqual(parts('Rewrite the cart total reducer (removes client-side tax and shipping math)'), {
    head: 'Rewrite the cart total reducer', tail: ' (removes client-side tax and shipping math)',
    rest: '(removes client-side tax and shipping math)', clause: true,
  });
  assert.deepEqual(parts('재고 동기화 워커: 창고 변경 피드를 30초마다 읽어 SKU별 재고 수량 갱신'), {
    head: '재고 동기화 워커', tail: ': 창고 변경 피드를 30초마다 읽어 SKU별 재고 수량 갱신', rest: '창고 변경 피드를 30초마다 읽어 SKU별 재고 수량 갱신', clause: true,
  });
  // Cut at a word: the parts are one phrase, so lists show the title whole.
  assert.deepEqual(parts('Investigate why the product search latency doubles when facets exceed twenty'), {
    head: 'Investigate why the product search latency', tail: ' doubles when facets exceed twenty',
    rest: 'doubles when facets exceed twenty', clause: false,
  });
  // Head and tail always give the title back.
  for (const title of ['Use integer minor units for money. Floats drift when totals are summed across currencies',
    'Move session storage to Redis - the in-memory map loses every login on deploy', '  spaced   out   title  ', 'x'.repeat(80)]) {
    const split = parts(title);
    assert.equal(split.head + split.tail, title.split(/\s+/).filter(Boolean).join(' '));
  }
  // A server with another headline rule, or none: the title is shown whole.
  assert.deepEqual(titleParts({ title: 'Some long title here', headline: 'Different\u2026' }), { head: 'Some long title here', tail: '', rest: '', clause: false });
  assert.deepEqual(titleParts({ title: 'No headline' }), { head: 'No headline', tail: '', rest: '', clause: false });
  assert.deepEqual(titleParts({ title: 'Same', headline: 'Same' }), { head: 'Same', tail: '', rest: '', clause: false });
});

test('who is behind a record in progress', () => {
  const live = record(1, { status: 'doing', assignee: 'claude-code/a3f', holder: 'live' });
  const ended = record(2, { status: 'doing', assignee: 'codex/7c1', holder: 'ended' });
  const unknown = record(3, { status: 'doing', assignee: 'app', holder: 'unknown' });
  const older = record(4, { status: 'doing', assignee: 'codex/7c1' });
  const open = record(5, { holder: 'ended' });
  assert.deepEqual([live, ended, unknown, older, open].map(holderOf), ['live', 'ended', 'unknown', 'unknown', null],
    'a server from before the field is unknown, and only work in progress has a holder');
  assert.deepEqual([live, ended, unknown, older, open].map(isLive), [true, false, true, true, false]);
  assert.deepEqual([live, ended, unknown, older, open].map(hasEnded), [false, true, false, false, false]);
  assert.equal(holderOf(record(6, { status: 'doing', holder: 'sideways' })), 'unknown');
  const split = byHolder([live, ended, open, unknown, older]);
  assert.deepEqual(split.live.map((item) => item.id), [1, 3, 4]);
  assert.deepEqual(split.ended.map((item) => item.id), [2]);
  assert.deepEqual(byHolder(null), { live: [], ended: [] });
  assert.equal(displayState(ended), 'ended');
  assert.equal(displayState(ended, new Set([2])), 'ended');
  assert.equal(displayState(live), 'doing');
  assert.equal(displayState(older), 'doing');
});

test('cards of different heights are packed into columns', () => {
  const cards = [{ id: 1, h: 300 }, { id: 2, h: 100 }, { id: 3, h: 100 }, { id: 4, h: 100 }, { id: 5, h: 100 }];
  const columns = packColumns(cards, 3, (card) => card.h, 12);
  assert.deepEqual(columns.map((column) => column.map((card) => card.id)), [[1], [2, 4], [3, 5]],
    'the first cards stay on the top row, the rest go to the shortest column');
  assert.deepEqual(packColumns(cards, 1, (card) => card.h).map((column) => column.length), [5]);
  assert.deepEqual(packColumns(cards, 0, (card) => card.h).length, 1, 'never fewer than one column');
  assert.deepEqual(packColumns([], 3, () => 0), [[], [], []]);
  // Equal heights fill from the left, row by row.
  assert.deepEqual(packColumns([1, 2, 3, 4], 2, () => 50).map((column) => column.join()), ['1,3', '2,4']);
  // A missing height counts as nothing, rather than breaking the placing.
  assert.deepEqual(packColumns([1, 2, 3], 2, (item) => (item === 1 ? undefined : 40)).map((column) => column.join()), ['1,2', '3']);
});
