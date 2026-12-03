import test from 'node:test';
import assert from 'node:assert/strict';

import { buildModel, selectVisible } from '../../assets/js/graph/model.js';
import { FLOW_METRICS, layoutFlow } from '../../assets/js/graph/flow-layout.js';
import { fixture, flowOf, link, overlappingCards, record, rectsOverlap, samplePath, shuffled } from './helpers.mjs';

const FIXTURES = ['demo-en', 'demo-ko', 'sparse', 'dense', 'dense-ko'];
const VIEWS = [{}, { showFinished: true }, { showFinished: true, showUnlinked: true }];

function eachView(run) {
  for (const name of FIXTURES) {
    const f = fixture(name);
    for (const show of VIEWS) run(flowOf(f.records, f.links, show), `${name} ${JSON.stringify(show)}`);
  }
}

test('every flow edge points from left to right', () => {
  eachView(({ layout, placed }, where) => {
    let checked = 0;
    for (const edge of layout.edges) {
      if (!edge.flow) continue;
      const from = placed.get(edge.from);
      const to = placed.get(edge.to);
      assert.ok(!edge.backward, `${where}: ${edge.key} is drawn backwards though the data has no loop`);
      assert.ok(from.x + from.w < to.x, `${where}: ${edge.key} #${edge.from} -> #${edge.to} does not point right`);
      assert.ok(from.rank < to.rank);
      checked += 1;
    }
    assert.ok(checked > 0 || layout.nodes.length < 3, where);
  });
});

test('the three flow relations are drawn from prerequisite, origin and replaced record to what follows', () => {
  const { layout, placed } = flowOf(
    [record(1), record(2), record(3, { kind: 'note' }), record(4, { kind: 'decision' }), record(5, { kind: 'decision' }), record(6, { kind: 'decision' })],
    [link(2, 'depends_on', 1), link(4, 'derived_from', 3), link(6, 'supersedes', 5)],
  );
  const x = (id) => placed.get(id).x;
  assert.ok(x(1) < x(2), 'the prerequisite is left of what waits on it');
  assert.ok(x(3) < x(4), 'the origin is left of what came out of it');
  assert.ok(x(5) < x(6), 'the replaced record is left of the newer one');
  for (const edge of layout.edges) {
    assert.ok(edge.head, `${edge.relation} has an arrowhead`);
    // The arrowhead touches the left side of the later card.
    const tip = Number(/^M(-?[\d.]+)/.exec(edge.head)[1]);
    assert.ok(Math.abs(tip - x(edge.to)) <= 1, `${edge.relation}: arrowhead at ${tip}, card at ${x(edge.to)}`);
  }
});

test('ranks follow the longest path', () => {
  const { placed } = flowOf(
    [record(1), record(2), record(3), record(4)],
    [link(2, 'depends_on', 1), link(3, 'depends_on', 2), link(3, 'depends_on', 1), link(4, 'depends_on', 3)],
  );
  const rank = (id) => placed.get(id).rank;
  assert.equal(rank(2), rank(1) + 1);
  assert.equal(rank(3), rank(1) + 2, 'two steps from the start, although one link is direct');
  assert.equal(rank(4), rank(1) + 3);
});

test('a start that only leads somewhere far sits right before it', () => {
  // 1 -> 2 -> 3 -> 4, and a note 5 that only 4 came from.
  const { placed } = flowOf(
    [record(1), record(2), record(3), record(4), record(5, { kind: 'note' })],
    [link(2, 'depends_on', 1), link(3, 'depends_on', 2), link(4, 'depends_on', 3), link(4, 'derived_from', 5)],
  );
  assert.equal(placed.get(5).rank, placed.get(4).rank - 1);
});

test('symmetric relations do not change the rank of anything that has a place in the flow', () => {
  const records = [record(1), record(2), record(3), record(4), record(5, { kind: 'note' }), record(6, { kind: 'decision' }), record(7, { kind: 'decision' })];
  const flowLinks = [link(2, 'depends_on', 1), link(3, 'depends_on', 2), link(4, 'depends_on', 2), link(6, 'derived_from', 1)];
  const plain = flowOf(records, flowLinks, { showUnlinked: true });
  const withSides = flowOf(records, [...flowLinks, link(4, 'relates_to', 1), link(3, 'conflicts_with', 1), link(5, 'relates_to', 4), link(7, 'conflicts_with', 6)], { showUnlinked: true });
  for (const id of [1, 2, 3, 4, 6]) assert.equal(withSides.placed.get(id).rank, plain.placed.get(id).rank, `#${id}`);
  // A record with nothing but a symmetric link takes the column of what it relates to.
  assert.equal(withSides.placed.get(5).rank, withSides.placed.get(4).rank);
  assert.equal(withSides.placed.get(7).rank, withSides.placed.get(6).rank);
  for (const edge of withSides.layout.edges) if (!edge.flow && !edge.implied) assert.equal(edge.head, '', `${edge.relation} has no arrowhead`);
});

