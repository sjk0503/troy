import test from 'node:test';
import assert from 'node:assert/strict';

import { buildModel } from '../../assets/js/graph/model.js';
import { FOCUS_GROUPS, FOCUS_METRICS, focusGroupOf, layoutFocus } from '../../assets/js/graph/focus-layout.js';
import { fixture, link, overlappingCards, record, rectsOverlap, samplePath, shuffled } from './helpers.mjs';

// One record in the middle (1) with one neighbour for every relation in both directions.
const RECORDS = [
  record(1),
  record(2), // 1 waits on 2
  record(3), // 3 waits on 1
  record(4, { kind: 'note' }), // 1 came from 4
  record(5, { kind: 'result' }), // 5 came from 1
  record(6), // 1 replaces 6
  record(7), // 7 replaces 1
  record(8), // 1 is part of 8
  record(9), // 9 is part of 1
  record(10, { kind: 'note' }), // related
  record(11, { kind: 'decision' }), // conflicts
];
const LINKS = [
  link(1, 'depends_on', 2),
  link(3, 'depends_on', 1),
  link(1, 'derived_from', 4),
  link(5, 'derived_from', 1),
  link(1, 'supersedes', 6),
  link(7, 'supersedes', 1),
  link(1, 'part_of', 8),
  link(9, 'part_of', 1),
  link(10, 'relates_to', 1),
  link(11, 'conflicts_with', 1),
];
const EXPECTED = { 2: 'needs', 3: 'unblocks', 4: 'cameFrom', 5: 'ledTo', 6: 'replaces', 7: 'replacedBy', 8: 'partOf', 9: 'contains', 10: 'related', 11: 'conflicts' };

function focusOf(records, links, id, options) {
  const model = buildModel(records, links);
  const layout = layoutFocus(model, id, options);
  return { model, layout, placed: new Map(layout.nodes.map((node) => [node.id, node])) };
}

test('every relation and direction files the neighbour under its own group', () => {
  const { model, layout, placed } = focusOf(RECORDS, LINKS, 1);
  for (const [id, group] of Object.entries(EXPECTED)) assert.equal(placed.get(Number(id)).group, group, `#${id}`);
  assert.equal(placed.get(1).role, 'center');
  assert.deepEqual(layout.groups.map((g) => g.key).sort(), FOCUS_GROUPS.slice().sort());
  // The same from the model's edges directly.
  for (const edge of model.byId.get(1).edges) {
    const other = edge.from === 1 ? edge.to : edge.from;
    assert.equal(focusGroupOf(edge, 1), EXPECTED[other]);
  }
});

test('earlier is left, later is right, the parent above, the parts below, the rest in the top corners', () => {
  const { layout, placed } = focusOf(RECORDS, LINKS, 1);
  const c = placed.get(1);
  const centerOf = (id) => ({ x: placed.get(id).x + placed.get(id).w / 2, y: placed.get(id).y + placed.get(id).h / 2 });
  for (const id of [2, 4, 6]) assert.ok(placed.get(id).x + placed.get(id).w < c.x, `#${id} is left of the centre`);
  for (const id of [3, 5, 7]) assert.ok(placed.get(id).x > c.x + c.w, `#${id} is right of the centre`);
  assert.ok(placed.get(8).y + placed.get(8).h < c.y, 'the parent is above');
  assert.ok(placed.get(9).y > c.y + c.h, 'the part is below');
  assert.ok(Math.abs(centerOf(8).x - (c.x + c.w / 2)) < 1 && Math.abs(centerOf(9).x - (c.x + c.w / 2)) < 1, 'both on the centre line');
  // Left and right keep the order needs, came from, replaces and unblocks, led to, replaced by.
  assert.ok(placed.get(2).y < placed.get(4).y && placed.get(4).y < placed.get(6).y);
  assert.ok(placed.get(3).y < placed.get(5).y && placed.get(5).y < placed.get(7).y);
  // What has no order sits apart: above everything on the sides, in a box of its own.
  const zone = (key) => layout.zones.find((z) => z.key === key);
  assert.ok(zone('conflicts') && zone('related'));
  assert.ok(rectsOverlap(zone('conflicts'), placed.get(11)) && rectsOverlap(zone('related'), placed.get(10)));
  assert.ok(zone('conflicts').x + zone('conflicts').w < c.x, 'conflicts: top left');
  assert.ok(zone('related').x > c.x + c.w, 'related: top right');
  for (const z of layout.zones) {
    assert.ok(z.y + z.h < c.y, 'above the centre');
    for (const node of layout.nodes) {
      const own = (z.key === 'conflicts' && node.id === 11) || (z.key === 'related' && node.id === 10);
      if (!own) assert.ok(!rectsOverlap(z, node), `the ${z.key} box holds nothing else (#${node.id})`);
    }
  }
  assert.deepEqual(overlappingCards(layout.nodes), []);
});

