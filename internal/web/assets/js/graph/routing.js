// Edge geometry for cards on a column grid. Pure: no DOM.
//
// Cards sit in columns with a free gap between columns, and in rows with a free gap between
// rows. An edge leaves the right side of the left card and enters the left side of the right
// card. It bends only inside the gaps between columns and runs level only where no card is in
// the way (along a free row, or in the gap between two rows), so it never passes under a card.

const ARROW = 9; // length of an arrowhead
const HALF = 4.6; // half its height
const CLEAR = 5; // room kept between a level run and the cards above and below it
const TRACK = 4.5; // distance between two runs that share a gap between rows
const LABEL_GAP = 8; // from a card's edge to a label that names the edge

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

// An S-curve between two points that are level at both ends.
function sCurve(from, to) {
  const half = (to.x - from.x) / 2;
  return [from.x + half, from.y, to.x - half, to.y, to.x, to.y];
}

/**
 * Routes every edge.
 *
 * rects: Map id -> { x, y, w, h, col }
 * edges: [{ key, from, to, arrow }], `from` to `to` is the direction the edge is read in
 * grid:  { colGap }
 * Returns Map key -> { d, head, mid, nearFrom, nearTo, box: { x0, y0, x1, y1 }, kind }
 *   head: the arrowhead as a path string, or ''
 */