test('no two cards overlap', () => {
  eachView(({ layout }, where) => {
    assert.deepEqual(overlappingCards(layout.nodes), [], where);
    for (const node of layout.nodes) {
      assert.equal(node.w, FLOW_METRICS.nodeW);
      assert.equal(node.h, FLOW_METRICS.nodeH);
      assert.ok(node.x >= 0 && node.y >= 0 && node.x + node.w <= layout.width && node.y + node.h <= layout.height, `${where}: #${node.id} is inside the canvas`);
    }
  });
});

test('lanes follow part_of: a record sits in the lane of its top-most parent', () => {
  eachView(({ model, layout, placed }, where) => {
    const lanes = new Map(layout.lanes.map((lane) => [lane.key, lane]));
    for (const node of layout.nodes) {
      const m = model.byId.get(node.id);
      const lane = lanes.get(node.lane);
      assert.ok(lane, `${where}: #${node.id} has a lane`);
      if (m.parent != null || m.children.length) {
        assert.equal(node.lane, `p${m.top}`, `${where}: #${node.id}`);
        assert.equal(lane.headerId, m.top);
        assert.equal(node.section, 'members');
      } else {
        assert.ok(['annex', 'shared', 'shelf'].includes(node.section), `${where}: #${node.id} without parent or parts is ${node.section}`);
      }
      if (node.section === 'annex') {
        // A guest sits with a parent it has a link into, directly or through another guest.
        assert.equal(lanes.get(node.lane).kind, 'parent');
        const reaches = (id, seen = new Set()) => {
          if (seen.has(id)) return false;
          seen.add(id);
          return model.byId.get(id).edges.some((edge) => {
            const other = edge.from === id ? edge.to : edge.from;
            const p = placed.get(other);
            if (!p || edge.relation === 'part_of') return false;
            return p.section === 'members' ? p.lane === node.lane : p.section === 'annex' && reaches(other, seen);
          });
        };
        assert.ok(reaches(node.id), `${where}: guest #${node.id} links into ${node.lane}`);
      }
      // Inside its lane, and nowhere else.
      assert.ok(node.y >= lane.y && node.y + node.h <= lane.y + lane.h, `${where}: #${node.id} lies in its lane`);
    }
    const headers = layout.nodes.filter((node) => node.role === 'lane');
    assert.equal(headers.length, layout.lanes.filter((lane) => lane.kind === 'parent').length);
    for (const header of headers) assert.equal(lanes.get(header.lane).headerId, header.id);
    // Lanes are stacked: none overlaps another.
    const sorted = layout.lanes.slice().sort((a, b) => a.y - b.y);
    for (let i = 1; i < sorted.length; i++) assert.ok(sorted[i - 1].y + sorted[i - 1].h <= sorted[i].y, `${where}: lanes ${sorted[i - 1].key} and ${sorted[i].key}`);
  });
});

test('the demo project: two lanes, each headed by its parent task', () => {
  const f = fixture('demo-ko');
  const { layout, placed } = flowOf(f.records, f.links);
  assert.deepEqual(layout.lanes.map((lane) => [lane.key, lane.kind, lane.headerId]), [['p1', 'parent', 1], ['p14', 'parent', 14]]);
  for (const id of [5, 6, 10, 11, 12]) assert.deepEqual([placed.get(id).lane, placed.get(id).section], ['p1', 'members'], `#${id}`);
  assert.deepEqual([placed.get(15).lane, placed.get(15).section], ['p14', 'members']);
  assert.equal(placed.get(1).role, 'lane');
  assert.equal(placed.get(1).rank, 0, 'the header stands in the first column');
  assert.ok(placed.get(5).rank < placed.get(6).rank && placed.get(6).rank < placed.get(10).rank && placed.get(6).rank < placed.get(11).rank);
  assert.ok(!placed.has(19), 'the finished record without links is folded away');
  // The decision that work came from, and the note next to it, are guests of the lane they link into.
  assert.deepEqual([placed.get(8).lane, placed.get(8).section], ['p1', 'annex']);
  assert.deepEqual([placed.get(16).lane, placed.get(16).section], ['p14', 'annex']);
  // Guests sit below the lane's own parts.
  const lowestPart = Math.max(...[5, 6, 10, 11, 12].map((id) => placed.get(id).y));
  for (const node of layout.nodes) if (node.lane === 'p1' && node.section === 'annex') assert.ok(node.y > lowestPart, `#${node.id}`);
  assert.deepEqual(layout.rules.map((rule) => [rule.lane, rule.count]), [['p1', 9], ['p14', 1]]);
});

