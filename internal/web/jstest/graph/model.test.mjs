import test from 'node:test';
import assert from 'node:assert/strict';

import { buildModel, holderOf, selectVisible, sharedPaths } from '../../assets/js/graph/model.js';
import { fixture, link, record } from './helpers.mjs';

const stateOf = (model, id) => model.byId.get(id).state;

test('edges run from the earlier record to the later one', () => {
  const model = buildModel(
    [record(1), record(2), record(3), record(4), record(5), record(6), record(7)],
    [
      link(2, 'depends_on', 1), // 2 waits on 1
      link(3, 'derived_from', 1), // 3 came out of 1
      link(4, 'supersedes', 1), // 4 replaces 1
      link(5, 'part_of', 1), // 5 is a part of 1
      link(7, 'relates_to', 6),
      link(7, 'conflicts_with', 6),
    ],
  );
  const by = Object.fromEntries(model.edges.map((edge) => [edge.relation, edge]));
  assert.deepEqual([by.depends_on.from, by.depends_on.to], [1, 2]);
  assert.deepEqual([by.derived_from.from, by.derived_from.to], [1, 3]);
  assert.deepEqual([by.supersedes.from, by.supersedes.to], [1, 4]);
  assert.deepEqual([by.part_of.from, by.part_of.to], [1, 5], 'containment runs from the parent to the part');
  assert.deepEqual([by.relates_to.from, by.relates_to.to], [6, 7], 'symmetric: smaller id first');
  assert.deepEqual([by.conflicts_with.from, by.conflicts_with.to], [6, 7]);
  assert.ok(by.depends_on.flow && by.derived_from.flow && by.supersedes.flow);
  assert.ok(!by.part_of.flow && !by.relates_to.flow && !by.conflicts_with.flow);
});

test('links to records outside the snapshot, to itself and repeated links are left out', () => {
  const model = buildModel(
    [record(1), record(2)],
    [link(2, 'depends_on', 1), link(2, 'depends_on', 1), link(2, 'depends_on', 99), link(1, 'relates_to', 1), { id: 500, sourceId: 1, targetId: 2, relation: 'made_up' }],
  );
  assert.equal(model.edges.length, 1);
  assert.equal(model.linkCount, 1);
});

test('status treatments: in progress, waiting, can start, open, done, dropped, replaced', () => {
  const model = buildModel(
    [
      record(1, { status: 'doing', assignee: 'codex/7c1' }),
      record(2), // waits on 1
      record(3), // waits on nothing
      record(4, { kind: 'note' }),
      record(5, { status: 'done' }),
      record(6, { status: 'dropped' }),
      record(7, { kind: 'decision' }), // replaced by 8
      record(8, { kind: 'decision' }),
      record(9), // waits on 5, which is done
      record(10, { status: 'doing', assignee: 'claude-code/a3f' }), // in progress, and waits on 1
      record(11, { isSuperseded: true }), // the server says so; the replacing record is not in the snapshot
    ],
    [link(2, 'depends_on', 1), link(8, 'supersedes', 7), link(9, 'depends_on', 5), link(10, 'depends_on', 1)],
  );
  assert.equal(stateOf(model, 1), 'doing');
  assert.equal(stateOf(model, 2), 'blocked');
  assert.deepEqual(model.byId.get(2).waitsOn, [1]);
  assert.equal(stateOf(model, 3), 'ready');
  assert.equal(stateOf(model, 4), 'open', 'only a task is ever "can start now"');
  assert.equal(stateOf(model, 5), 'done');
  assert.equal(stateOf(model, 6), 'dropped');
  assert.equal(stateOf(model, 7), 'superseded');
  assert.equal(stateOf(model, 8), 'open');
  assert.equal(stateOf(model, 9), 'ready', 'a finished prerequisite blocks nothing');
  assert.equal(stateOf(model, 10), 'doing', 'in progress wins over waiting');
  assert.ok(model.byId.get(10).waiting);
  assert.equal(stateOf(model, 11), 'superseded');
  assert.deepEqual(model.byId.get(1).unblocks.sort((a, b) => a - b), [2, 10]);
  assert.deepEqual(model.inProgress, [1, 10]);
});

