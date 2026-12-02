import test from 'node:test';
import assert from 'node:assert/strict';

import { curveBetween, routeEdges, uprightCurve } from '../../assets/js/graph/routing.js';
import { samplePath } from './helpers.mjs';

const W = 228;
const H = 68;
const COL_GAP = 84;
const ROW_GAP = 24;

// Cards on the grid the flow layout uses: column and row to a rectangle.
function grid(cells) {
  const rects = new Map();
  for (const [id, col, row] of cells) rects.set(id, { x: 32 + col * (W + COL_GAP), y: 32 + row * (H + ROW_GAP), w: W, h: H, col });
  return rects;
}
const route = (rects, edges) => routeEdges(rects, edges, { colGap: COL_GAP });
const underCard = (rects, d, except = []) => {
  for (const point of samplePath(d, 24)) {
    for (const [id, r] of rects) {
      if (except.includes(id)) continue;
      if (point.x > r.x + 1 && point.x < r.x + r.w - 1 && point.y > r.y + 1 && point.y < r.y + r.h - 1) return id;
    }
  }
  return null;
};

test('neighbouring columns: one curve from the right side to the left side, level at both ends', () => {
  const rects = grid([[1, 0, 0], [2, 1, 2]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.equal(r.kind, 'direct');
  const points = samplePath(r.d);
  assert.deepEqual(points[0], { x: 32 + W, y: 32 + H / 2 });
  assert.ok(Math.abs(points.at(-1).y - (rects.get(2).y + H / 2)) < 0.01);
  assert.ok(points.at(-1).x < rects.get(2).x, 'the line stops where the arrowhead begins');
  for (let i = 1; i < points.length; i++) assert.ok(points[i].x >= points[i - 1].x - 0.01, 'it never turns back');
  assert.match(r.head, /^M\d/);
  assert.equal(r.far, false);
});

test('the same row with nothing between: a straight line', () => {
  const rects = grid([[1, 0, 0], [2, 3, 0]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.equal(r.kind, 'level-out');
  assert.match(r.d, /^M[\d.]+ [\d.]+L[\d.]+ [\d.]+$/);
});

test('cards in the way: the edge goes around through the gap between two rows', () => {
  // 1 and 2 in the same row with 3 between them, and another row above and below.
  const rects = grid([[1, 0, 1], [3, 1, 1], [2, 2, 1], [4, 1, 0], [5, 1, 2]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.equal(r.kind, 'channel');
  assert.equal(underCard(rects, r.d), null);
  const ys = samplePath(r.d).map((p) => p.y);
  const level = ys.filter((y) => Math.abs(y - r.mid.y) < 0.01).length;
  assert.ok(level > 10, 'most of the way it runs level');
  // The level run lies in the gap right above or below the row.
  const row = rects.get(1);
  assert.ok((r.mid.y > row.y - ROW_GAP && r.mid.y < row.y) || (r.mid.y > row.y + H && r.mid.y < row.y + H + ROW_GAP));
});

test('a free row at either end is used before a gap between rows', () => {
  // The left card's row is blocked, the right card's row is free.
  const rects = grid([[1, 0, 0], [3, 1, 0], [2, 3, 2]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.equal(r.kind, 'level-in');
  assert.equal(underCard(rects, r.d), null);
});

test('edges on one side of a card are spread along it and do not cross at the card', () => {
  const rects = grid([[1, 0, 1], [2, 1, 0], [3, 1, 1], [4, 1, 2]]);
  const routes = route(rects, [2, 3, 4].map((to) => ({ key: `e${to}`, from: 1, to, arrow: true })));
  const starts = [2, 3, 4].map((to) => samplePath(routes.get(`e${to}`).d)[0].y);
  assert.ok(starts[0] < starts[1] && starts[1] < starts[2], 'the edge to the upper card leaves above the others');
  assert.ok(starts[2] - starts[0] <= H - 24);
});

test('a link without direction between two cards right above each other is a short upright tie', () => {
  const rects = grid([[1, 0, 0], [2, 0, 1]]);
  const r = route(rects, [{ key: 'e', from: 2, to: 1, arrow: false }]).get('e');
  assert.equal(r.kind, 'tie');
  assert.equal(r.head, '');
  const points = samplePath(r.d);
  assert.ok(points.every((p) => Math.abs(p.x - (32 + W / 2)) < 0.01));
  assert.deepEqual([Math.min(...points.map((p) => p.y)), Math.max(...points.map((p) => p.y))], [32 + H, 32 + H + ROW_GAP]);
});

test('with a card between them, or with a direction, two cards in one column get a bracket through the gap beside them', () => {
  const rects = grid([[1, 0, 0], [3, 0, 1], [2, 0, 2]]);
  const plain = route(rects, [{ key: 'e', from: 1, to: 2, arrow: false }]).get('e');
  assert.equal(plain.kind, 'bracket');
  assert.equal(underCard(rects, plain.d), null);
  for (const p of samplePath(plain.d)) assert.ok(p.x >= 32 + W - 0.01 && p.x <= 32 + W + COL_GAP, 'it stays in the gap on the right');
  const near = grid([[1, 0, 0], [2, 0, 1]]);
  const directed = route(near, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.equal(directed.kind, 'bracket', 'an arrow is never an upright tie');
  assert.match(directed.head, /^M/);
});

test('an edge whose end lies to the left is still read from its start: the path runs right to left', () => {
  const rects = grid([[1, 2, 0], [2, 0, 1]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  const points = samplePath(r.d);
  assert.ok(points[0].x > points.at(-1).x, 'from the card on the right to the card on the left');
  // The arrowhead sits at the right side of the left card.
  assert.ok(Math.abs(Number(/^M(-?[\d.]+)/.exec(r.head)[1]) - (rects.get(2).x + W)) <= 1);
});

test('tall bends that share a gap turn at different places', () => {
  // Two edges cross the same gap in opposite vertical directions.
  const rects = grid([[1, 0, 0], [2, 0, 6], [3, 1, 6], [4, 1, 0]]);
  const routes = route(rects, [{ key: 'a', from: 1, to: 3, arrow: true }, { key: 'b', from: 2, to: 4, arrow: true }]);
  const turn = (key) => {
    const points = samplePath(routes.get(key).d, 40);
    const middleY = (points[0].y + points.at(-1).y) / 2;
    return points.reduce((best, p) => (Math.abs(p.y - middleY) < Math.abs(best.y - middleY) ? p : best)).x;
  };
  assert.ok(Math.abs(turn('a') - turn('b')) > 8, `turns at ${turn('a')} and ${turn('b')}`);
  // Edges that fan out of one card share their turn.
  const fan = grid([[1, 0, 3], [2, 1, 0], [3, 1, 6]]);
  const out = route(fan, [{ key: 'a', from: 1, to: 2, arrow: true }, { key: 'b', from: 1, to: 3, arrow: true }]);
  const controlX = (key) => Number(/C(-?[\d.]+)/.exec(out.get(key).d)[1]);
  assert.equal(controlX('a'), controlX('b'));
});

test('level runs to different cards in the same gap between rows keep apart', () => {
  // Row 1 is full; two edges have to pass it in the gap above.
  const cells = [[1, 0, 1], [2, 0, 2], [10, 1, 1], [11, 2, 1], [12, 3, 1], [3, 4, 1], [4, 4, 0], [20, 1, 0], [21, 2, 0], [22, 3, 0], [30, 1, 2], [31, 2, 2], [32, 3, 2]];
  const rects = grid(cells);
  const routes = route(rects, [{ key: 'a', from: 1, to: 3, arrow: true }, { key: 'b', from: 1, to: 4, arrow: true }]);
  assert.equal(routes.get('a').kind, 'channel');
  assert.equal(routes.get('b').kind, 'channel');
  assert.equal(underCard(rects, routes.get('a').d), null);
  assert.equal(underCard(rects, routes.get('b').d), null);
  assert.notEqual(routes.get('a').mid.y, routes.get('b').mid.y);
});

test('labels have a place just outside the card at either end', () => {
  const rects = grid([[1, 0, 0], [2, 1, 1]]);
  const r = route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).get('e');
  assert.deepEqual(r.nearFrom, { x: 32 + W + 8, y: 32 + H / 2, align: 'start' });
  assert.equal(r.nearTo.align, 'end');
  assert.ok(r.nearTo.x < rects.get(2).x);
  assert.ok(r.mid.x > 32 + W && r.mid.x < rects.get(2).x);
});

test('an edge to a card that is not there is left out', () => {
  const rects = grid([[1, 0, 0]]);
  assert.equal(route(rects, [{ key: 'e', from: 1, to: 2, arrow: true }]).size, 0);
});

test('free curves for the focus view: level or upright at both ends', () => {
  const level = curveBetween({ x: 0, y: 0 }, { x: 100, y: 40 }, { arrow: true });
  const points = samplePath(level.d);
  assert.deepEqual(points[0], { x: 0, y: 0 });
  assert.ok(points.at(-1).x < 100 && Math.abs(points.at(-1).y - 40) < 0.01);
  assert.match(level.head, /^M99\.5 40/);
  const straight = curveBetween({ x: 0, y: 5 }, { x: 50, y: 5 });
  assert.equal(straight.d, 'M0 5L50 5');
  assert.equal(straight.head, '');
  const up = uprightCurve({ x: 10, y: 100 }, { x: 60, y: 0 });
  const ups = samplePath(up.d);
  assert.ok(Math.abs(ups[1].x - 10) < 1, 'it leaves straight up');
  assert.ok(Math.abs(ups.at(-2).x - 60) < 1, 'and arrives straight up');
});