test('a parent stands left of its parts, and a nested parent gets a box around its own', () => {
  const records = [record(1), record(2), record(3), record(4), record(5), record(6), record(7)];
  const links = [link(2, 'part_of', 1), link(3, 'part_of', 2), link(4, 'part_of', 2), link(5, 'part_of', 1), link(4, 'depends_on', 3), link(6, 'part_of', 4), link(7, 'part_of', 4)];
  const { layout, placed } = flowOf(records, links);
  assert.equal(layout.lanes.length, 1);
  assert.equal(placed.get(1).role, 'lane');
  assert.equal(placed.get(2).role, 'group');
  assert.equal(placed.get(4).role, 'group');
  assert.equal(placed.get(3).role, 'node');
  for (const [parent, part] of [[1, 2], [1, 5], [2, 3], [2, 4], [4, 6], [4, 7]]) assert.ok(placed.get(parent).rank < placed.get(part).rank, `#${parent} is left of #${part}`);
  const box = (id) => layout.groups.find((group) => group.id === id);
  assert.deepEqual(layout.groups.map((group) => [group.id, group.depth]), [[2, 1], [4, 2]]);
  const inside = (outer, inner) => inner.x >= outer.x && inner.y >= outer.y && inner.x + inner.w <= outer.x + outer.w && inner.y + inner.h <= outer.y + outer.h;
  for (const id of [2, 3, 4, 6, 7]) assert.ok(inside(box(2), placed.get(id)), `#${id} is inside the box of #2`);
  for (const id of [4, 6, 7]) assert.ok(inside(box(4), placed.get(id)), `#${id} is inside the box of #4`);
  assert.ok(inside(box(2), box(4)), 'boxes nest');
  assert.ok(!rectsOverlap(box(2), placed.get(5)), 'a record that is not in the box does not touch it');
  assert.ok(!rectsOverlap(box(2), placed.get(1)));
});

test('boxes hold exactly their own records in the generated projects', () => {
  for (const name of ['dense', 'sparse']) {
    const f = fixture(name);
    const { model, layout } = flowOf(f.records, f.links, { showFinished: true });
    const hostChain = (node) => {
      const chain = new Set();
      let at = node.host;
      while (at != null) {
        chain.add(at);
        at = model.byId.get(at).parent;
      }
      return chain;
    };
    for (const group of layout.groups) {
      for (const node of layout.nodes) {
        const belongs = node.id === group.id || hostChain(node).has(group.id);
        if (belongs) assert.ok(rectsOverlap(group, node), `${name}: #${node.id} belongs in the box of #${group.id}`);
        else assert.ok(!rectsOverlap(group, node, 1), `${name}: #${node.id} is in the box of #${group.id} without belonging to it`);
      }
    }
  }
});

test('a record with several parents sits with the first and says it has another', () => {
  const { placed } = flowOf(
    [record(1), record(2), record(3), record(4)],
    [link(3, 'part_of', 2), link(3, 'part_of', 1), link(4, 'part_of', 1)],
  );
  assert.equal(placed.get(3).lane, 'p2', 'the first parent link decides');
  assert.deepEqual(placed.get(3).alsoPartOf, [1]);
  assert.deepEqual(placed.get(4).alsoPartOf, []);
  // The same data in another order of arrival gives the same lane: link ids decide, not array order.
  const again = flowOf([record(4), record(3), record(2), record(1)], [{ id: 9001, sourceId: 3, targetId: 1, relation: 'part_of', note: '' }, { id: 9000, sourceId: 3, targetId: 2, relation: 'part_of', note: '' }]);
  assert.equal(again.placed.get(3).lane, 'p2');
});

