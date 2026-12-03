// The project map: records laid out by the flow of work. Pure: no DOM.
//
// - Columns are ranks. Every flow edge (prerequisite to dependent, origin to product, replaced
//   to replacement) points from a lower rank to a higher one, so "left" always means "earlier".
// - Rows are grouped into lanes by part_of. A lane belongs to a top-most parent, which heads it
//   in the first column; a nested parent heads a block of its own inside the lane.
// - A record without a parent sits with the parent it links into, as a guest below that
//   parent's own parts (section "annex"). Records that link into no parent share one lane, and
//   records without any link go on a shelf.
// - Symmetric links (related, conflicts) never move a record that has a place in the flow. A
//   record with nothing but such links takes the column of what it relates to.
// - The same input always gives the same output, in whatever order it arrives: links are read
//   by id and every tie is broken by record id.

import { routeEdges } from './routing.js';

export const FLOW_METRICS = Object.freeze({
  nodeW: 228,
  nodeH: 68,
  colGap: 84,
  rowGap: 24,
  margin: 16,
  lanePadX: 16,
  lanePadY: 16,
  laneGap: 14,
  groupPad: 9,
  annexGap: 34,
  floatColumns: 4,
  sharedColumns: 5,
  sweeps: 4,
});

function lowerMedian(values) {
  if (!values.length) return null;
  const sorted = values.slice().sort((a, b) => a - b);
  return sorted[(sorted.length - 1) >> 1];
}

/**
 * Lays the visible records out.
 *
 * model:     from buildModel
 * selection: from selectVisible ({ visible, shelf })
 * options:   { metrics?, hiddenRelations? }  a hidden relation is not drawn; the layout does not change
 */