test('a depends_on edge is "still waiting" only while the prerequisite is unfinished and the dependent waits', () => {
  const model = buildModel(
    [record(1), record(2), record(3, { status: 'done' }), record(4), record(5, { status: 'dropped' }), record(6), record(7, { status: 'done' })],
    [link(2, 'depends_on', 1), link(4, 'depends_on', 3), link(6, 'depends_on', 5), link(7, 'depends_on', 1)],
  );
  const blocking = (from, to) => model.edges.find((edge) => edge.from === from && edge.to === to).blocking;
  assert.equal(blocking(1, 2), true);
  assert.equal(blocking(3, 4), false, 'the prerequisite is done');
  assert.equal(blocking(5, 6), false, 'the prerequisite was dropped');
  assert.equal(blocking(1, 7), false, 'the dependent is already done');
});

test('a conflict is open only while both sides are unfinished', () => {
  const model = buildModel(
    [record(1, { kind: 'decision' }), record(2, { kind: 'decision' }), record(3, { kind: 'decision', status: 'done' })],
    [link(2, 'conflicts_with', 1), link(3, 'conflicts_with', 1)],
  );
  assert.deepEqual(model.byId.get(1).conflicts, [2]);
  assert.deepEqual(model.byId.get(3).conflicts, []);
  assert.equal(model.edges.find((edge) => edge.to === 2).open, true);
  assert.equal(model.edges.find((edge) => edge.to === 3).open, false);
});

test('paths overlap when they are equal or one folder contains the other', () => {
  assert.deepEqual(sharedPaths(['App/Sync'], ['App/Sync/ConflictResolver.swift']), ['App/Sync/ConflictResolver.swift']);
  assert.deepEqual(sharedPaths(['App/Sync/a.swift'], ['App/Sync']), ['App/Sync/a.swift']);
  assert.deepEqual(sharedPaths(['App/Sync'], ['App/Sync']), ['App/Sync']);
  assert.deepEqual(sharedPaths(['App/Sync'], ['App/Synchronizer']), [], 'a common prefix of letters is not a folder');
  assert.deepEqual(sharedPaths(['a', 'b/c'], ['b', 'a']), ['a', 'b/c']);
  assert.deepEqual(sharedPaths([], ['a']), []);
});

test('two agents in progress on overlapping files collide; the same agent, or another project, does not', () => {
  const model = buildModel(
    [
      record(1, { status: 'doing', assignee: 'claude-code/a3f', paths: ['App/Sync'] }),
      record(2, { status: 'doing', assignee: 'codex/7c1', paths: ['App/Sync/ConflictResolver.swift'] }),
      record(3, { status: 'doing', assignee: 'codex/7c1', paths: ['App/Sync/Other.swift'] }), // collides with 1, not with 2 (same agent)
      record(4, { status: 'doing', assignee: 'codex/e04', paths: ['App/Sync'], projectId: 2 }),
      record(5, { status: 'open', paths: ['App/Sync'] }),
    ],
    [],
  );
  assert.deepEqual(model.byId.get(1).collisions.map((c) => c.id), [2, 3]);
  assert.deepEqual(model.byId.get(2).collisions, [{ id: 1, paths: ['App/Sync/ConflictResolver.swift'] }]);
  assert.deepEqual(model.byId.get(4).collisions, []);
  assert.deepEqual(model.byId.get(5).collisions, []);
  const derived = model.edges.filter((edge) => edge.relation === 'collision');
  assert.equal(derived.length, 2);
  assert.ok(derived.every((edge) => edge.linkId === null && edge.open));
  assert.equal(model.linkCount, 0, 'a collision is not a link');
});

