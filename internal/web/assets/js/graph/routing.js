// Edge geometry for cards on a column grid. Pure: no DOM.
//
// Cards sit in columns with a free gap between columns, and in rows with a free gap between
// rows. A flow edge leaves the right side of the earlier card and enters the left side of
// the later one. It bends only inside the gaps between columns and runs level only where no
// card is in the way (along a free row, or in the gap between two rows), so it never passes
// under a card. Edges that share a gap get tracks of their own, so two long bends do not
// lie on top of each other.
//
// An edge without direction between two cards that sit directly above each other is a short
// upright tie: level means "before and after", upright means "belongs together".

const ARROW = 10; // length of an arrowhead
const HALF = 5; // half its height
const CLEAR = 5; // room kept between a level run and the cards above and below it
const TRACK = 4.5; // distance between two level runs that share a gap between rows
const LABEL_GAP = 8; // from a card's edge to a label that names the edge
const LONG_BEND = 40; // a bend taller than this gets a track of its own in its gap
const GAP_PAD = 16; // tracks keep this far from the cards on either side of a gap
const MAX_TRACKS = 6;
// An edge taller or wider than this cannot be seen whole at a readable size. It is marked `far`
// and comes with a stub for either end, so that it can be drawn as two short pieces that each
// name the record at the other end, and in full only when one of its ends is picked.
const FAR_Y = 760;
const FAR_X = 1900;
const STUB = 18;
const STUB_STEP = 40;

const round = (n) => Math.round(n * 10) / 10;

function pathString(start, segments) {
  let d = `M${round(start.x)} ${round(start.y)}`;
  for (const s of segments) {
    if (s.length === 2) d += `L${round(s[0])} ${round(s[1])}`;
    else d += `C${round(s[0])} ${round(s[1])} ${round(s[2])} ${round(s[3])} ${round(s[4])} ${round(s[5])}`;
  }
  return d;
}

// The same curve drawn from its other end.
function reversed(start, segments) {
  const points = [start];
  for (const s of segments) points.push(s.length === 2 ? { x: s[0], y: s[1] } : { x: s[4], y: s[5] });
  const out = [];
  for (let i = segments.length - 1; i >= 0; i--) {
    const s = segments[i];
    const to = points[i];
    out.push(s.length === 2 ? [to.x, to.y] : [s[2], s[3], s[0], s[1], to.x, to.y]);
  }
  return { start: points[points.length - 1], segments: out };
}

function cubicMid(p0, s) {
  return {
    x: (p0.x + 3 * s[0] + 3 * s[2] + s[4]) / 8,
    y: (p0.y + 3 * s[1] + 3 * s[3] + s[5]) / 8,
  };
}

// An S-curve between two points that are level at both ends, turning at x = `at`.
function sCurve(from, to, at = (from.x + to.x) / 2) {
  return [at, from.y, at, to.y, to.x, to.y];
}

function arrowHead(tipX, y, back) {
  // `back` is +1 when the base lies to the right of the tip, -1 when to the left.
  return `M${round(tipX + back * 0.5)} ${round(y)}L${round(tipX + back * (ARROW + 1))} ${round(y - HALF)}L${round(tipX + back * (ARROW + 1))} ${round(y + HALF)}Z`;
}

/**
 * Routes every edge.
 *
 * rects: Map id -> { x, y, w, h, col }
 * edges: [{ key, from, to, arrow }], `from` to `to` is the direction the edge is read in
 * grid:  { colGap }
 * Returns Map key -> { d, head, mid, nearFrom, nearTo, box: { x0, y0, x1, y1 }, kind, far, stub }
 *   stub: for a far edge, { d, tagFrom, tagTo, boxes }: two short pieces and where to name the other end
 *   head: the arrowhead as a path string, or ''
 *   kind: tie | bracket | direct | level-out | level-in | channel
 */