test('arrows point into the centre from the left and out of it to the right; nothing else has an arrowhead', () => {
  const { layout, placed } = focusOf(RECORDS, LINKS, 1);
  const c = placed.get(1);
  const edgeTo = (id) => layout.edges.find((edge) => edge.from === id || edge.to === id);
  for (const id of [2, 4, 6]) {
    const edge = edgeTo(id);
    assert.equal(edge.from, id, 'the neighbour is the earlier end');
    const points = samplePath(edge.d);
    assert.ok(points[0].x < points[points.length - 1].x, 'drawn left to right');
    assert.ok(Math.abs(points[0].x - (placed.get(id).x + placed.get(id).w)) < 1, 'from the right side of the neighbour');
    assert.ok(edge.head, 'with an arrowhead');
    assert.ok(Math.abs(Number(/^M(-?[\d.]+)/.exec(edge.head)[1]) - c.x) <= 1, 'that touches the centre');
  }
  for (const id of [3, 5, 7]) {
    const edge = edgeTo(id);
    assert.equal(edge.to, id, 'the neighbour is the later end');
    const points = samplePath(edge.d);
    assert.ok(Math.abs(points[0].x - (c.x + c.w)) < 1, 'from the right side of the centre');
    assert.ok(Math.abs(Number(/^M(-?[\d.]+)/.exec(edge.head)[1]) - placed.get(id).x) <= 1, 'the arrowhead touches the neighbour');
  }
  for (const id of [8, 9, 10, 11]) assert.equal(edgeTo(id).head, '', `#${id}`);
  // Each kind of flow edge has its own port on the centre, so their strokes can be told apart.
  const ports = [2, 4, 6].map((id) => samplePath(edgeTo(id).d).at(-1).y);
  assert.equal(new Set(ports).size, 3);
});

test('the centre from the other side: the same link puts the two records on opposite sides', () => {
  const pairs = { needs: 'unblocks', cameFrom: 'ledTo', replaces: 'replacedBy', partOf: 'contains', related: 'related', conflicts: 'conflicts' };
  const { placed } = focusOf(RECORDS, LINKS, 1);
  for (const [id, group] of Object.entries(EXPECTED)) {
    const other = focusOf(RECORDS, LINKS, Number(id));
    const mirrored = pairs[group] ?? Object.keys(pairs).find((key) => pairs[key] === group);
    assert.equal(other.placed.get(1).group, mirrored, `seen from #${id}`);
  }
  assert.equal(placed.size, 11);
});

test('a neighbour joined by several links is filed once, under the one that says most about order', () => {
  const records = [record(1), record(2), record(3)];
  const links = [link(1, 'relates_to', 2), link(1, 'depends_on', 2), link(2, 'conflicts_with', 1), link(3, 'relates_to', 1), link(3, 'part_of', 1)];
  const { layout, placed } = focusOf(records, links, 1);
  assert.equal(layout.nodes.filter((node) => node.id === 2).length, 1);
  assert.equal(placed.get(2).group, 'needs');
  assert.deepEqual(placed.get(2).also.slice().sort(), ['conflicts', 'related']);
  assert.deepEqual(placed.get(2).ties.map((tie) => tie.relation).sort(), ['conflicts_with', 'relates_to']);
  assert.equal(placed.get(3).group, 'contains');
  assert.equal(layout.zones.length, 0, 'no box for groups that hold nothing of their own');
  // Only the filing link is drawn; the others are known but have no line.
  const drawn = layout.edges.filter((edge) => !edge.implied);
  assert.deepEqual(drawn.map((edge) => edge.relation).sort(), ['depends_on', 'part_of']);
});

test('two agents on the same files show up as a conflict of the centre', () => {
  const f = fixture('demo-en');
  const { placed } = focusOf(f.records, f.links, 6);
  assert.equal(placed.get(10).group, 'unblocks', 'what waits on it stays on the right');
  assert.deepEqual(placed.get(10).also, ['conflicts']);
  assert.deepEqual(placed.get(10).ties, [{ relation: 'collision', from: 6, to: 10, note: '', paths: ['App/Sync/ConflictResolver.swift'], open: true }]);
});