test('the demo project: who is in progress, who waits, what collides', () => {
  const demo = fixture('demo-en');
  const model = buildModel(demo.records, demo.links);
  assert.equal(model.nodes.length, 19);
  assert.equal(model.linkCount, 21);
  assert.deepEqual(model.inProgress, [6, 10], 'oldest claim first');
  assert.equal(stateOf(model, 11), 'blocked');
  assert.deepEqual(model.byId.get(11).waitsOn, [6]);
  assert.deepEqual(model.byId.get(10).waitsOn, [6]);
  assert.equal(stateOf(model, 15), 'ready', 'its prerequisite, #5, is done');
  assert.equal(stateOf(model, 3), 'superseded');
  assert.equal(stateOf(model, 18), 'dropped');
  assert.deepEqual(model.byId.get(7).conflicts, [8]);
  assert.deepEqual(model.byId.get(6).collisions, [{ id: 10, paths: ['App/Sync/ConflictResolver.swift'] }]);
  assert.deepEqual(model.byId.get(1).progress, { total: 5, done: 1, doing: 2, stopped: 0, blocked: 1, ready: 1, other: 0, dropped: 0 });
  assert.equal(model.byId.get(15).top, 14);
});

test('containment: the first parent link decides, progress counts every level, a loop is cut', () => {
  const model = buildModel(
    [record(1), record(2), record(3, { status: 'done' }), record(4, { status: 'doing', assignee: 'a' }), record(5), record(6, { status: 'dropped' }), record(7), record(8), record(9)],
    [
      link(2, 'part_of', 1),
      link(3, 'part_of', 2),
      link(4, 'part_of', 2),
      link(5, 'part_of', 7), // first parent: 7
      link(5, 'part_of', 1), // second parent: 1
      link(6, 'part_of', 1),
      // 8 and 9 contain each other: not storable, but it must not hang.
      link(8, 'part_of', 9),
      link(9, 'part_of', 8),
    ],
  );
  assert.equal(model.byId.get(3).top, 1);
  assert.equal(model.byId.get(3).depth, 2);
  assert.equal(model.byId.get(5).parent, 7);
  assert.deepEqual(model.byId.get(5).parents, [7, 1]);
  assert.equal(model.byId.get(5).top, 7);
  assert.deepEqual(model.byId.get(1).progress, { total: 3, done: 1, doing: 1, stopped: 0, blocked: 0, ready: 1, other: 0, dropped: 1 });
  assert.deepEqual(model.byId.get(2).progress, { total: 2, done: 1, doing: 1, stopped: 0, blocked: 0, ready: 0, other: 0, dropped: 0 });
  assert.equal(model.byId.get(3).progress, null);
  assert.equal(model.byId.get(8).parent, null, 'the loop is cut at its smallest id');
  assert.equal(model.byId.get(9).top, 8);
});

test('who holds a claim: live, ended, or unknown, which is also what an older server means', () => {
  assert.equal(holderOf(record(1, { status: 'doing', holder: 'live' })), 'live');
  assert.equal(holderOf(record(1, { status: 'doing', holder: 'ended' })), 'ended');
  assert.equal(holderOf(record(1, { status: 'doing', holder: 'unknown' })), 'unknown');
  assert.equal(holderOf(record(1, { status: 'doing' })), 'unknown', 'no field at all: a server from before it existed');
  assert.equal(holderOf(record(1, { status: 'doing', holder: null })), 'unknown');
  assert.equal(holderOf(record(1, { status: 'doing', holder: 'later' })), 'unknown', 'a value this module does not know');
  assert.equal(holderOf(record(1, { status: 'open', holder: 'live' })), null, 'only a record in progress has a holder');
  assert.equal(holderOf(record(1, { status: 'done' })), null);
});