export function routeEdges(rects, edges, grid) {
  const colGap = grid.colGap;

  // Where cards are, column by column, and the level bands that are free in every column.
  const columns = new Map();
  const all = [];
  for (const [id, rect] of rects) {
    if (!columns.has(rect.col)) columns.set(rect.col, []);
    columns.get(rect.col).push([rect.y, rect.y + rect.h, id]);
    all.push([rect.y - CLEAR, rect.y + rect.h + CLEAR]);
  }
  const rowInColumn = new Map(); // id -> index of the card in its column, top to bottom
  for (const list of columns.values()) {
    list.sort((a, b) => a[0] - b[0]);
    list.forEach((entry, i) => rowInColumn.set(entry[2], i));
  }
  all.sort((a, b) => a[0] - b[0]);
  const channels = []; // { y, lo, hi, runs: [] }
  let reach = -Infinity;
  for (const [lo, hi] of all) {
    if (reach !== -Infinity && lo > reach) channels.push({ y: (reach + lo) / 2, lo: reach, hi: lo, runs: [] });
    if (hi > reach) reach = hi;
  }
  if (all.length) {
    channels.unshift({ y: all[0][0] - 8, lo: all[0][0] - 16, hi: all[0][0], runs: [] });
    channels.push({ y: reach + 8, lo: reach, hi: reach + 16, runs: [] });
  }

  const columnFree = (col, y) => {
    const list = columns.get(col);
    if (!list) return true;
    let lo = 0;
    let hi = list.length - 1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (list[mid][1] + CLEAR < y) lo = mid + 1;
      else if (list[mid][0] - CLEAR > y) hi = mid - 1;
      else return false;
    }
    return true;
  };
  const rowFree = (fromCol, toCol, y) => {
    for (let col = fromCol; col <= toCol; col++) if (!columnFree(col, y)) return false;
    return true;
  };
  // The free band to run in: one between the two ends when there is one (no detour), nearest the target.
  const pickChannel = (ys, ye) => {
    const top = Math.min(ys, ye);
    const bottom = Math.max(ys, ye);
    let best = null;
    let bestCost = Infinity;
    for (const channel of channels) {
      const detour = channel.y < top ? top - channel.y : channel.y > bottom ? channel.y - bottom : 0;
      const cost = detour * 2 + Math.abs(channel.y - ye) * 0.001;
      if (cost < bestCost) {
        bestCost = cost;
        best = channel;
      }
    }
    return best;
  };

  // ---- Which side of which card every edge uses --------------------------------------------
  const sides = new Map(); // `${id}:L|R|T|B` -> [{ key, y, x }]
  const plan = [];
  for (const edge of edges) {
    const a = rects.get(edge.from);
    const b = rects.get(edge.to);
    if (!a || !b) continue;
    const sameColumn = a.col === b.col;
    const forward = a.col < b.col || (sameColumn && a.y <= b.y);
    const left = forward ? a : b; // in one column: the upper card
    const right = forward ? b : a;
    const leftId = forward ? edge.from : edge.to;
    const rightId = forward ? edge.to : edge.from;
    const tie = sameColumn && !edge.arrow && Math.abs(rowInColumn.get(leftId) - rowInColumn.get(rightId)) === 1;
    const entry = {
      edge,
      left,
      right,
      leftId,
      rightId,
      forward,
      sameColumn,
      tie,
      leftSide: tie ? `${leftId}:B` : `${leftId}:R`,
      rightSide: tie ? `${rightId}:T` : sameColumn ? `${rightId}:R` : `${rightId}:L`,
    };
    plan.push(entry);
    for (const [side, other] of [[entry.leftSide, right], [entry.rightSide, left]]) {
      if (!sides.has(side)) sides.set(side, []);
      sides.get(side).push({ key: edge.key, y: other.y, x: other.x });
    }
  }
  // The edges on one side of a card are spread along it, ordered by where they lead.
  const offsets = new Map(); // `${side}|${key}` -> offset from the middle of that side
  for (const [side, list] of sides) {
    const upright = side.endsWith(':T') || side.endsWith(':B');
    list.sort((p, q) => (upright ? p.x - q.x || p.y - q.y : p.y - q.y || p.x - q.x) || (p.key < q.key ? -1 : p.key > q.key ? 1 : 0));
    const rect = rects.get(Number(side.slice(0, side.indexOf(':'))));
    const room = upright ? rect.w - 60 : rect.h - 24;
    const step = list.length > 1 ? Math.min(upright ? 18 : 11, room / (list.length - 1)) : 0;
    list.forEach((port, i) => offsets.set(`${side}|${port.key}`, (i - (list.length - 1) / 2) * step));
  }

  // Level runs between rows: runs to different cards that overlap get tracks of their own.
  const capacityOf = (channel) => 1 + 2 * Math.floor((channel.hi - channel.lo) / 2 / TRACK);
  const trackOf = (channel, x0, x1, group) => {
    const capacity = capacityOf(channel);
    const taken = new Set();
    for (const run of channel.runs) {
      if (run.group === group) return run.track;
      if (run.x0 < x1 && x0 < run.x1) taken.add(run.track);
    }
    let track = 0;
    while (taken.has(track) && track < capacity - 1) track++;
    channel.runs.push({ x0, x1, group, track });
    return track;
  };
  // Tracks lie at 0, +1, -1, +2, -2 ... steps around the middle of the band.
  const trackY = (channel, track) => channel.y + (track % 2 === 1 ? (track + 1) / 2 : -track / 2) * TRACK;

  // ---- First pass: the shape of every edge, with its bends still unplaced ----------------------
  // A bend is { from, to, gap, group }: an S-curve inside the gap after column `gap`.
  const bends = new Map(); // gap -> [bend]
  const addBend = (shape, from, to, gap, group) => {
    const bend = { from, to, gap, group, at: (from.x + to.x) / 2 };
    shape.parts.push(bend);
    if (Math.abs(from.y - to.y) >= LONG_BEND) {
      if (!bends.has(gap)) bends.set(gap, []);
      bends.get(gap).push(bend);
    }
  };
  const fanIn = new Map(); // `${gap}:${rightId}` -> number of direct edges arriving
  for (const entry of plan) {
    if (!entry.sameColumn && entry.right.col - entry.left.col === 1) {
      const key = `${entry.left.col}:${entry.rightId}`;
      fanIn.set(key, (fanIn.get(key) ?? 0) + 1);
    }
  }

  const shapes = [];
  for (const entry of plan) {
    const { edge, left, right, leftId, rightId, forward, sameColumn, tie, leftSide, rightSide } = entry;
    const offLeft = offsets.get(`${leftSide}|${edge.key}`) ?? 0;
    const offRight = offsets.get(`${rightSide}|${edge.key}`) ?? 0;
    const arrowAtRight = edge.arrow && forward;
    const arrowAtLeft = edge.arrow && !forward;
    const shape = { entry, parts: [], start: null, end: null, mid: null, kind: '', ys: 0, ye: 0, arrowAtRight, arrowAtLeft };
    shapes.push(shape);

    if (tie) {
      // Straight down from the upper card to the lower one.
      const x = left.x + left.w / 2 + offLeft;
      shape.start = { x, y: left.y + left.h };
      shape.end = { x: right.x + right.w / 2 + offRight, y: right.y };
      shape.kind = 'tie';
      continue;
    }
    const ys = left.y + left.h / 2 + offLeft;
    const ye = right.y + right.h / 2 + offRight;
    shape.ys = ys;
    shape.ye = ye;
    if (sameColumn) {
      shape.start = { x: left.x + left.w + (arrowAtLeft ? ARROW : 0), y: ys };
      shape.end = { x: right.x + right.w + (arrowAtRight ? ARROW : 0), y: ye };
      shape.kind = 'bracket';
      continue;
    }
    const start = { x: left.x + left.w + (arrowAtLeft ? ARROW : 0), y: ys };
    const end = { x: right.x - (arrowAtRight ? ARROW : 0), y: ye };
    shape.start = start;
    shape.end = end;
    const span = right.col - left.col;
    if (span === 1) {
      shape.kind = 'direct';
      if (Math.abs(ys - ye) < 0.5) shape.parts.push({ line: end });
      else addBend(shape, start, end, left.col, (fanIn.get(`${left.col}:${rightId}`) ?? 0) > 1 ? `t${rightId}` : `s${leftId}`);
      continue;
    }
    const xa = left.x + left.w + colGap; // where the gap after the left card ends
    const xb = right.x - colGap; // where the gap before the right card starts
    const firstMiddle = left.col + 1;
    const lastMiddle = right.col - 1;
    if (rowFree(firstMiddle, lastMiddle, ys)) {
      // Level along the left card's row, one bend just before the right card.
      shape.kind = 'level-out';
      if (Math.abs(ys - ye) < 0.5) shape.parts.push({ line: end });
      else {
        const turn = { x: xb, y: ys };
        shape.parts.push({ line: turn });
        addBend(shape, turn, end, right.col - 1, `t${rightId}`);
      }
      shape.mid = { x: (start.x + xb) / 2, y: ys };
    } else if (rowFree(firstMiddle, lastMiddle, ye)) {
      // One bend right after the left card, then level along the right card's row.
      shape.kind = 'level-in';
      const turn = { x: xa, y: ye };
      addBend(shape, start, turn, left.col, `s${leftId}`);
      shape.parts.push({ line: end });
      shape.mid = { x: (xa + end.x) / 2, y: ye };
    } else {
      shape.kind = 'channel';
      const channel = pickChannel(ys, ye);
      const yc = trackY(channel, trackOf(channel, xa, xb, forward ? edge.to : edge.from));
      const down = { x: xa, y: yc };
      const up = { x: xb, y: yc };
      addBend(shape, start, down, left.col, `s${leftId}`);
      shape.parts.push({ line: up });
      addBend(shape, up, end, right.col - 1, `t${rightId}`);
      shape.mid = { x: (xa + xb) / 2, y: yc };
    }
  }

  // ---- Second pass: tall bends that share a gap turn at different places ----------------------
  for (const list of bends.values()) {
    const groups = new Map();
    for (const bend of list) {
      const top = Math.min(bend.from.y, bend.to.y);
      const bottom = Math.max(bend.from.y, bend.to.y);
      const group = groups.get(bend.group);
      if (!group) groups.set(bend.group, { key: bend.group, top, bottom, bends: [bend], track: 0 });
      else {
        group.top = Math.min(group.top, top);
        group.bottom = Math.max(group.bottom, bottom);
        group.bends.push(bend);
      }
    }
    const ordered = [...groups.values()].sort((a, b) => a.top - b.top || b.bottom - a.bottom || (a.key < b.key ? -1 : 1));
    let used = 1;
    const placed = [];
    for (const group of ordered) {
      const taken = new Set();
      for (const other of placed) if (other.top < group.bottom - 6 && group.top < other.bottom - 6) taken.add(other.track);
      let track = 0;
      while (taken.has(track) && track < MAX_TRACKS - 1) track++;
      group.track = track;
      used = Math.max(used, track + 1);
      placed.push(group);
    }
    if (used === 1) continue;
    for (const group of ordered) {
      for (const bend of group.bends) {
        const x0 = Math.min(bend.from.x, bend.to.x) + GAP_PAD;
        const x1 = Math.max(bend.from.x, bend.to.x) - GAP_PAD;
        bend.at = x0 + ((x1 - x0) * (group.track + 0.5)) / used;
      }
    }
  }

  // ---- Third pass: paths -----------------------------------------------------------------------
  const routes = new Map();
  const farEnds = [];
  for (const shape of shapes) {
    const { entry, start, end, kind, ys, ye, arrowAtRight, arrowAtLeft } = shape;
    const { edge, left, right, forward, sameColumn } = entry;
    const segments = [];
    let mid = shape.mid;
    let head = '';
    let nearFrom;
    let nearTo;

    if (kind === 'tie') {
      if (Math.abs(start.x - end.x) < 0.5) segments.push([end.x, end.y]);
      else {
        const half = (end.y - start.y) / 2;
        segments.push([start.x, start.y + half, end.x, end.y - half, end.x, end.y]);
      }
      mid = { x: (start.x + end.x) / 2, y: (start.y + end.y) / 2 };
      nearFrom = nearTo = { x: round(mid.x + LABEL_GAP + 4), y: round(mid.y), align: 'start' };
    } else {
      if (kind === 'bracket') {
        const bulge = Math.max(24, Math.min(colGap - 16, 20 + Math.abs(ye - ys) * 0.12));
        const s = [start.x + bulge, start.y, end.x + bulge, end.y, end.x, end.y];
        segments.push(s);
        mid = cubicMid(start, s);
      } else {
        let at = start;
        for (const part of shape.parts) {
          if (part.line) {
            segments.push([part.line.x, part.line.y]);
            at = part.line;
          } else {
            const s = sCurve(part.from, part.to, part.at);
            segments.push(s);
            if (!mid && shape.parts.length === 1) mid = cubicMid(part.from, s);
            at = part.to;
          }
        }
        if (!mid) mid = { x: (start.x + at.x) / 2, y: (start.y + at.y) / 2 };
      }
      if (arrowAtRight) head = sameColumn ? arrowHead(right.x + right.w, ye, 1) : arrowHead(right.x, ye, -1);
      else if (arrowAtLeft) head = arrowHead(left.x + left.w, ys, 1);
      // Where a label that names the edge can sit: just outside the card at either end.
      const anchor = (atLeftCard) => {
        if (sameColumn || atLeftCard) {
          const card = sameColumn && !atLeftCard ? right : left;
          const y = sameColumn && !atLeftCard ? ye : ys;
          return { x: round(card.x + card.w + LABEL_GAP + (sameColumn ? 6 : 0)), y: round(y), align: 'start' };
        }
        return { x: round(right.x - LABEL_GAP - (arrowAtRight ? ARROW : 0)), y: round(ye), align: 'end' };
      };
      nearFrom = anchor(forward);
      nearTo = anchor(!forward);
    }

    // The path is stored in reading direction, so a moving mark runs the way the work flows.
    const drawn = forward ? { start, segments } : reversed(start, segments);
    let x0 = Math.min(start.x, end.x);
    let x1 = Math.max(start.x, end.x);
    let y0 = Math.min(start.y, end.y);
    let y1 = Math.max(start.y, end.y);
    for (const s of segments) {
      for (let i = 0; i < s.length; i += 2) {
        if (s[i] < x0) x0 = s[i];
        if (s[i] > x1) x1 = s[i];
        if (s[i + 1] < y0) y0 = s[i + 1];
        if (s[i + 1] > y1) y1 = s[i + 1];
      }
    }
    const far = kind !== 'tie' && (y1 - y0 > FAR_Y || x1 - x0 > FAR_X);
    if (far) {
      const a = drawn.start;
      const last = drawn.segments[drawn.segments.length - 1];
      const b = { x: last[last.length - 2], y: last[last.length - 1] };
      // Which way the edge leaves the first card and arrives at the second.
      farEnds.push({ key: edge.key, a, b, out: sameColumn || forward ? 1 : -1, back: sameColumn ? 1 : forward ? -1 : 1, sideA: forward ? entry.leftSide : entry.rightSide, sideB: forward ? entry.rightSide : entry.leftSide });
    }
    routes.set(edge.key, {
      d: pathString(drawn.start, drawn.segments),
      head,
      mid: { x: round(mid.x), y: round(mid.y) },
      nearFrom,
      nearTo,
      box: { x0: x0 - 6, y0: y0 - 6, x1: x1 + 6, y1: y1 + 6 },
      kind,
      far,
      stub: null,
    });
  }

  // Stubs of far edges: where several leave one side of a card, each reaches a little further
  // than the one above it, so the numbers at their ends stand side by side instead of on top of
  // each other.
  const slots = new Map(); // side -> [{ end, y }]
  for (const end of farEnds) {
    for (const [side, y, which] of [[end.sideA, end.a.y, 'a'], [end.sideB, end.b.y, 'b']]) {
      if (!slots.has(side)) slots.set(side, []);
      slots.get(side).push({ end, y, which });
    }
  }
  for (const list of slots.values()) {
    list.sort((p, q) => p.y - q.y || (p.end.key < q.end.key ? -1 : 1));
    list.forEach((item, i) => (item.end[item.which === 'a' ? 'slotA' : 'slotB'] = Math.min(i, 4)));
  }
  for (const end of farEnds) {
    const { a, b, out, back } = end;
    const reachA = STUB + end.slotA * STUB_STEP;
    const reachB = STUB + end.slotB * STUB_STEP;
    const boxAround = (p, dir, reach) => ({ x0: Math.min(p.x, p.x + dir * (reach + 60)) - 6, y0: p.y - 12, x1: Math.max(p.x, p.x + dir * (reach + 60)) + 6, y1: p.y + 12 });
    routes.get(end.key).stub = {
      d: `M${round(a.x)} ${round(a.y)}L${round(a.x + out * reachA)} ${round(a.y)}M${round(b.x + back * reachB)} ${round(b.y)}L${round(b.x)} ${round(b.y)}`,
      tagFrom: { x: round(a.x + out * (reachA + 3)), y: round(a.y), align: out > 0 ? 'start' : 'end' },
      tagTo: { x: round(b.x + back * (reachB + 3)), y: round(b.y), align: back > 0 ? 'start' : 'end' },
      boxes: [boxAround(a, out, reachA), boxAround(b, back, reachB)],
    };
  }
  return routes;
}