test('the demo project around the sync engine', () => {
  const f = fixture('demo-ko');
  const { layout, placed } = focusOf(f.records, f.links, 6);
  const groups = Object.fromEntries(layout.nodes.filter((node) => node.group).map((node) => [node.id, node.group]));
  assert.deepEqual(groups, { 1: 'partOf', 5: 'needs', 10: 'unblocks', 11: 'unblocks', 13: 'ledTo', 18: 'related' });
  assert.ok(placed.get(10).y < placed.get(11).y, 'in progress comes before waiting');
  assert.deepEqual(layout.captions.map((caption) => [caption.key, caption.count]).sort(), [['ledTo', 1], ['needs', 1], ['partOf', 1], ['related', 1], ['unblocks', 2]]);
});

test('a group shows a few cards and folds the rest behind a count', () => {
  const records = [record(1)];
  const links = [];
  for (let id = 2; id <= 13; id++) {
    records.push(record(id));
    links.push(link(id, 'depends_on', 1));
  }
  for (let id = 14; id <= 40; id++) {
    records.push(record(id));
    links.push(link(id, 'part_of', 1));
  }
  const { layout } = focusOf(records, links, 1);
  const shown = (key) => layout.nodes.filter((node) => node.group === key).length;
  assert.equal(shown('unblocks'), FOCUS_METRICS.cap);
  assert.equal(shown('contains'), FOCUS_METRICS.cap * 2, 'there is more room below');
  assert.deepEqual(layout.more.map((more) => [more.key, more.count]).sort(), [['contains', 27 - FOCUS_METRICS.cap * 2], ['unblocks', 12 - FOCUS_METRICS.cap]]);
  assert.equal(layout.captions.find((caption) => caption.key === 'unblocks').count, 12, 'the caption counts all of them');
  // Folded neighbours are still known as linked.
  assert.equal(layout.edges.length, 39);
  // One arrow for every card on the right, and a single stem down to the grid of parts.
  assert.equal(layout.edges.filter((edge) => !edge.implied).length, FOCUS_METRICS.cap + 1);
  assert.equal(layout.edges.filter((edge) => !edge.implied && edge.relation === 'part_of').length, 1);
  const open = focusOf(records, links, 1, { expanded: ['unblocks'] }).layout;
  assert.equal(open.nodes.filter((node) => node.group === 'unblocks').length, 12);
  assert.ok(!open.more.some((more) => more.key === 'unblocks'));
  assert.deepEqual(overlappingCards(open.nodes), []);
  for (const more of open.more) for (const node of open.nodes) assert.ok(!rectsOverlap(more, node));
});

test('nothing overlaps, however many neighbours there are', () => {
  const f = fixture('dense');
  const model = buildModel(f.records, f.links);
  const busiest = model.nodes.slice().sort((a, b) => b.degree - a.degree || a.id - b.id).slice(0, 25);
  for (const node of busiest) {
    for (const expanded of [[], FOCUS_GROUPS]) {
      const layout = layoutFocus(model, node.id, { expanded });
      assert.deepEqual(overlappingCards(layout.nodes), [], `#${node.id}`);
      const boxes = [...layout.captions, ...layout.more];
      for (const box of boxes) for (const card of layout.nodes) assert.ok(!rectsOverlap(box, card, 1), `#${node.id}: a caption or a fold lies on card #${card.id}`);
      for (const item of [...layout.nodes, ...layout.captions, ...layout.zones, ...layout.more]) {
        assert.ok(item.x >= 0 && item.y >= 0 && item.x + item.w <= layout.width + 0.5 && item.y + item.h <= layout.height + 0.5, `#${node.id}: inside the canvas`);
      }
      assert.equal(new Set(layout.nodes.map((n) => n.id)).size, layout.nodes.length, 'every record appears once');
    }
  }
});

test('a relation hidden in the legend leaves its groups out', () => {
  const { layout } = focusOf(RECORDS, LINKS, 1, { hiddenRelations: ['depends_on', 'relates_to'] });
  const keys = layout.groups.map((g) => g.key).sort();
  assert.deepEqual(keys, ['cameFrom', 'conflicts', 'contains', 'ledTo', 'partOf', 'replacedBy', 'replaces']);
  assert.ok(!layout.nodes.some((node) => node.id === 2 || node.id === 3 || node.id === 10));
});