test('records without parent or parts: with the lane they link into, else in the shared lane, else on the shelf', () => {
  const records = [record(1), record(2), record(3, { kind: 'note' }), record(4, { kind: 'note' }), record(5, { kind: 'decision' }), record(6, { kind: 'note' }), record(7), record(8, { kind: 'note' })];
  const links = [link(2, 'part_of', 1), link(3, 'relates_to', 2), link(4, 'relates_to', 3), link(5, 'derived_from', 6)];
  const { layout, placed } = flowOf(records, links, { showUnlinked: true });
  assert.deepEqual([placed.get(3).lane, placed.get(3).section], ['p1', 'annex']);
  assert.deepEqual([placed.get(4).lane, placed.get(4).section], ['p1', 'annex'], 'linked to a guest: follows it');
  assert.deepEqual([placed.get(5).section, placed.get(6).section], ['shared', 'shared']);
  assert.equal(placed.get(7).section, 'shared', 'an open task without links is still shown');
  assert.equal(placed.get(8).section, 'shelf');
  assert.deepEqual(layout.lanes.map((lane) => lane.kind), ['parent', 'shared', 'shelf']);
  assert.ok(placed.get(6).rank < placed.get(5).rank, 'the shared lane respects flow too');
  // No record stands in the first column except lane headers.
  for (const node of layout.nodes) if (node.role !== 'lane') assert.ok(node.rank >= 1, `#${node.id}`);
});

test('a lane whose work is all finished comes after the lanes that still have open work', () => {
  const records = [record(1, { status: 'done' }), record(2, { status: 'done' }), record(3), record(4), record(5, { kind: 'note' })];
  const links = [link(2, 'part_of', 1), link(4, 'part_of', 3), link(5, 'relates_to', 2)];
  const { layout } = flowOf(records, links, { showFinished: true });
  assert.deepEqual(layout.lanes.map((lane) => lane.key), ['p3', 'p1']);
});

test('the same input always gives the same layout, whatever order it arrives in', () => {
  for (const name of ['demo-en', 'sparse', 'dense']) {
    const f = fixture(name);
    for (const show of [{}, { showFinished: true, showUnlinked: true }]) {
      const first = flowOf(f.records, f.links, show).layout;
      const second = flowOf(f.records, f.links, show).layout;
      assert.deepEqual(second, first, `${name}: twice`);
      const mixed = flowOf(shuffled(f.records, 7), shuffled(f.links, 11), show).layout;
      assert.deepEqual(mixed, first, `${name}: shuffled input`);
    }
  }
});

test('a status change does not move anything that stays on the map', () => {
  const f = fixture('dense');
  const before = flowOf(f.records, f.links);
  // An open task that is on the map gets claimed.
  const target = before.layout.nodes.map((node) => before.model.byId.get(node.id)).find((node) => node.state === 'ready' && !node.children.length);
  const records = f.records.map((r) => (r.id === target.id ? { ...r, status: 'doing', assignee: 'codex/e04', claimedAt: f.now } : r));
  const after = flowOf(records, f.links);
  assert.equal(after.model.byId.get(target.id).state, 'doing');
  let moved = 0;
  for (const node of before.layout.nodes) {
    const now = after.placed.get(node.id);
    if (now && (now.x !== node.x || now.y !== node.y)) moved += 1;
  }
  assert.equal(moved, 0);
  assert.equal(after.layout.nodes.length, before.layout.nodes.length);
});

test('adding one record moves only its surroundings', () => {
  const f = fixture('dense');
  const before = flowOf(f.records, f.links);
  // A new note about a task in the first lane.
  const host = before.layout.nodes.find((node) => node.section === 'members' && node.role === 'node');
  const id = Math.max(...f.records.map((r) => r.id)) + 1;
  const records = [...f.records, record(id, { kind: 'note', projectId: f.records[0].projectId })];
  const links = [...f.links, { id: 999_999, sourceId: id, targetId: host.id, relation: 'relates_to', note: '', createdBy: 'app', createdAt: 0 }];
  const after = flowOf(records, links);
  assert.ok(after.placed.has(id));
  let sideways = 0;
  for (const node of before.layout.nodes) {
    const now = after.placed.get(node.id);
    assert.ok(now, `#${node.id} is still on the map`);
    if (now.x !== node.x) sideways += 1;
  }
  assert.equal(sideways, 0, 'no card changes column');
});

