// One record and its neighbours, each kind of neighbour always in the same place. Pure: no DOM.
//
//   conflicts        part of          related
//
//   needs first   +-----------+     unblocks
//   came from     |  record   |     led to
//   replaces      +-----------+     replaced by
//
//                    contains
//
// Left is what the record needs before it, right is what comes after it: the same direction
// as the project map. Above is what it belongs to, below is what it contains. The two corners
// on top hold what is merely connected: no order, no arrows.

import { otherEnd } from './model.js';
import { curveBetween, uprightCurve } from './routing.js';

export const FOCUS_METRICS = Object.freeze({
  centerW: 348,
  centerH: 136,
  nodeW: 228,
  nodeH: 68,
  noteH: 20, // a link's note, under the card it belongs to
  sideGap: 128,
  rowGap: 12,
  captionH: 30,
  groupGap: 20,
  bandGap: 58,
  zonePad: 12,
  moreH: 30,
  margin: 28,
  cap: 4, // cards a group shows before it folds the rest behind "+n more"
  portStep: 24,
});

/** Group keys in the order a neighbour with several relations is filed: the first one wins. */
export const FOCUS_GROUPS = [
  'needs', // depends_on, the record is the dependent
  'unblocks', // depends_on, the record is the prerequisite
  'cameFrom', // derived_from, the record is the product
  'ledTo', // derived_from, the record is the origin
  'replaces', // supersedes, the record is the newer one
  'replacedBy', // supersedes, the record is the replaced one
  'partOf',
  'contains',
  'conflicts', // conflicts_with, and two agents on the same files
  'related',
];

const SIDE = {
  needs: 'left',
  cameFrom: 'left',
  replaces: 'left',
  unblocks: 'right',
  ledTo: 'right',
  replacedBy: 'right',
  partOf: 'top',
  contains: 'bottom',
  conflicts: 'topLeft',
  related: 'topRight',
};

const STATE_ORDER = { doing: 0, blocked: 1, ready: 2, open: 3, done: 4, superseded: 5, dropped: 6 };

/** The group a link puts the other record in, seen from `id`. */
export function focusGroupOf(edge, id) {
  const isFrom = edge.from === id;
  switch (edge.relation) {
    case 'depends_on':
      return isFrom ? 'unblocks' : 'needs';
    case 'derived_from':
      return isFrom ? 'ledTo' : 'cameFrom';
    case 'supersedes':
      return isFrom ? 'replacedBy' : 'replaces';
    case 'part_of':
      return isFrom ? 'contains' : 'partOf';
    case 'relates_to':
      return 'related';
    default:
      return 'conflicts';
  }
}

/** The relation whose legend entry hides a group. */
function relationOfGroup(key) {
  if (key === 'needs' || key === 'unblocks') return 'depends_on';
  if (key === 'cameFrom' || key === 'ledTo') return 'derived_from';
  if (key === 'replaces' || key === 'replacedBy') return 'supersedes';
  if (key === 'partOf' || key === 'contains') return 'part_of';
  if (key === 'related') return 'relates_to';
  return 'conflicts_with';
}

/**
 * model:   from buildModel
 * focusId: the record in the centre
 * options: { metrics?, hiddenRelations?, expanded?: Iterable<groupKey> }
 */
