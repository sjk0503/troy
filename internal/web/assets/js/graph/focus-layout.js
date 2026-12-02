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

import { displayWidth } from './headline.js';
import { otherEnd } from './model.js';
import { curveBetween, elbowCurve, uprightCurve } from './routing.js';

export const FOCUS_METRICS = Object.freeze({
  centerW: 348,
  centerH: 136,
  nodeW: 228,
  nodeH: 68,
  noteH: 20, // a link's note, under the card it belongs to
  noteLineH: 16, // what a second line of that note adds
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
  gridGap: 26, // between cards that sit side by side, so the signs on their corners do not touch
  hopW: 176, // a record one step further out, on the flow sides
  hopH: 28,
  hopGap: 56,
  hopCap: 2, // per neighbour; the rest is a count
  zoneExit: 22, // a corner box is left this far above its lower edge, on the side that faces the record
  zoneEntry: 24, // and its line arrives this far from the corner of the record
});

// The line under a neighbour is set small: about this many pixels for a Latin letter, twice
// that for a Hangul syllable (the units of headline.js).
const NOTE_UNIT = 5.7;
const NOTE_LABEL = 15; // units kept for the words that name a further relation, with their sign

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

const STATE_ORDER = { doing: 0, stopped: 1, blocked: 2, ready: 3, open: 4, done: 5, superseded: 6, dropped: 7 };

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
 * options: { metrics?, hiddenRelations?, expanded?: Iterable<groupKey>, secondHop?: boolean }
 *   secondHop: also show, small and to the far left and right, what the neighbours on the flow
 *   sides need first and lead to in turn. The caller decides whether there is room for it.
 */