test('the same input gives the same layout, whatever order it arrives in', () => {
  const f = fixture('dense');
  const a = layoutFocus(buildModel(f.records, f.links), f.records[40].id);
  const b = layoutFocus(buildModel(shuffled(f.records, 5), shuffled(f.links, 9)), f.records[40].id);
  assert.deepEqual(b, a);
});

test('a record without links stands alone; a record that is not there gives an empty layout', () => {
  const alone = focusOf([record(1), record(2)], [], 1).layout;
  assert.equal(alone.nodes.length, 1);
  assert.equal(alone.edges.length, 0);
  assert.ok(alone.width >= FOCUS_METRICS.centerW && alone.height >= FOCUS_METRICS.centerH);
  const missing = focusOf([record(1)], [], 42).layout;
  assert.equal(missing.missing, true);
  assert.deepEqual(missing.nodes, []);
  assert.equal(focusOf([], [], null).layout.missing, true);
});

test('a neighbour from another project is laid out like any other', () => {
  const { placed } = focusOf([record(1), record(2, { projectId: 77 })], [link(1, 'depends_on', 2)], 1);
  assert.equal(placed.get(2).group, 'needs');
});

test('the line under a neighbour takes one line, or two when it is too long for the card, and the next card makes room', () => {
  for (const name of ['demo-en', 'demo-ko']) {
    const f = fixture(name);
    for (const metrics of [undefined, { nodeW: 206, centerW: 300, sideGap: 84, margin: 18, bandGap: 52 }]) {
      const model = buildModel(f.records, f.links);
      const layout = layoutFocus(model, 6, { metrics });
      const placed = new Map(layout.nodes.map((node) => [node.id, node]));
      // #10 works on the same files as #6: the path is long, so the note wraps.
      assert.equal(placed.get(10).noteLines, 2, `${name}: the collision note wraps`);
      assert.equal(placed.get(11).noteLines, 0, `${name}: nothing to say under #11`);
      const M = layout.metrics;
      assert.ok(placed.get(11).y >= placed.get(10).y + M.nodeH + M.noteH + M.noteLineH, `${name}: the card below starts after both lines`);
    }
  }
  // A short note keeps to one line.
  const model = buildModel([record(1), record(2)], [link(2, 'depends_on', 1, 'after the schema')]);
  assert.equal(layoutFocus(model, 1).nodes.find((node) => node.id === 2).noteLines, 1);
});

test('the line to a corner box leaves it sideways and runs clear of every caption and card', () => {
  const cases = [];
  for (const name of ['demo-en', 'demo-ko']) {
    const f = fixture(name);
    cases.push([f.records, f.links, 6], [f.records, f.links, 10], [f.records, f.links, 7]);
  }
  // Two parents side by side reach past the record's corners: the line comes in at its side.
  cases.push([
    [record(1), record(2), record(3), record(4, { kind: 'note' }), record(5, { kind: 'decision' }), record(6), record(7)],
    [link(1, 'part_of', 2), link(1, 'part_of', 3), link(1, 'relates_to', 4), link(1, 'conflicts_with', 5), link(6, 'depends_on', 1), link(1, 'depends_on', 7)],
    1,
  ]);
  let checked = 0;
  for (const [records, links, id] of cases) {
    for (const metrics of [undefined, { nodeW: 206, centerW: 300, sideGap: 84, margin: 18, bandGap: 52 }]) {
      const layout = layoutFocus(buildModel(records, links), id, { metrics });
      for (const edge of layout.edges.filter((e) => e.toZone)) {
        checked += 1;
        const points = samplePath(edge.d, 24).slice(2, -2);
        for (const caption of layout.captions) {
          assert.ok(!points.some((p) => rectsOverlap({ x: p.x, y: p.y, w: 0.1, h: 0.1 }, caption)), `#${id}: the line to a box crosses the caption ${caption.key}`);
        }
        for (const node of layout.nodes) {
          if (node.id === id) continue;
          assert.ok(!points.some((p) => rectsOverlap({ x: p.x, y: p.y, w: 0.1, h: 0.1 }, node)), `#${id}: the line to a box runs under #${node.id}`);
        }
      }
    }
  }
  assert.ok(checked >= 8, `${checked} lines to boxes checked`);
});