export function layoutFocus(model, focusId, options = {}) {
  const M = { ...FOCUS_METRICS, ...(options.metrics ?? {}) };
  const hidden = new Set(options.hiddenRelations ?? []);
  const expanded = new Set(options.expanded ?? []);
  const center = model.byId.get(focusId);
  if (!center) return { mode: 'focus', missing: true, width: 0, height: 0, nodes: [], edges: [], captions: [], zones: [], more: [], groups: [], lanes: [] };

  // File every neighbour under one group; further relations to the same record are kept as "also".
  const filed = new Map(); // other id -> { id, group, also: [], edges: [] }
  const sortedEdges = center.edges
    .map((edge) => ({ edge, group: focusGroupOf(edge, focusId) }))
    .filter(({ group }) => !hidden.has(relationOfGroup(group)))
    .sort((a, b) => FOCUS_GROUPS.indexOf(a.group) - FOCUS_GROUPS.indexOf(b.group) || (a.edge.key < b.edge.key ? -1 : 1));
  for (const { edge, group } of sortedEdges) {
    const other = otherEnd(edge, focusId);
    if (!filed.has(other)) filed.set(other, { id: other, group, also: [], edges: [edge], note: edge.note });
    else {
      const entry = filed.get(other);
      if (!entry.also.includes(group) && group !== entry.group) entry.also.push(group);
      entry.edges.push(edge);
      if (!entry.note) entry.note = edge.note;
    }
  }
  const members = new Map(FOCUS_GROUPS.map((key) => [key, []]));
  for (const entry of filed.values()) members.get(entry.group).push(entry);
  for (const list of members.values()) {
    list.sort((a, b) => {
      const sa = STATE_ORDER[model.byId.get(a.id).state] ?? 9;
      const sb = STATE_ORDER[model.byId.get(b.id).state] ?? 9;
      return sa - sb || a.id - b.id;
    });
  }

  const nodes = [];
  const captions = [];
  const zones = [];
  const more = [];
  const groups = [];
  const cx0 = -M.centerW / 2;
  const cy0 = -M.centerH / 2;
  nodes.push({ id: focusId, x: cx0, y: cy0, w: M.centerW, h: M.centerH, role: 'center', group: null, also: [], note: '' });

  const shownOf = (key) => {
    const list = members.get(key);
    if (expanded.has(key) || list.length <= M.cap + 1) return { list, rest: 0 };
    return { list: list.slice(0, M.cap), rest: list.length - M.cap };
  };
  const itemHeight = (entry) => M.nodeH + (entry.note ? M.noteH : 0);

  // A column of cards under one caption. Returns its height.
  const columnHeight = (key) => {
    const { list, rest } = shownOf(key);
    if (!list.length) return 0;
    let h = M.captionH;
    list.forEach((entry, i) => (h += itemHeight(entry) + (i ? M.rowGap : 0)));
    if (rest) h += M.rowGap + M.moreH;
    return h;
  };
  const placeColumn = (key, x, y, align) => {
    const { list, rest } = shownOf(key);
    if (!list.length) return y;
    const top = y;
    captions.push({ key, x, y, w: M.nodeW, h: M.captionH, align, count: members.get(key).length });
    y += M.captionH;
    list.forEach((entry, i) => {
      if (i) y += M.rowGap;
      nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: key, also: entry.also, note: entry.note });
      y += itemHeight(entry);
    });
    if (rest) {
      y += M.rowGap;
      more.push({ key, x, y, w: M.nodeW, h: M.moreH, count: rest });
      y += M.moreH;
    }
    groups.push({ key, side: SIDE[key], x, y: top, w: M.nodeW, h: y - top, count: members.get(key).length });
    return y;
  };

  // Left and right: stacks centred on the middle of the record.
  const sides = { left: ['needs', 'cameFrom', 'replaces'], right: ['unblocks', 'ledTo', 'replacedBy'] };
  const extent = {};
  for (const side of ['left', 'right']) {
    const keys = sides[side].filter((key) => members.get(key).length);
    let total = 0;
    keys.forEach((key, i) => (total += columnHeight(key) + (i ? M.groupGap : 0)));
    const x = side === 'left' ? cx0 - M.sideGap - M.nodeW : cx0 + M.centerW + M.sideGap;
    // The caption sits above the first card, so centre the cards rather than the caption.
    let y = -total / 2 - (keys.length ? M.captionH / 2 : 0);
    const top = y;
    keys.forEach((key, i) => {
      if (i) y += M.groupGap;
      y = placeColumn(key, x, y, side === 'left' ? 'start' : 'start');
    });
    extent[side] = { x, top: keys.length ? top : cy0, bottom: keys.length ? y : cy0 + M.centerH, any: keys.length > 0 };
  }

  // Above: what the record is part of, side by side.
  let aboveTop = cy0;
  {
    const { list, rest } = shownOf('partOf');
    if (list.length) {
      const perRow = Math.min(list.length, 2);
      const rows = Math.ceil(list.length / perRow);
      const rowH = M.nodeH;
      const blockH = rows * rowH + (rows - 1) * M.rowGap + (rest ? M.rowGap + M.moreH : 0);
      const top = cy0 - M.bandGap - blockH;
      const widthOf = (n) => n * M.nodeW + (n - 1) * 16;
      captions.push({ key: 'partOf', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: M.captionH, align: 'center', count: members.get('partOf').length });
      list.forEach((entry, i) => {
        const inRow = Math.min(perRow, list.length - Math.floor(i / perRow) * perRow);
        const x = -widthOf(inRow) / 2 + (i % perRow) * (M.nodeW + 16);
        const y = top + Math.floor(i / perRow) * (rowH + M.rowGap);
        nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: 'partOf', also: entry.also, note: '' });
      });
      if (rest) more.push({ key: 'partOf', x: -M.nodeW / 2, y: top + rows * rowH + rows * M.rowGap, w: M.nodeW, h: M.moreH, count: rest });
      groups.push({ key: 'partOf', side: 'top', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: blockH + M.captionH, count: members.get('partOf').length });
      aboveTop = top - M.captionH;
    }
  }

  // Below: what it contains, as a grid.
  {
    const { list, rest } = shownOf('contains');
    if (list.length) {
      const perRow = list.length === 1 ? 1 : 2;
      const widthOf = (n) => n * M.nodeW + (n - 1) * 16;
      const top = cy0 + M.centerH + M.bandGap;
      captions.push({ key: 'contains', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: M.captionH, align: 'center', count: members.get('contains').length });
      let bottom = top;
      list.forEach((entry, i) => {
        const x = -widthOf(perRow) / 2 + (i % perRow) * (M.nodeW + 16);
        const y = top + Math.floor(i / perRow) * (M.nodeH + M.rowGap);
        nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: 'contains', also: entry.also, note: '' });
        bottom = Math.max(bottom, y + M.nodeH);
      });
      if (rest) {
        more.push({ key: 'contains', x: -M.nodeW / 2, y: bottom + M.rowGap, w: M.nodeW, h: M.moreH, count: rest });
        bottom += M.rowGap + M.moreH;
      }
      groups.push({ key: 'contains', side: 'bottom', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: bottom - top + M.captionH, count: members.get('contains').length });
    }
  }

  // The two corners on top: what is connected without an order. Each sits in a box of its own.
  for (const key of ['conflicts', 'related']) {
    const { list } = shownOf(key);
    if (!list.length) continue;
    const left = key === 'conflicts';
    const side = left ? extent.left : extent.right;
    const h = columnHeight(key);
    const floor = Math.min(side.any ? side.top - M.groupGap - M.zonePad : Infinity, cy0 - M.bandGap) - M.zonePad;
    const x = side.x;
    const y = floor - h;
    placeColumn(key, x, y, 'start');
    zones.push({ key, x: x - M.zonePad, y: y - M.zonePad + 4, w: M.nodeW + 2 * M.zonePad, h: h + 2 * M.zonePad - 4 });
  }

  // ---- Edges ---------------------------------------------------------------------------------
  const rect = new Map(nodes.map((node) => [node.id, node]));
  const c = rect.get(focusId);
  const edges = [];
  const portsLeft = sides.left.filter((key) => groups.some((g) => g.key === key));
  const portsRight = sides.right.filter((key) => groups.some((g) => g.key === key));
  const portY = (keys, key) => (keys.indexOf(key) - (keys.length - 1) / 2) * M.portStep;
  const zoneOf = new Map(zones.map((zone) => [zone.key, zone]));
  const zoneDrawn = new Set();

  for (const entry of filed.values()) {
    const node = rect.get(entry.id);
    for (const edge of entry.edges) {
      const group = focusGroupOf(edge, focusId);
      const base = {
        key: edge.key,
        linkId: edge.linkId,
        relation: edge.relation,
        from: edge.from,
        to: edge.to,
        flow: edge.flow,
        blocking: edge.blocking,
        open: edge.open,
        note: edge.note,
        paths: edge.paths,
        backward: false,
        quiet: false,
        group,
        implied: true,
        d: '',
        head: '',
        mid: null,
        nearFrom: null,
        nearTo: null,
        box: null,
      };
      // A folded neighbour, or a further relation to a record already drawn elsewhere: no line.
      if (!node || group !== entry.group) {
        edges.push(base);
        continue;
      }
      let route = null;
      if (SIDE[group] === 'left') {
        route = curveBetween({ x: node.x + node.w, y: node.y + M.nodeH / 2 }, { x: c.x, y: portY(portsLeft, group) }, { arrow: true });
      } else if (SIDE[group] === 'right') {
        route = curveBetween({ x: c.x + c.w, y: portY(portsRight, group) }, { x: node.x, y: node.y + M.nodeH / 2 }, { arrow: true });
      } else if (group === 'partOf') {
        route = uprightCurve({ x: node.x + node.w / 2, y: node.y + node.h }, { x: Math.max(c.x + 40, Math.min(c.x + c.w - 40, node.x + node.w / 2)), y: c.y });
      } else if (group === 'contains') {
        route = uprightCurve({ x: Math.max(c.x + 40, Math.min(c.x + c.w - 40, node.x + node.w / 2)), y: c.y + c.h }, { x: node.x + node.w / 2, y: node.y });
      } else if (!zoneDrawn.has(group)) {
        // One line to the box, whatever it holds.
        const zone = zoneOf.get(group);
        zoneDrawn.add(group);
        const fromX = group === 'conflicts' ? c.x + c.w * 0.14 : c.x + c.w * 0.86;
        const toX = group === 'conflicts' ? zone.x + zone.w - 34 : zone.x + 34;
        route = uprightCurve({ x: toX, y: zone.y + zone.h }, { x: fromX, y: c.y });
        route.toZone = true;
      }
      if (route) Object.assign(base, route, { implied: false });
      edges.push(base);
    }
  }

  // Move everything so the picture starts at the margin.
  let x0 = Infinity;
  let y0 = Infinity;
  let x1 = -Infinity;
  let y1 = -Infinity;
  const grow = (r) => {
    x0 = Math.min(x0, r.x);
    y0 = Math.min(y0, r.y);
    x1 = Math.max(x1, r.x + r.w);
    y1 = Math.max(y1, r.y + r.h);
  };
  nodes.forEach((node) => grow({ ...node, h: node.h + (node.note ? M.noteH : 0) }));
  captions.forEach(grow);
  zones.forEach(grow);
  more.forEach(grow);
  const dx = M.margin - x0;
  const dy = M.margin - y0;
  const shift = (r) => {
    r.x += dx;
    r.y += dy;
  };
  nodes.forEach(shift);
  captions.forEach(shift);
  zones.forEach(shift);
  more.forEach(shift);
  groups.forEach(shift);
  for (const edge of edges) {
    if (edge.implied) continue;
    edge.d = shiftPath(edge.d, dx, dy);
    edge.head = shiftPath(edge.head, dx, dy);
    edge.mid = { x: edge.mid.x + dx, y: edge.mid.y + dy };
    edge.box = { x0: edge.box.x0 + dx, y0: edge.box.y0 + dy, x1: edge.box.x1 + dx, y1: edge.box.y1 + dy };
  }

  return {
    mode: 'focus',
    focusId,
    width: x1 - x0 + 2 * M.margin,
    height: y1 - y0 + 2 * M.margin,
    nodes,
    edges,
    captions,
    zones,
    more,
    groups,
    lanes: [],
    metrics: M,
    aboveTop: aboveTop + dy,
  };
}

// Paths here are made of absolute coordinates only, so moving one is adding to each pair.
function shiftPath(d, dx, dy) {
  if (!d) return d;
  let even = true;
  return d.replace(/-?\d+(\.\d+)?/g, (number) => {
    const value = Number(number) + (even ? dx : dy);
    even = !even;
    return String(Math.round(value * 10) / 10);
  });
}