test('a claim whose session ended has stopped: not in progress, not colliding, counted apart, still on the map', () => {
  const records = [
    record(1), // the parent
    record(2, { status: 'doing', assignee: 'claude-code/a3f', holder: 'live', claimedAt: 5_000, paths: ['src/sync'] }),
    record(3, { status: 'doing', assignee: 'codex/7c1', holder: 'ended', claimedAt: 1_000, paths: ['src/sync/merge.ts'] }),
    record(4, { status: 'doing', assignee: 'app', claimedAt: 3_000, paths: ['src/sync/queue.ts'] }), // no holder: an older server
    record(5, { status: 'doing', assignee: 'codex/e04', holder: 'ended', claimedAt: 2_000 }),
    record(6), // waits on 3
  ];
  const links = [link(2, 'part_of', 1), link(3, 'part_of', 1), link(4, 'part_of', 1), link(5, 'part_of', 1), link(6, 'part_of', 1), link(6, 'depends_on', 3)];
  const model = buildModel(records, links);
  assert.deepEqual([2, 3, 4, 5].map((id) => stateOf(model, id)), ['doing', 'stopped', 'doing', 'stopped']);
  assert.deepEqual([2, 3, 4, 5].map((id) => model.byId.get(id).holder), ['live', 'ended', 'unknown', 'ended']);
  assert.equal(model.byId.get(1).holder, null);
  assert.deepEqual(model.inProgress, [4, 2], 'only live and unknown claims, oldest first');
  assert.deepEqual(model.stopped, [3, 5], 'the ended ones apart, oldest first');
  // Nobody is at the ended claim, so its files collide with nothing; the live and the unknown one do.
  assert.deepEqual(model.byId.get(3).collisions, []);
  assert.deepEqual(model.byId.get(2).collisions, [{ id: 4, paths: ['src/sync/queue.ts'] }]);
  assert.deepEqual(model.byId.get(1).progress, { total: 5, done: 0, doing: 2, stopped: 2, blocked: 1, ready: 0, other: 0, dropped: 0 });
  // Stopped work is unfinished: what waits on it still waits, and it stays on the map like any claim.
  assert.equal(stateOf(model, 6), 'blocked');
  assert.ok(model.byId.get(3).active && !model.byId.get(3).finished);
  const shown = selectVisible(model, {});
  assert.ok(shown.visible.has(3) && shown.visible.has(5));
});

test('the home project is the one most records belong to', () => {
  const model = buildModel([record(1, { projectId: 4 }), record(2, { projectId: 4 }), record(3, { projectId: 9 })], []);
  assert.equal(model.homeProject, 4);
});

// ---- What the map shows -------------------------------------------------------------------

test('by default the map shows open work, what links to it, and hides the rest behind two counts', () => {
  const records = [
    record(1), // open task: always shown
    record(2, { status: 'done' }), // finished, prerequisite of 1: shown as context
    record(3, { status: 'done' }), // finished, prerequisite of 2 only: folded
    record(4, { kind: 'note' }), // open note, related to 1: shown
    record(5, { kind: 'note' }), // open note, related only to finished 3: folded with it
    record(6, { kind: 'note' }), // no links: on the shelf
    record(7, { status: 'done' }), // no links, finished: on the shelf too
    record(8), // open task without links: still shown
    record(9, { kind: 'decision' }), // open decision ...
    record(10, { kind: 'note' }), // ... derived from an open note: both shown
    record(11, { kind: 'decision' }), // replaced by 9: shown next to what replaced it
    record(12, { kind: 'decision' }), // replaced by 11: the chain is shown
  ];
  const links = [
    link(1, 'depends_on', 2),
    link(2, 'depends_on', 3),
    link(4, 'relates_to', 1),
    link(5, 'relates_to', 3),
    link(9, 'derived_from', 10),
    link(9, 'supersedes', 11),
    link(11, 'supersedes', 12),
  ];
  const model = buildModel(records, links);
  const { visible, shelf, counts } = selectVisible(model);
  assert.deepEqual([...visible].sort((a, b) => a - b), [1, 2, 4, 8, 9, 10, 11, 12]);
  assert.equal(shelf.size, 0);
  assert.deepEqual(counts, { total: 12, finished: 2, unlinked: 2, hiddenFinished: 2, hiddenUnlinked: 2 });

  const withFinished = selectVisible(model, { showFinished: true });
  assert.deepEqual([...withFinished.visible].sort((a, b) => a - b), [1, 2, 3, 4, 5, 8, 9, 10, 11, 12]);
  assert.equal(withFinished.counts.hiddenFinished, 0);
  assert.equal(withFinished.counts.finished, 2, 'the fold keeps saying how much it holds');

  const withUnlinked = selectVisible(model, { showUnlinked: true });
  assert.deepEqual([...withUnlinked.shelf].sort((a, b) => a - b), [6, 7]);
  assert.ok(withUnlinked.visible.has(6) && withUnlinked.visible.has(7));
  assert.ok(!withUnlinked.visible.has(3));

  const everything = selectVisible(model, { showFinished: true, showUnlinked: true });
  assert.equal(everything.visible.size, 12);
});