test('a loop of directed links does not hang: it is cut once and drawn backwards', () => {
  const records = [record(1), record(2), record(3), record(4)];
  const links = [link(2, 'depends_on', 1), link(3, 'depends_on', 2), link(1, 'depends_on', 3), link(4, 'depends_on', 3)];
  const started = performance.now();
  const { layout, placed } = flowOf(records, links);
  assert.ok(performance.now() - started < 1000);
  assert.equal(layout.nodes.length, 4);
  const backward = layout.edges.filter((edge) => edge.backward);
  assert.equal(backward.length, 1);
  for (const edge of layout.edges) {
    if (edge.backward) assert.ok(placed.get(edge.from).x > placed.get(edge.to).x);
    else assert.ok(placed.get(edge.from).x < placed.get(edge.to).x);
    assert.ok(edge.d.startsWith('M') && edge.head, 'every edge is still drawn, with its arrowhead');
  }
  assert.deepEqual(overlappingCards(layout.nodes), []);
  // The same loop, cut at the same place, every time.
  assert.deepEqual(flowOf(shuffled(records, 3), shuffled(links, 5)).layout, layout);
});

test('loops across relations, a record that contains itself, and a parent that waits on its own part do not hang', () => {
  const records = Array.from({ length: 8 }, (_, i) => record(i + 1));
  const links = [
    link(2, 'depends_on', 1),
    link(1, 'derived_from', 2), // 1 -> 2 -> 1 across two relations
    link(3, 'part_of', 4),
    link(4, 'part_of', 3), // containment loop
    link(6, 'part_of', 5),
    link(5, 'depends_on', 6), // the parent waits on its own part
    link(7, 'supersedes', 8),
    link(8, 'supersedes', 7),
  ];
  const { layout, placed } = flowOf(records, links, { showFinished: true });
  assert.equal(layout.nodes.length, 8);
  assert.deepEqual(overlappingCards(layout.nodes), []);
  assert.ok(placed.get(6).x < placed.get(5).x, 'the flow edge wins over "parent to the left"');
  for (const node of layout.nodes) assert.ok(Number.isFinite(node.x) && Number.isFinite(node.y));
});

test('2,000 records are laid out well within half a second', () => {
  const f = fixture('huge');
  assert.equal(f.records.length, 2000);
  let best = Infinity;
  let layout;
  for (let run = 0; run < 3; run++) {
    const started = performance.now();
    const model = buildModel(f.records, f.links);
    layout = layoutFlow(model, selectVisible(model, { showFinished: true, showUnlinked: true }));
    best = Math.min(best, performance.now() - started);
  }
  assert.equal(layout.nodes.length, 2000);
  assert.ok(best < 500, `took ${best.toFixed(0)} ms`);
  assert.deepEqual(overlappingCards(layout.nodes), []);
});

test('the large project keeps every flow edge pointing right', () => {
  const f = fixture('huge');
  const { layout, placed } = flowOf(f.records, f.links);
  let flowEdges = 0;
  for (const edge of layout.edges) {
    if (!edge.flow) continue;
    flowEdges += 1;
    assert.ok(placed.get(edge.from).x + FLOW_METRICS.nodeW < placed.get(edge.to).x);
  }
  assert.ok(flowEdges > 500);
});

test('an edge never runs under a card', () => {
  for (const name of ['demo-en', 'sparse', 'dense']) {
    const f = fixture(name);
    for (const show of [{}, { showFinished: true, showUnlinked: true }]) {
      const { layout } = flowOf(f.records, f.links, show);
      // Cards by column, so a sample point is tested against few of them.
      const byColumn = new Map();
      for (const node of layout.nodes) {
        if (!byColumn.has(node.x)) byColumn.set(node.x, []);
        byColumn.get(node.x).push(node);
      }
      const columns = [...byColumn.keys()].sort((a, b) => a - b);
      let drawn = 0;
      for (const edge of layout.edges) {
        if (edge.implied) continue;
        drawn += 1;
        assert.ok(edge.d && edge.box && edge.mid, `${name}: ${edge.key} has a path`);
        for (const point of samplePath(edge.d)) {
          assert.ok(point.x >= edge.box.x0 && point.x <= edge.box.x1 && point.y >= edge.box.y0 && point.y <= edge.box.y1, `${name}: ${edge.key} stays in its box`);
          for (const x of columns) {
            if (point.x <= x + 2 || point.x >= x + FLOW_METRICS.nodeW - 2) continue;
            for (const card of byColumn.get(x)) {
              assert.ok(point.y <= card.y + 2 || point.y >= card.y + card.h - 2, `${name}: ${edge.key} (${edge.relation}, ${edge.kind}) runs under #${card.id}`);
            }
          }
        }
      }
      assert.ok(drawn > 10);
    }
  }
});