export function layoutFlow(model, selection, options = {}) {
  const M = { ...FLOW_METRICS, ...(options.metrics ?? {}) };
  const hiddenRelations = new Set(options.hiddenRelations ?? []);
  const visible = selection.visible;
  const shelfIds = selection.shelf ?? new Set();
  const pitchX = M.nodeW + M.colGap;
  const pitchY = M.nodeH + M.rowGap;

  // ---- 1. Items and containment among the shown records -------------------------------
  const items = new Map();
  const ids = [];
  for (const node of model.nodes) {
    if (!visible.has(node.id)) continue;
    items.set(node.id, {
      id: node.id,
      node,
      parent: null,
      children: [],
      holds: node.children.length > 0, // contains records, shown or folded
      preds: [], // flow edges in, cycles already cut
      succs: [],
      flowDegree: 0,
      near: [], // every neighbour that pulls this record close: flow and symmetric
      sym: [],
      rank: -1,
      floating: false,
      lane: null,
      strip: null,
      section: 'members',
      row: 0,
      x: 0,
      y: 0,
    });
    ids.push(node.id);
  }
  for (const id of ids) {
    const item = items.get(id);
    const parent = item.node.parent;
    if (parent != null && items.has(parent) && !shelfIds.has(id)) {
      item.parent = parent;
      items.get(parent).children.push(id);
    }
  }
  const headsBlock = (item) => item.children.length > 0 || (item.parent == null && item.holds);
  const topOf = (item) => {
    let at = item;
    while (at.parent != null) at = items.get(at.parent);
    return at;
  };

  // ---- 2. Edges among the shown records ----------------------------------------------
  const shown = [];
  for (const edge of model.edges) {
    if (items.has(edge.from) && items.has(edge.to)) shown.push(edge);
  }
  const flowOut = new Map();
  for (const edge of shown) {
    if (!edge.flow) continue;
    if (!flowOut.has(edge.from)) flowOut.set(edge.from, []);
    flowOut.get(edge.from).push(edge);
  }
  for (const list of flowOut.values()) list.sort((a, b) => a.to - b.to || (a.key < b.key ? -1 : 1));

  // A loop of directed links cannot be stored, but if one arrives it is cut where a depth-first
  // walk in id order closes it. The cut edge is still drawn; it just points backwards.
  const backward = new Set();
  {
    const state = new Map();
    for (const root of ids) {
      if (state.get(root)) continue;
      state.set(root, 1);
      const stack = [[root, 0]];
      while (stack.length) {
        const frame = stack[stack.length - 1];
        const list = flowOut.get(frame[0]);
        if (list && frame[1] < list.length) {
          const edge = list[frame[1]++];
          const seen = state.get(edge.to) ?? 0;
          if (seen === 1) backward.add(edge.key);
          else if (seen === 0) {
            state.set(edge.to, 1);
            stack.push([edge.to, 0]);
          }
        } else {
          state.set(frame[0], 2);
          stack.pop();
        }
      }
    }
  }

  const before = new Map(); // id -> ids that must be in a lower rank
  const after = new Map();
  for (const id of ids) {
    before.set(id, []);
    after.set(id, []);
  }
  const constrain = (from, to) => {
    after.get(from).push(to);
    before.get(to).push(from);
  };
  for (const edge of shown) {
    if (edge.flow) {
      items.get(edge.from).flowDegree += 1;
      items.get(edge.to).flowDegree += 1;
      if (!backward.has(edge.key)) {
        items.get(edge.from).succs.push(edge.to);
        items.get(edge.to).preds.push(edge.from);
        constrain(edge.from, edge.to);
      }
    }
    if (edge.relation !== 'part_of') {
      items.get(edge.from).near.push(edge.to);
      items.get(edge.to).near.push(edge.from);
      if (!edge.flow) {
        items.get(edge.from).sym.push(edge.to);
        items.get(edge.to).sym.push(edge.from);
      }
    }
  }

  // A parent stands to the left of what it contains, unless a flow edge says otherwise.
  for (const id of ids) {
    const item = items.get(id);
    if (!item.children.length) continue;
    const reaches = new Set([id]);
    const queue = [id];
    while (queue.length) {
      const at = queue.pop();
      for (const p of before.get(at)) {
        if (!reaches.has(p)) {
          reaches.add(p);
          queue.push(p);
        }
      }
    }
    for (const child of item.children) if (!reaches.has(child)) constrain(id, child);
  }

  // ---- 3. Ranks: longest path, then pull loose starts next to what they lead to -----------
  {
    const waiting = new Map();
    const queue = [];
    for (const id of ids) {
      const item = items.get(id);
      item.rank = item.parent == null && headsBlock(item) && before.get(id).length === 0 ? 0 : 1;
      waiting.set(id, before.get(id).length);
      if (!before.get(id).length) queue.push(id);
    }
    for (let i = 0; i < queue.length; i++) {
      const at = items.get(queue[i]);
      for (const next of after.get(at.id)) {
        const item = items.get(next);
        if (item.rank < at.rank + 1) item.rank = at.rank + 1;
        waiting.set(next, waiting.get(next) - 1);
        if (waiting.get(next) === 0) queue.push(next);
      }
    }
  }
  for (const id of ids) {
    const item = items.get(id);
    if (headsBlock(item) || item.preds.length || !item.succs.length) continue;
    let nearest = Infinity;
    for (const next of item.succs) nearest = Math.min(nearest, items.get(next).rank);
    if (nearest - 1 > item.rank) item.rank = nearest - 1;
  }

  // Records with no flow edge take the column of what they relate to, so a "related" or
  // "conflicts" link is short and upright. The rest float: they fill free cells later.
  {
    const placed = new Set();
    const loose = [];
    for (const id of ids) {
      const item = items.get(id);
      if (item.flowDegree > 0 || headsBlock(item)) placed.add(id);
      else loose.push(id);
    }
    let moved = true;
    while (moved) {
      moved = false;
      const round = [];
      for (const id of loose) {
        if (placed.has(id)) continue;
        const item = items.get(id);
        const ranks = item.sym.filter((other) => placed.has(other)).map((other) => items.get(other).rank);
        if (!ranks.length) continue;
        const floor = item.parent != null ? items.get(item.parent).rank + 1 : 1;
        round.push([id, Math.max(floor, lowerMedian(ranks))]);
      }
      for (const [id, rank] of round) {
        items.get(id).rank = rank;
        placed.add(id);
        moved = true;
      }
    }
    for (const id of loose) if (!placed.has(id)) items.get(id).floating = true;
  }

  // ---- 4. Lanes ------------------------------------------------------------------------
  const lanes = new Map(); // key -> lane
  const orphans = [];
  const hostOf = new Map(); // id -> the parent whose block the record sits in
  for (const id of ids) {
    const item = items.get(id);
    if (shelfIds.has(id)) {
      item.lane = 'shelf';
      item.section = 'shelf';
      item.floating = true;
      continue;
    }
    if (item.parent == null && !headsBlock(item)) {
      orphans.push(id);
      continue;
    }
    const top = topOf(item);
    item.lane = `p${top.id}`;
    hostOf.set(id, headsBlock(item) ? id : item.parent);
    if (!lanes.has(item.lane)) lanes.set(item.lane, { key: item.lane, kind: 'parent', headerId: top.id, strips: [] });
  }
  // A record without a parent sits with the parent most of its links lead into, as a guest
  // below that parent's own parts. Records linked only to such guests follow them.
  const guests = new Map(); // host id -> guest ids
  {
    let pending = orphans.slice();
    while (pending.length) {
      const round = [];
      for (const id of pending) {
        const votes = new Map();
        for (const other of items.get(id).near) {
          const host = hostOf.get(other);
          if (host != null) votes.set(host, (votes.get(host) ?? 0) + 1);
        }
        if (!votes.size) continue;
        let best = null;
        for (const [host, count] of votes) {
          if (!best || count > best[1] || (count === best[1] && host < best[0])) best = [host, count];
        }
        round.push([id, best[0]]);
      }
      if (!round.length) break;
      const done = new Set();
      for (const [id, host] of round) {
        const item = items.get(id);
        item.lane = items.get(host).lane;
        item.section = 'annex';
        hostOf.set(id, host);
        if (!guests.has(host)) guests.set(host, []);
        guests.get(host).push(id);
        done.add(id);
      }
      pending = pending.filter((id) => !done.has(id));
    }
    for (const id of pending) {
      items.get(id).lane = 'shared';
      items.get(id).section = 'shared';
    }
  }

  // ---- 5. Strips: the row grids a lane is made of -------------------------------------------
  // A block is a parent with what belongs to it, top to bottom: its own parts, then its guests,
  // then one block for every part that has parts of its own.
  let stripSeq = 0;
  const makeStrip = (lane, kind, firstColumn, columns) => {
    const strip = { seq: 0, lane, kind, cells: new Map(), floats: [], headerId: null, rows: 0, y: 0, firstColumn, columns, collapsed: false };
    lane.strips.push(strip);
    return strip;
  };
  const blocks = new Map(); // container id -> block
  const buildBlock = (lane, containerId, depth) => {
    const head = items.get(containerId);
    const strip = makeStrip(lane, 'members', head.rank + 1, M.floatColumns);
    strip.headerId = containerId;
    const block = { id: containerId, depth, strip, annex: null, children: [], ruleY: 0 };
    blocks.set(containerId, block);
    head.strip = strip;
    if (guests.has(containerId)) {
      block.annex = makeStrip(lane, 'annex', head.rank + 1, M.floatColumns);
      for (const id of guests.get(containerId)) items.get(id).strip = block.annex;
    }
    const nested = [];
    for (const childId of head.children) {
      const child = items.get(childId);
      if (child.children.length) nested.push(child);
      else child.strip = strip;
    }
    nested.sort((a, b) => a.rank - b.rank || a.id - b.id);
    for (const child of nested) block.children.push(buildBlock(lane, child.id, depth + 1));
    return block;
  };

  const laneFinished = (lane) => {
    const head = model.byId.get(lane.headerId);
    const progress = head.progress;
    return head.finished && (!progress || progress.done >= progress.total);
  };
  const parentLanes = [...lanes.values()].sort((a, b) => Number(laneFinished(a)) - Number(laneFinished(b)) || a.headerId - b.headerId);
  const ordered = [];
  for (const lane of parentLanes) {
    lane.block = buildBlock(lane, lane.headerId, 0);
    ordered.push(lane);
  }
  let sharedLane = null;
  let shelfLane = null;
  for (const id of ids) {
    const item = items.get(id);
    if (item.section === 'shared') {
      if (!sharedLane) {
        sharedLane = { key: 'shared', kind: 'shared', headerId: null, strips: [] };
        makeStrip(sharedLane, 'shared', 1, M.sharedColumns);
      }
      item.strip = sharedLane.strips[0];
    } else if (item.section === 'shelf') {
      if (!shelfLane) {
        shelfLane = { key: 'shelf', kind: 'shelf', headerId: null, strips: [] };
        makeStrip(shelfLane, 'shelf', 1, M.sharedColumns);
      }
      item.strip = shelfLane.strips[0];
    }
  }
  if (sharedLane) ordered.push(sharedLane);
  if (shelfLane) ordered.push(shelfLane);
  for (const lane of ordered) for (const strip of lane.strips) strip.seq = stripSeq++;

  // Fill the cells, in id order to start with; a header comes first in its cell.
  const usedRanks = new Set();
  const stateOrder = { doing: 0, stopped: 1, blocked: 2, ready: 3, open: 4, done: 5, superseded: 6, dropped: 7 };
  for (const id of ids) {
    const item = items.get(id);
    const strip = item.strip;
    if (item.floating) {
      strip.floats.push(id);
      continue;
    }
    if (!strip.cells.has(item.rank)) strip.cells.set(item.rank, []);
    const cell = strip.cells.get(item.rank);
    if (strip.headerId === id) cell.unshift(id);
    else cell.push(id);
    usedRanks.add(item.rank);
  }

  // ---- 6. Order within cells: a few barycentre sweeps to take crossings out ---------------------
  const position = new Map();
  const refresh = (strip, cell) => cell.forEach((id, i) => position.set(id, strip.seq * 4096 + i));
  const strips = [];
  for (const lane of ordered) for (const strip of lane.strips) strips.push(strip);
  for (const strip of strips) for (const cell of strip.cells.values()) refresh(strip, cell);
  const rankList = [...usedRanks].sort((a, b) => a - b);

  const sweep = (direction) => {
    const ranks = direction < 0 ? rankList.slice().reverse() : rankList;
    for (const rank of ranks) {
      for (const strip of strips) {
        const cell = strip.cells.get(rank);
        if (!cell || cell.length < 2) continue;
        const pinned = strip.headerId === cell[0] ? 1 : 0;
        const keyed = [];
        const slots = [];
        for (let i = pinned; i < cell.length; i++) {
          const item = items.get(cell[i]);
          let sum = 0;
          let count = 0;
          for (const other of item.near) {
            const o = items.get(other);
            if (o.floating || !position.has(other)) continue;
            if (direction > 0 ? o.rank >= rank : direction < 0 ? o.rank <= rank : other === item.id) continue;
            sum += position.get(other);
            count += 1;
          }
          if (count) {
            keyed.push({ id: cell[i], key: sum / count });
            slots.push(i);
          }
        }
        if (keyed.length < 2) continue;
        keyed.sort((a, b) => a.key - b.key || a.id - b.id);
        slots.forEach((slot, i) => (cell[slot] = keyed[i].id));
        refresh(strip, cell);
      }
    }
  };
  for (let i = 0; i < M.sweeps; i++) sweep(i % 2 === 0 ? 1 : -1);
  sweep(0);

  // What collides, and what is merely related, sits next to each other when it shares a cell:
  // the link between them is then a short upright tie. The record with fewer links elsewhere moves.
  {
    const settled = new Set();
    const weight = (edge) => (edge.relation === 'relates_to' ? 1 : 0);
    const pairs = shown.filter((edge) => !edge.flow && edge.relation !== 'part_of').sort((a, b) => weight(a) - weight(b) || (a.key < b.key ? -1 : 1));
    for (const edge of pairs) {
      const a = items.get(edge.from);
      const b = items.get(edge.to);
      if (a.floating || b.floating || a.strip !== b.strip || a.rank !== b.rank) continue;
      const cell = a.strip.cells.get(a.rank);
      if (Math.abs(cell.indexOf(a.id) - cell.indexOf(b.id)) <= 1) {
        settled.add(a.id);
        settled.add(b.id);
        continue;
      }
      const outside = (item) => item.near.filter((other) => items.get(other).strip !== item.strip).length;
      const movable = [a, b].filter((item) => !settled.has(item.id) && item.id !== a.strip.headerId);
      if (!movable.length) continue;
      movable.sort((p, q) => outside(p) - outside(q) || p.near.length - q.near.length || q.id - p.id);
      const mover = movable[0];
      const stays = mover === a ? b : a;
      cell.splice(cell.indexOf(mover.id), 1);
      const at = cell.indexOf(stays.id);
      const wasBelow = position.get(mover.id) > position.get(stays.id);
      cell.splice(wasBelow ? at + 1 : at, 0, mover.id);
      refresh(a.strip, cell);
      settled.add(a.id);
      settled.add(b.id);
    }
  }

  // ---- 7. Rows: keep the order, line records up with what they connect to --------------------
  for (const strip of strips) {
    const ranks = [...strip.cells.keys()].sort((a, b) => a - b);
    const row = new Map();
    const inStrip = (id) => items.get(id).strip === strip && row.has(id);
    for (const rank of ranks) {
      let previous = -1;
      for (const id of strip.cells.get(rank)) {
        const item = items.get(id);
        let want = null;
        if (id === strip.headerId) want = 0;
        else want = lowerMedian(item.near.filter((other) => inStrip(other) && items.get(other).rank < rank).map((other) => row.get(other)));
        const at = Math.max(want ?? previous + 1, previous + 1);
        row.set(id, at);
        previous = at;
      }
    }
    // A record that only leads somewhere moves down to its successors when the cell below is free.
    for (const rank of ranks.slice().reverse()) {
      const cell = strip.cells.get(rank);
      for (let i = cell.length - 1; i >= 0; i--) {
        const id = cell[i];
        if (id === strip.headerId) continue;
        const item = items.get(id);
        if (item.near.some((other) => inStrip(other) && items.get(other).rank < rank)) continue;
        const want = lowerMedian(item.near.filter((other) => inStrip(other) && items.get(other).rank > rank).map((other) => row.get(other)));
        if (want == null || want <= row.get(id)) continue;
        const limit = i + 1 < cell.length ? row.get(cell[i + 1]) - 1 : Infinity;
        row.set(id, Math.min(want, limit));
      }
    }
    // Close rows nothing sits in.
    const used = [...new Set(row.values())].sort((a, b) => a - b);
    const compact = new Map(used.map((value, i) => [value, i]));
    const height = new Map(); // column -> rows taken
    let rows = 0;
    for (const [id, value] of row) {
      const item = items.get(id);
      item.row = compact.get(value);
      rows = Math.max(rows, item.row + 1);
      height.set(item.rank, Math.max(height.get(item.rank) ?? 0, item.row + 1));
    }
    // Floating records go under the ranked ones, filling the columns next to the header row by
    // row. They start at the first row that has a free cell below ranked cards, so a floating
    // card never sits in the top row beside a chain as if it were its next step.
    if (strip.floats.length) {
      const first = strip.firstColumn;
      const last = first + strip.columns - 1;
      const floats = strip.floats.slice().sort((a, b) => {
        const sa = stateOrder[items.get(a).node.state] ?? 9;
        const sb = stateOrder[items.get(b).node.state] ?? 9;
        return sa - sb || a - b;
      });
      let level = Infinity;
      for (let c = first; c <= last; c++) {
        const taken = height.get(c) ?? 0;
        if (taken > 0 && taken < level) level = taken;
      }
      if (level === Infinity) level = 0;
      let column = first;
      for (const id of floats) {
        while ((height.get(column) ?? 0) > level) {
          column += 1;
          if (column > last) {
            column = first;
            level += 1;
          }
        }
        const item = items.get(id);
        item.rank = column;
        item.row = level;
        height.set(column, level + 1);
        rows = Math.max(rows, level + 1);
        column += 1;
        if (column > last) {
          column = first;
          level += 1;
        }
      }
    }
    strip.rows = rows;
  }

  // A block whose own strip holds only its header takes no rows of its own: its nested blocks
  // start beside the header, unless one of their records needs the header's column.
  const ranksBelow = (block, into) => {
    for (const child of block.children) {
      for (const strip of child.annex ? [child.strip, child.annex] : [child.strip]) {
        for (const rank of strip.cells.keys()) into.add(rank);
        for (const id of strip.floats) into.add(items.get(id).rank);
      }
      ranksBelow(child, into);
    }
    return into;
  };
  for (const block of blocks.values()) {
    const strip = block.strip;
    const alone = strip.floats.length === 0 && [...strip.cells.values()].every((cell) => cell.length === 1 && cell[0] === block.id);
    if (alone && !block.annex && block.children.length && !ranksBelow(block, new Set()).has(items.get(block.id).rank)) strip.collapsed = true;
  }

  // ---- 8. Coordinates --------------------------------------------------------------------------
  const stripHeight = (strip) => (strip.rows > 0 ? strip.rows * M.nodeH + (strip.rows - 1) * M.rowGap : 0);
  const placeBlock = (block, y) => {
    block.strip.y = y;
    let cursor = block.strip.collapsed ? y : y + Math.max(stripHeight(block.strip), M.nodeH);
    if (block.annex) {
      block.ruleY = cursor + M.annexGap * 0.42;
      block.annex.y = cursor + M.annexGap;
      cursor = block.annex.y + stripHeight(block.annex);
    }
    let first = true;
    for (const child of block.children) {
      const top = block.strip.collapsed && first ? y + M.groupPad : cursor + M.rowGap + M.groupPad;
      cursor = placeBlock(child, top) + M.groupPad;
      first = false;
    }
    return Math.max(cursor, y + M.nodeH);
  };
  let maxRank = 0;
  for (const id of ids) maxRank = Math.max(maxRank, items.get(id).rank);
  const originX = M.margin + M.lanePadX;
  const width = originX + maxRank * pitchX + M.nodeW + M.lanePadX + M.margin;
  let y = M.margin;
  const laneOut = [];
  for (const lane of ordered) {
    const top = y;
    let bottom;
    if (lane.kind === 'parent') bottom = placeBlock(lane.block, y + M.lanePadY);
    else {
      lane.strips[0].y = y + M.lanePadY;
      bottom = lane.strips[0].y + Math.max(stripHeight(lane.strips[0]), M.nodeH);
    }
    const height = bottom + M.lanePadY - top;
    laneOut.push({
      key: lane.key,
      kind: lane.kind,
      headerId: lane.headerId,
      x: M.margin,
      y: top,
      w: width - 2 * M.margin,
      h: height,
      // Where the lane's own caption goes when no record heads it: the first column.
      label: lane.kind === 'parent' ? null : { x: originX, y: lane.strips[0].y, w: M.nodeW, h: M.nodeH },
      count: 0, // records in the lane, its header not counted
      guests: 0, // of those, records that are linked into the lane without being part of it
    });
    y = top + height + M.laneGap;
  }
  const height = Math.max(y - M.laneGap + M.margin, M.margin * 2);

  const rects = new Map();
  const nodesOut = [];
  const laneIndex = new Map(laneOut.map((lane) => [lane.key, lane]));
  for (const id of ids) {
    const item = items.get(id);
    item.x = originX + item.rank * pitchX;
    item.y = item.strip.y + item.row * pitchY;
    rects.set(id, { x: item.x, y: item.y, w: M.nodeW, h: M.nodeH, col: item.rank });
    const lane = laneIndex.get(item.lane);
    if (lane.headerId !== id) lane.count += 1;
    if (item.section === 'annex') lane.guests += 1;
    const isHeader = blocks.has(id);
    nodesOut.push({
      id,
      x: item.x,
      y: item.y,
      w: M.nodeW,
      h: M.nodeH,
      rank: item.rank,
      row: item.row,
      lane: item.lane,
      section: item.section,
      host: hostOf.get(id) ?? null,
      role: isHeader ? (item.parent == null ? 'lane' : 'group') : 'node',
      depth: isHeader ? blocks.get(id).depth : item.parent != null ? blocks.get(item.parent).depth + 1 : 0,
      alsoPartOf: item.node.parents.filter((p) => p !== item.node.parent),
    });
  }

  // Boxes around nested parents and what belongs to them, and the rule that sets guests apart.
  const groupsOut = [];
  const rulesOut = [];
  const boxOf = (block, lane) => {
    let x0 = Infinity;
    let y0 = Infinity;
    let x1 = -Infinity;
    let y1 = -Infinity;
    const take = (id) => {
      const r = rects.get(id);
      x0 = Math.min(x0, r.x);
      y0 = Math.min(y0, r.y);
      x1 = Math.max(x1, r.x + r.w);
      y1 = Math.max(y1, r.y + r.h);
    };
    take(block.id);
    for (const childId of items.get(block.id).children) if (!blocks.has(childId)) take(childId);
    for (const id of guests.get(block.id) ?? []) take(id);
    for (const child of block.children) {
      const b = boxOf(child, lane);
      x0 = Math.min(x0, b.x);
      y0 = Math.min(y0, b.y);
      x1 = Math.max(x1, b.x + b.w);
      y1 = Math.max(y1, b.y + b.h);
    }
    const box = { x: x0 - M.groupPad, y: y0 - M.groupPad, w: x1 - x0 + 2 * M.groupPad, h: y1 - y0 + 2 * M.groupPad };
    if (block.depth > 0) groupsOut.push({ id: block.id, depth: block.depth, ...box });
    if (block.annex) {
      const inside = block.depth > 0 ? { x: box.x + 8, w: box.w - 16 } : { x: lane.x + 12, w: lane.w - 24 };
      rulesOut.push({ id: block.id, lane: lane.key, x: inside.x, y: block.ruleY, w: inside.w, count: guests.get(block.id).length });
    }
    return box;
  };
  for (const lane of ordered) if (lane.block) boxOf(lane.block, laneIndex.get(lane.key));
  groupsOut.sort((a, b) => a.depth - b.depth || a.id - b.id);
  rulesOut.sort((a, b) => a.y - b.y || a.id - b.id);

  // ---- 9. Edges --------------------------------------------------------------------------------
  // Two records are joined by one line. When more than one link joins them, the one that says
  // most about order is drawn and carries the others: a warning sign for a conflict.
  const strength = { depends_on: 0, derived_from: 1, supersedes: 2, conflicts_with: 3, collision: 4, relates_to: 5 };
  const legendKey = (edge) => (edge.relation === 'collision' ? 'conflicts_with' : edge.relation);
  const carriedBy = new Map(); // edge key -> the edge drawn in its place
  const carries = new Map(); // edge key -> edges it stands for
  {
    const pairs = new Map();
    for (const edge of shown) {
      if (edge.relation === 'part_of' || hiddenRelations.has(legendKey(edge))) continue;
      const pair = edge.from < edge.to ? `${edge.from}:${edge.to}` : `${edge.to}:${edge.from}`;
      if (!pairs.has(pair)) pairs.set(pair, []);
      pairs.get(pair).push(edge);
    }
    for (const list of pairs.values()) {
      if (list.length < 2) continue;
      list.sort((a, b) => strength[a.relation] - strength[b.relation] || (a.key < b.key ? -1 : 1));
      for (const other of list.slice(1)) {
        if (other.flow) continue; // two statements about order are both drawn
        carriedBy.set(other.key, list[0]);
        if (!carries.has(list[0].key)) carries.set(list[0].key, []);
        carries.get(list[0].key).push(other);
      }
    }
  }

  const drawn = [];
  const edgesOut = [];
  for (const edge of shown) {
    const isBackward = backward.has(edge.key);
    const also = (carries.get(edge.key) ?? []).map((other) => ({ relation: other.relation, note: other.note, open: other.open, paths: other.paths }));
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
      backward: isBackward,
      implied: false, // true: nothing is drawn for it, but the two records still count as linked
      quiet: false, // true: drawn only around a selected or hovered record
      also, // further links between the same two records that this line stands for
      alert: also.some((other) => other.open && (other.relation === 'conflicts_with' || other.relation === 'collision')),
      far: false, // too long to see whole: drawn as a stub at either end until one of its ends is picked
      stub: null,
      d: '',
      head: '',
      mid: null,
      nearFrom: null,
      nearTo: null,
      box: null,
    };
    if (edge.relation === 'part_of') {
      const child = items.get(edge.to);
      if (child.parent === edge.from) {
        // The lane or the box already says it.
        edgesOut.push({ ...base, implied: true });
        continue;
      }
      base.quiet = true; // a second parent
    }
    if (hiddenRelations.has(legendKey(edge))) continue;
    if (carriedBy.has(edge.key)) {
      edgesOut.push({ ...base, implied: true });
      continue;
    }
    drawn.push({ key: edge.key, from: edge.from, to: edge.to, arrow: edge.flow });
    edgesOut.push(base);
  }
  const routes = routeEdges(rects, drawn, { colGap: M.colGap });
  for (const edge of edgesOut) {
    if (edge.implied) continue;
    Object.assign(edge, routes.get(edge.key));
  }

  return {
    mode: 'flow',
    width,
    height,
    nodes: nodesOut,
    lanes: laneOut,
    groups: groupsOut,
    rules: rulesOut,
    edges: edgesOut,
    metrics: M,
    maxRank,
  };
}