test('a decision that replaced an older one is shown with it, even when nothing else links to them', () => {
  const model = buildModel([record(1, { kind: 'decision' }), record(2, { kind: 'decision' }), record(3, { kind: 'note' }), record(4, { status: 'done' })], [link(2, 'supersedes', 1), link(3, 'relates_to', 4)]);
  const { visible, counts } = selectVisible(model);
  assert.deepEqual([...visible].sort((a, b) => a - b), [1, 2]);
  assert.equal(counts.hiddenFinished, 2, 'the note that links only to finished work is folded with it');
});

test('finished parts of an open parent stay folded: the parent says how many are done', () => {
  const model = buildModel(
    [record(1), record(2, { status: 'done' }), record(3, { status: 'done' }), record(4)],
    [link(2, 'part_of', 1), link(3, 'part_of', 1), link(4, 'part_of', 1)],
  );
  const { visible, counts } = selectVisible(model);
  assert.deepEqual([...visible].sort((a, b) => a - b), [1, 4]);
  assert.equal(counts.hiddenFinished, 2);
  assert.deepEqual(model.byId.get(1).progress.done, 2);
});

test('every ancestor of a shown record is shown, finished or not', () => {
  const model = buildModel(
    [record(1, { status: 'done' }), record(2, { status: 'done' }), record(3)],
    [link(2, 'part_of', 1), link(3, 'part_of', 2)],
  );
  assert.deepEqual([...selectVisible(model).visible].sort((a, b) => a - b), [1, 2, 3]);
});

test('a folded record that was asked for is shown, with its ancestors, and reported as forced', () => {
  const model = buildModel(
    [record(1), record(2, { status: 'done' }), record(3, { status: 'done' }), record(4, { kind: 'note' })],
    [link(3, 'part_of', 2)],
  );
  const plain = selectVisible(model);
  assert.deepEqual([...plain.visible], [1]);
  const pinned = selectVisible(model, { pinned: [3, 4, 1, 999] });
  assert.deepEqual([...pinned.visible].sort((a, b) => a - b), [1, 2, 3, 4]);
  assert.deepEqual([...pinned.forced].sort((a, b) => a - b), [3, 4], 'only the ones that were folded');
  assert.ok(pinned.shelf.has(4), 'a record without links goes on the shelf');
  assert.equal(pinned.counts.hiddenUnlinked, 1, 'the count is what the fold holds, pinned or not');
});

test('what the fixtures fold away by default', () => {
  const counts = (name) => {
    const f = fixture(name);
    return selectVisible(buildModel(f.records, f.links)).counts;
  };
  assert.deepEqual(counts('demo-en'), { total: 19, finished: 0, unlinked: 1, hiddenFinished: 0, hiddenUnlinked: 1 });
  const sparse = counts('sparse');
  assert.equal(sparse.total, 200);
  assert.ok(sparse.unlinked > 120, 'most of a sparse project has no links');
  assert.ok(sparse.total - sparse.hiddenFinished - sparse.hiddenUnlinked < 50, 'what is left is a readable map');
  const dense = counts('dense');
  assert.ok(dense.hiddenFinished > 150);
  assert.ok(dense.total - dense.hiddenFinished - dense.hiddenUnlinked > 200);
});