export function layoutFocus(model, focusId, options = {}) {
  const M = { ...FOCUS_METRICS, ...(options.metrics ?? {}) };
  const hidden = new Set(options.hiddenRelations ?? []);
  const expanded = new Set(options.expanded ?? []);
  const center = model.byId.get(focusId);
  if (!center) return { mode: 'focus', missing: true, width: 0, height: 0, nodes: [], edges: [], captions: [], zones: [], more: [], hopMore: [], groups: [], lanes: [] };

  // File every neighbour under one group; further relations to the same record are kept as "also".
  const filed = new Map(); // other id -> { id, group, also: [], edges: [] }
  const sortedEdges = center.edges
    .map((edge) => ({ edge, group: focusGroupOf(edge, focusId) }))
    .filter(({ group }) => !hidden.has(relationOfGroup(group)))
    .sort((a, b) => FOCUS_GROUPS.indexOf(a.group) - FOCUS_GROUPS.indexOf(b.group) || (a.edge.key < b.edge.key ? -1 : 1));
  for (const { edge, group } of sortedEdges) {
    const other = otherEnd(edge, focusId);
    // `note` is the note of the link that files the neighbour; a further link shows its own.
    if (!filed.has(other)) filed.set(other, { id: other, group, also: [], edges: [edge], note: edge.note });
    else {
      const entry = filed.get(other);
      if (!entry.also.includes(group) && group !== entry.group) entry.also.push(group);
      entry.edges.push(edge);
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
  nodes.push({ id: focusId, x: cx0, y: cy0, w: M.centerW, h: M.centerH, role: 'center', group: null, also: [], note: '', ties: [] });

  // Below the record there is room for more cards than beside it.
  const shownOf = (key) => {
    const list = members.get(key);
    const cap = key === 'contains' ? M.cap * 2 : M.cap;
    if (expanded.has(key) || list.length <= cap + 1) return { list, rest: 0 };
    return { list: list.slice(0, cap), rest: list.length - cap };
  };
  // Links to the same record beyond the one that files it: shown as a line under its card.
  const tiesOf = (entry) =>
    entry.edges
      .filter((edge) => focusGroupOf(edge, focusId) !== entry.group)
      .map((edge) => ({ relation: edge.relation, from: edge.from, to: edge.to, note: edge.note, paths: edge.paths, open: edge.open }));
  // How many lines the line under a neighbour takes: none, one, or two when what it says is
  // too long for the width of a card. Whatever is longer still ends in an ellipsis.
  const noteLines = (entry) => {
    const ties = tiesOf(entry);
    if (!entry.note && !ties.length) return 0;
    let units = entry.note ? displayWidth(entry.note) : 0;
    for (const tie of ties) units += NOTE_LABEL + displayWidth(tie.note || (tie.paths ?? []).join(', ')) + 2;
    return units * NOTE_UNIT > M.nodeW - 18 ? 2 : 1;
  };
  const noteHeight = (lines) => (lines ? M.noteH + (lines - 1) * M.noteLineH : 0);
  const itemHeight = (entry) => M.nodeH + noteHeight(noteLines(entry));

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
      nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: key, also: entry.also, note: entry.note, ties: tiesOf(entry), noteLines: noteLines(entry) });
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
  {
    const { list, rest } = shownOf('partOf');
    if (list.length) {
      const perRow = Math.min(list.length, 2);
      const rows = Math.ceil(list.length / perRow);
      const rowH = M.nodeH;
      const blockH = rows * rowH + (rows - 1) * M.rowGap + (rest ? M.rowGap + M.moreH : 0);
      const top = cy0 - M.bandGap - blockH;
      const widthOf = (n) => n * M.nodeW + (n - 1) * M.gridGap;
      captions.push({ key: 'partOf', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: M.captionH, align: 'center', count: members.get('partOf').length });
      list.forEach((entry, i) => {
        const inRow = Math.min(perRow, list.length - Math.floor(i / perRow) * perRow);
        const x = -widthOf(inRow) / 2 + (i % perRow) * (M.nodeW + M.gridGap);
        const y = top + Math.floor(i / perRow) * (rowH + M.rowGap);
        nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: 'partOf', also: entry.also, note: '', ties: [] });
      });
      if (rest) more.push({ key: 'partOf', x: -M.nodeW / 2, y: top + rows * rowH + rows * M.rowGap, w: M.nodeW, h: M.moreH, count: rest });
      groups.push({ key: 'partOf', side: 'top', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: blockH + M.captionH, count: members.get('partOf').length });
    }
  }

  // Below: what it contains, as a grid.
  {
    const { list, rest } = shownOf('contains');
    if (list.length) {
      const perRow = list.length === 1 ? 1 : 2;
      const widthOf = (n) => n * M.nodeW + (n - 1) * M.gridGap;
      const top = cy0 + M.centerH + M.bandGap;
      captions.push({ key: 'contains', x: -widthOf(perRow) / 2, y: top - M.captionH, w: widthOf(perRow), h: M.captionH, align: 'center', count: members.get('contains').length });
      let bottom = top;
      list.forEach((entry, i) => {
        const x = -widthOf(perRow) / 2 + (i % perRow) * (M.nodeW + M.gridGap);
        const y = top + Math.floor(i / perRow) * (M.nodeH + M.rowGap);
        nodes.push({ id: entry.id, x, y, w: M.nodeW, h: M.nodeH, role: 'node', group: 'contains', also: entry.also, note: '', ties: [] });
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

  // One step further out on the flow sides: what a neighbour on the left needs first itself,
  // and what a neighbour on the right leads to. Small, so that the first step stays the picture.
  const hops = []; // { id, x, y, w, h, via, side, edge }
  const hopMore = [];
  if (options.secondHop) {
    const taken = new Set(nodes.map((node) => node.id));
    for (const side of ['left', 'right']) {
      const firstHop = nodes.filter((node) => node.group && SIDE[node.group] === side);
      for (const via of firstHop) {
        const further = [];
        for (const edge of model.byId.get(via.id).edges) {
          if (!edge.flow || hidden.has(edge.relation)) continue;
          const other = side === 'left' ? (edge.to === via.id ? edge.from : null) : edge.from === via.id ? edge.to : null;
          if (other == null || taken.has(other) || further.some((f) => f.id === other)) continue;
          further.push({ id: other, edge });
        }
        if (!further.length) continue;
        further.sort((a, b) => (STATE_ORDER[model.byId.get(a.id).state] ?? 9) - (STATE_ORDER[model.byId.get(b.id).state] ?? 9) || a.id - b.id);
        const shown = further.length <= M.hopCap ? further : further.slice(0, M.hopCap - 1);
        const rest = further.length - shown.length;
        const rows = shown.length + (rest ? 1 : 0);
        const gap = 6;
        const x = side === 'left' ? via.x - M.hopGap - M.hopW : via.x + via.w + M.hopGap;
        let y = via.y + (M.nodeH - (rows * M.hopH + (rows - 1) * gap)) / 2;
        for (const item of shown) {
          taken.add(item.id);
          hops.push({ id: item.id, x, y, w: M.hopW, h: M.hopH, via: via.id, side, edge: item.edge });
          y += M.hopH + gap;
        }
        if (rest) hopMore.push({ via: via.id, side, x, y, w: M.hopW, h: M.hopH, count: rest });
      }
    }
    for (const hop of hops) nodes.push({ id: hop.id, x: hop.x, y: hop.y, w: hop.w, h: hop.h, role: 'hop', group: null, via: hop.via, also: [], note: '', ties: [] });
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
  nodes.forEach((node) => grow({ x: node.x, y: node.y, w: node.w, h: node.h + noteHeight(node.noteLines ?? 0) }));
  captions.forEach(grow);
  zones.forEach(grow);
  more.forEach(grow);
  hopMore.forEach(grow);
  const dx = M.margin - x0;
  const dy = M.margin - y0;
  for (const list of [nodes, captions, zones, more, groups, hopMore]) {
    for (const r of list) {
      r.x += dx;
      r.y += dy;
    }
  }

  // ---- Edges ---------------------------------------------------------------------------------
  const rect = new Map(nodes.map((node) => [node.id, node]));
  const c = rect.get(focusId);
  const middle = c.y + c.h / 2;
  const edges = [];
  const portsLeft = sides.left.filter((key) => groups.some((g) => g.key === key));
  const portsRight = sides.right.filter((key) => groups.some((g) => g.key === key));
  const portY = (keys, key) => middle + (keys.indexOf(key) - (keys.length - 1) / 2) * M.portStep;
  const zoneOf = new Map(zones.map((zone) => [zone.key, zone]));
  const zoneDrawn = new Set();
  const clampX = (x) => Math.max(c.x + 44, Math.min(c.x + c.w - 44, x));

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
        toZone: false,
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
        route = uprightCurve({ x: node.x + node.w / 2, y: node.y + node.h }, { x: clampX(node.x + node.w / 2), y: c.y });
      } else if (group === 'contains') {
        // One stem to the whole grid: a line to every part would run under the parts above it.
        if (!zoneDrawn.has(group)) {
          zoneDrawn.add(group);
          const caption = captions.find((item) => item.key === 'contains');
          route = uprightCurve({ x: c.x + c.w / 2, y: c.y + c.h }, { x: c.x + c.w / 2, y: caption.y + 4 });
          route.toZone = true;
        }
      } else if (!zoneDrawn.has(group)) {
        // One line to the box, whatever it holds. It leaves the box on the side that faces the
        // record and turns down into the record's upper edge near the corner. That way it stays
        // out of the column under the box, whose caption it would otherwise run through.
        const zone = zoneOf.get(group);
        zoneDrawn.add(group);
        const left = group === 'conflicts';
        const from = { x: left ? zone.x + zone.w : zone.x, y: zone.y + zone.h - M.zoneExit };
        const entryX = left ? c.x + M.zoneEntry : c.x + c.w - M.zoneEntry;
        const parents = groups.find((item) => item.key === 'partOf');
        if (!parents || entryX <= parents.x - 10 || entryX >= parents.x + parents.w + 10) {
          route = elbowCurve(from, { x: entryX, y: c.y });
        } else {
          // Two parents side by side reach past the record's corners and leave no way in from
          // above. The gap between the box and the parents can be narrow, so the line leaves the
          // box at its lower edge, by the corner beyond the caption of the column under it, and
          // turns into the record's side below the parents. Drawn from the record's side, since
          // it has no arrowhead: level there, upright at the box.
          const edgeX = left ? c.x : c.x + c.w;
          const below = { x: left ? zone.x + zone.w - 6 : zone.x + 6, y: zone.y + zone.h };
          route = elbowCurve({ x: edgeX, y: c.y + M.zoneEntry }, below);
        }
        route.toZone = true;
      }
      if (route) Object.assign(base, route, { implied: false });
      edges.push(base);
    }
  }

  // The lines of the second step: thin, from the further record to the neighbour it belongs to.
  for (const hop of hops) {
    const node = rect.get(hop.id);
    const via = rect.get(hop.via);
    const route = hop.side === 'left'
      ? curveBetween({ x: node.x + node.w, y: node.y + node.h / 2 }, { x: via.x, y: via.y + M.nodeH / 2 }, { arrow: true })
      : curveBetween({ x: via.x + via.w, y: via.y + M.nodeH / 2 }, { x: node.x, y: node.y + node.h / 2 }, { arrow: true });
    const edge = hop.edge;
    edges.push({
      key: `hop:${edge.key}`,
      linkId: edge.linkId,
      relation: edge.relation,
      from: edge.from,
      to: edge.to,
      flow: true,
      blocking: edge.blocking,
      open: false,
      note: edge.note,
      paths: [],
      backward: false,
      quiet: false,
      group: null,
      implied: false,
      toZone: false,
      hop: true,
      nearFrom: null,
      nearTo: null,
      ...route,
    });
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
    hopMore,
    groups,
    lanes: [],
    metrics: M,
  };
}