/** A single curve between two free points, level at both ends. For layouts that place their own ports. */
export function curveBetween(from, to, options = {}) {
  const arrow = options.arrow ? ARROW : 0;
  const dir = to.x >= from.x ? 1 : -1;
  const end = { x: to.x - dir * arrow, y: to.y };
  let d;
  let mid;
  if (Math.abs(from.y - to.y) < 0.5) {
    d = pathString(from, [[end.x, end.y]]);
    mid = { x: (from.x + end.x) / 2, y: from.y };
  } else {
    // `at`: where the curve stands upright between its two level ends (default: half way).
    const s = sCurve(from, end, options.at ?? (from.x + end.x) / 2);
    d = pathString(from, [s]);
    mid = cubicMid(from, s);
  }
  return {
    d,
    head: options.arrow ? arrowHead(to.x, to.y, -dir) : '',
    mid: { x: round(mid.x), y: round(mid.y) },
    box: {
      x0: Math.min(from.x, to.x) - 6,
      y0: Math.min(from.y, to.y) - 6,
      x1: Math.max(from.x, to.x) + 6,
      y1: Math.max(from.y, to.y) + 6,
    },
  };
}

/** A curve that leaves and arrives upright, for links drawn above and below a card. */
/**
 * A quarter turn: leaves `from` level and arrives at `to` upright. The curve stays inside the
 * box its two ends span, so nothing beyond either end is ever crossed.
 */
export function elbowCurve(from, to) {
  const s = [from.x + (to.x - from.x) * 0.62, from.y, to.x, from.y + (to.y - from.y) * 0.38, to.x, to.y];
  const mid = cubicMid(from, s);
  return {
    d: pathString(from, [s]),
    head: '',
    mid: { x: round(mid.x), y: round(mid.y) },
    box: {
      x0: Math.min(from.x, to.x) - 6,
      y0: Math.min(from.y, to.y) - 6,
      x1: Math.max(from.x, to.x) + 6,
      y1: Math.max(from.y, to.y) + 6,
    },
  };
}

export function uprightCurve(from, to) {
  const half = (to.y - from.y) / 2;
  const s = [from.x, from.y + half, to.x, to.y - half, to.x, to.y];
  const mid = cubicMid(from, s);
  return {
    d: pathString(from, [s]),
    head: '',
    mid: { x: round(mid.x), y: round(mid.y) },
    box: {
      x0: Math.min(from.x, to.x) - 6,
      y0: Math.min(from.y, to.y) - 6,
      x1: Math.max(from.x, to.x) + 6,
      y1: Math.max(from.y, to.y) + 6,
    },
  };
}