export function routeEdges(rects, edges, grid) {
  const colGap = grid.colGap;

  // Where cards are, column by column, and the level bands that are free in every column.
  const columns = new Map();
  const all = [];
  for (const rect of rects.values()) {
    if (!columns.has(rect.col)) columns.set(rect.col, []);
    columns.get(rect.col).push([rect.y, rect.y + rect.h]);
    all.push([rect.y - CLEAR, rect.y + rect.h + CLEAR]);
  }
  for (const list of columns.values()) list.sort((a, b) => a[0] - b[0]);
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

  // Ports: the edges on one side of a card are spread along it, ordered by where they lead.
  const sides = new Map(); // `${id}:L|R` -> [{ key, y, x }]
  const plan = [];
  for (const edge of edges) {
    const a = rects.get(edge.from);
    const b = rects.get(edge.to);
    if (!a || !b) continue;
    const sameColumn = a.col === b.col;
    const forward = a.col < b.col || (sameColumn && a.y <= b.y);
    const left = forward ? a : b;
    const right = forward ? b : a;
    const leftId = forward ? edge.from : edge.to;
    const rightId = forward ? edge.to : edge.from;
    const entry = { edge, left, right, forward, sameColumn, leftSide: `${leftId}:R`, rightSide: sameColumn ? `${rightId}:R` : `${rightId}:L` };
    plan.push(entry);
    for (const [side, other] of [[entry.leftSide, right], [entry.rightSide, left]]) {
      if (!sides.has(side)) sides.set(side, []);
      sides.get(side).push({ key: edge.key, y: other.y, x: other.x });
    }
  }
  const offsets = new Map(); // `${side}|${key}` -> dy
  for (const [side, list] of sides) {
    list.sort((p, q) => p.y - q.y || p.x - q.x || (p.key < q.key ? -1 : p.key > q.key ? 1 : 0));
    const id = Number(side.slice(0, side.indexOf(':')));
    const height = rects.get(id).h;
    const step = list.length > 1 ? Math.min(11, (height - 24) / (list.length - 1)) : 0;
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

  const routes = new Map();
  for (const { edge, left, right, forward, sameColumn, leftSide, rightSide } of plan) {
    const ys = left.y + left.h / 2 + (offsets.get(`${leftSide}|${edge.key}`) ?? 0);
    const ye = right.y + right.h / 2 + (offsets.get(`${rightSide}|${edge.key}`) ?? 0);
    const arrowAtRight = edge.arrow && forward;
    const arrowAtLeft = edge.arrow && !forward;
    let start;
    let end;
    const segments = [];
    let mid;
    let kind;

    if (sameColumn) {
      // Two cards in one column: a bracket through the gap on their right.
      start = { x: left.x + left.w + (arrowAtLeft ? ARROW : 0), y: ys };
      end = { x: right.x + right.w + (arrowAtRight ? ARROW : 0), y: ye };
      const bulge = Math.max(24, Math.min(colGap - 16, 20 + Math.abs(ye - ys) * 0.12));
      const s = [start.x + bulge, start.y, end.x + bulge, end.y, end.x, end.y];
      segments.push(s);
      mid = cubicMid(start, s);
      kind = 'bracket';
    } else {
      start = { x: left.x + left.w + (arrowAtLeft ? ARROW : 0), y: ys };
      end = { x: right.x - (arrowAtRight ? ARROW : 0), y: ye };
      const span = right.col - left.col;
      if (span === 1) {
        if (Math.abs(ys - ye) < 0.5) {
          segments.push([end.x, end.y]);
          mid = { x: (start.x + end.x) / 2, y: ys };
        } else {
          const s = sCurve(start, end);
          segments.push(s);
          mid = cubicMid(start, s);
        }
        kind = 'direct';
      } else {
        const xa = left.x + left.w + colGap; // where the gap after the left card ends
        const xb = right.x - colGap; // where the gap before the right card starts
        const firstMiddle = left.col + 1;
        const lastMiddle = right.col - 1;
        if (rowFree(firstMiddle, lastMiddle, ys)) {
          // Level along the left card's row, one bend just before the right card.
          const turn = { x: xb, y: ys };
          if (Math.abs(ys - ye) < 0.5) segments.push([end.x, end.y]);
          else segments.push([turn.x, turn.y], sCurve(turn, end));
          mid = { x: (start.x + xb) / 2, y: ys };
          kind = 'level-out';
        } else if (rowFree(firstMiddle, lastMiddle, ye)) {
          // One bend right after the left card, then level along the right card's row.
          const turn = { x: xa, y: ye };
          segments.push(sCurve(start, turn), [end.x, end.y]);
          mid = { x: (xa + end.x) / 2, y: ye };
          kind = 'level-in';
        } else {
          const channel = pickChannel(ys, ye);
          const track = trackOf(channel, xa, xb, forward ? edge.to : edge.from);
          const yc = trackY(channel, track);
          const down = { x: xa, y: yc };
          const up = { x: xb, y: yc };
          segments.push(sCurve(start, down), [up.x, up.y], sCurve(up, end));
          mid = { x: (xa + xb) / 2, y: yc };
          kind = 'channel';
        }
      }
    }

    let head = '';
    if (arrowAtRight) {
      // In a bracket the edge arrives from the right, everywhere else from the left.
      const tip = sameColumn ? right.x + right.w : right.x;
      const back = sameColumn ? 1 : -1; // the side of the tip the base lies on
      head = `M${round(tip + back * 0.5)} ${round(ye)}L${round(tip + back * (ARROW + 1))} ${round(ye - HALF)}L${round(tip + back * (ARROW + 1))} ${round(ye + HALF)}Z`;
    } else if (arrowAtLeft) {
      const tip = left.x + left.w;
      head = `M${round(tip + 0.5)} ${round(ys)}L${round(tip + ARROW + 1)} ${round(ys - HALF)}L${round(tip + ARROW + 1)} ${round(ys + HALF)}Z`;
    }

    // The path is stored in reading direction, so a moving dash runs the way the work flows.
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
    // Where a label that names the edge can sit: just outside the card at either end.
    const anchor = (atLeftCard) => {
      if (sameColumn || atLeftCard) {
        const card = sameColumn && !atLeftCard ? right : left;
        const y = sameColumn && !atLeftCard ? ye : ys;
        return { x: round(card.x + card.w + LABEL_GAP + (sameColumn ? 6 : 0)), y: round(y), align: 'start' };
      }
      return { x: round(right.x - LABEL_GAP - (arrowAtRight ? ARROW : 0)), y: round(ye), align: 'end' };
    };
    routes.set(edge.key, {
      d: pathString(drawn.start, drawn.segments),
      head,
      mid: { x: round(mid.x), y: round(mid.y) },
      nearFrom: anchor(forward),
      nearTo: anchor(!forward),
      box: { x0: x0 - 6, y0: y0 - 6, x1: x1 + 6, y1: y1 + 6 },
      kind,
    });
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
    const s = sCurve(from, end);
    d = pathString(from, [s]);
    mid = cubicMid(from, s);
  }
  const head = options.arrow
    ? `M${round(to.x - dir * 0.5)} ${round(to.y)}L${round(to.x - dir * (ARROW + 1))} ${round(to.y - HALF)}L${round(to.x - dir * (ARROW + 1))} ${round(to.y + HALF)}Z`
    : '';
  return {
    d,
    head,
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
export function uprightCurve(from, to) {
  const half = (to.y - from.y) / 2;
  const s = [from.x, from.y + half, to.x, to.y - half, to.x, to.y];
  return {
    d: pathString(from, [s]),
    head: '',
    mid: cubicMid(from, s),
    box: {
      x0: Math.min(from.x, to.x) - 6,
      y0: Math.min(from.y, to.y) - 6,
      x1: Math.max(from.x, to.x) + 6,
      y1: Math.max(from.y, to.y) + 6,
    },
  };
}