test('two records are joined by one line: further links ride on it', () => {
  const f = fixture('demo-en');
  const { layout } = flowOf(f.records, f.links);
  const waits = layout.edges.find((edge) => edge.relation === 'depends_on' && edge.from === 6 && edge.to === 10);
  const collision = layout.edges.find((edge) => edge.relation === 'collision');
  assert.ok(waits.d && !waits.implied);
  assert.ok(waits.blocking);
  assert.equal(waits.alert, true, 'the line carries the warning');
  assert.deepEqual(waits.also.map((other) => other.relation), ['collision']);
  assert.deepEqual(waits.also[0].paths, ['App/Sync/ConflictResolver.swift']);
  assert.equal(collision.implied, true);
  assert.equal(collision.d, '');
  // With depends_on hidden in the legend the collision is drawn on its own.
  const hidden = flowOf(f.records, f.links, { hiddenRelations: ['depends_on'] }).layout;
  assert.ok(!hidden.edges.some((edge) => edge.relation === 'depends_on'));
  assert.ok(hidden.edges.find((edge) => edge.relation === 'collision').d);
});

test('hiding a relation in the legend removes its lines and moves no card', () => {
  const f = fixture('dense');
  const all = flowOf(f.records, f.links).layout;
  for (const relation of ['depends_on', 'derived_from', 'supersedes', 'relates_to', 'conflicts_with', 'part_of']) {
    const hidden = flowOf(f.records, f.links, { hiddenRelations: [relation] }).layout;
    assert.deepEqual(hidden.nodes, all.nodes, relation);
    const drawn = hidden.edges.filter((edge) => !edge.implied && (edge.relation === relation || (relation === 'conflicts_with' && edge.relation === 'collision')));
    assert.deepEqual(drawn, [], relation);
  }
});

test('containment inside a lane is not drawn as a line; a second parent is, quietly', () => {
  const { layout } = flowOf([record(1), record(2), record(3)], [link(3, 'part_of', 2), link(3, 'part_of', 1)]);
  const first = layout.edges.find((edge) => edge.from === 2);
  const second = layout.edges.find((edge) => edge.from === 1);
  assert.equal(first.implied, true);
  assert.equal(second.implied, false);
  assert.equal(second.quiet, true);
  assert.equal(second.head, '');
});

test('what is merely related sits right above or below, joined by a short upright tie', () => {
  const f = fixture('demo-en');
  const { layout, placed } = flowOf(f.records, f.links);
  const conflict = layout.edges.find((edge) => edge.relation === 'conflicts_with');
  assert.equal(conflict.kind, 'tie');
  assert.equal(placed.get(7).x, placed.get(8).x, 'the two decisions that contradict each other share a column');
  assert.equal(Math.abs(placed.get(7).y - placed.get(8).y), FLOW_METRICS.nodeH + FLOW_METRICS.rowGap, 'and are neighbours in it');
  const points = samplePath(conflict.d);
  assert.ok(points.every((p) => Math.abs(p.x - points[0].x) < 0.5), 'the tie is upright');
});

test('an edge too long to follow by eye is marked far', () => {
  const f = fixture('dense');
  const { layout } = flowOf(f.records, f.links);
  const far = layout.edges.filter((edge) => edge.far);
  assert.ok(far.length > 0);
  for (const edge of far) assert.ok(edge.box.y1 - edge.box.y0 > 760 || edge.box.x1 - edge.box.x0 > 1900);
  const demo = fixture('demo-en');
  assert.ok(!flowOf(demo.records, demo.links).layout.edges.some((edge) => edge.far), 'nothing in a small project');
});

test('an empty project and a project without links lay out without trouble', () => {
  const empty = flowOf([], []).layout;
  assert.deepEqual([empty.nodes, empty.lanes, empty.edges], [[], [], []]);
  assert.ok(empty.width > 0 && empty.height > 0);
  const f = fixture('no-links');
  const none = flowOf(f.records, f.links);
  assert.equal(none.layout.edges.length, 0);
  assert.deepEqual(none.layout.nodes.map((node) => node.section), ['shared', 'shared'], 'the two tasks: open work is always shown');
  const all = flowOf(f.records, f.links, { showUnlinked: true });
  assert.equal(all.layout.nodes.length, 6);
  assert.deepEqual(overlappingCards(all.layout.nodes), []);
});
