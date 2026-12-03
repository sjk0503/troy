// What the graph knows about a snapshot before anything is drawn: which record waits on
// which, what is in progress, what belongs to what, what collides, and which records the
// default view folds away. Pure: no DOM.

export const RELATIONS = ['depends_on', 'derived_from', 'supersedes', 'part_of', 'relates_to', 'conflicts_with'];

/** Relations that say "this comes before that". Drawn from the earlier record to the later one. */
export const FLOW_RELATIONS = ['depends_on', 'derived_from', 'supersedes'];

const FLOW = new Set(FLOW_RELATIONS);
const KNOWN = new Set(RELATIONS);

export function isFlowRelation(relation) {
  return FLOW.has(relation);
}

/** Done or dropped: the status no longer asks for work. */
function statusClosed(status) {
  return status === 'done' || status === 'dropped';
}

/**
 * Who is behind a record that is in progress:
 *   "live"    the session that claimed it is still running;
 *   "ended"   that session is gone, so nobody is working on it right now;
 *   "unknown" claimed by the app, the command line or a session Troy cannot see.
 * Null unless the status is doing. A server from before the field existed sends nothing,
 * which reads as "unknown".
 */
export function holderOf(record) {
  if (!record || record.status !== 'doing') return null;
  return record.holder === 'live' || record.holder === 'ended' ? record.holder : 'unknown';
}

/** Two record paths overlap when they are equal or one is a folder that contains the other. */
export function pathsOverlap(a, b) {
  return a === b || b.startsWith(a + '/') || a.startsWith(b + '/');
}

/** The overlapping paths of two records, as the more specific side of each pair, without repeats. */
export function sharedPaths(a, b) {
  const result = [];
  for (const left of a ?? []) {
    for (const right of b ?? []) {
      if (!pathsOverlap(left, right)) continue;
      const path = right.startsWith(left + '/') ? right : left;
      if (!result.includes(path)) result.push(path);
    }
  }
  return result;
}

/**
 * Builds the model of one snapshot.
 *
 * Every edge has `from` and `to`:
 * - flow relations: from the earlier record (the link's target) to the later one (its source);
 * - part_of: from the parent (target) to the part (source);
 * - symmetric relations: from the smaller id to the larger.
 */
export function buildModel(records, links) {
  const byId = new Map();
  const nodes = [];
  for (const record of records ?? []) {
    if (!record || typeof record.id !== 'number' || byId.has(record.id)) continue;
    const node = {
      id: record.id,
      record,
      state: 'open', // doing | stopped | blocked | ready | open | done | dropped | superseded
      holder: null, // live | ended | unknown while the status is doing (see holderOf)
      finished: false, // done, dropped or replaced by another record
      active: false, // work that is open or claimed: always on the map
      waiting: false, // has a prerequisite that is not finished
      waitsOn: [], // ids of prerequisites that are not finished
      unblocks: [], // ids of unfinished records that wait on this one while it is unfinished
      parents: [], // ids this record is part of, in the order the links were made
      children: [], // ids whose primary parent is this record
      parent: null, // the primary parent: the one that decides the lane
      top: record.id, // top-most ancestor along primary parents
      depth: 0,
      edges: [],
      degree: 0, // links inside the snapshot
      conflicts: [], // ids in a conflict that is still open on both sides
      collisions: [], // { id, paths }: another agent is in progress on overlapping files
      progress: null, // for records that contain others
    };
    byId.set(record.id, node);
    nodes.push(node);
  }
  nodes.sort((a, b) => a.id - b.id);

  // Edges, one per link, endpoints both in the snapshot.
  const edges = [];
  const seen = new Set();
  const sorted = [...(links ?? [])]
    .filter((link) => link && KNOWN.has(link.relation))
    .sort((a, b) => (a.id ?? 0) - (b.id ?? 0));
  for (const link of sorted) {
    const source = byId.get(link.sourceId);
    const target = byId.get(link.targetId);
    if (!source || !target || source === target) continue;
    const relation = link.relation;
    const directed = relation !== 'relates_to' && relation !== 'conflicts_with';
    const from = directed ? target.id : Math.min(source.id, target.id);
    const to = directed ? source.id : Math.max(source.id, target.id);
    const pair = `${relation}:${from}:${to}`;
    if (seen.has(pair)) continue;
    seen.add(pair);
    const edge = {
      key: `l${link.id}`,
      linkId: link.id,
      relation,
      from,
      to,
      flow: FLOW.has(relation),
      note: typeof link.note === 'string' ? link.note : '',
      blocking: false, // depends_on whose prerequisite is unfinished while the dependent waits
      open: false, // a conflict between two unfinished records
      paths: [],
    };
    edges.push(edge);
    byId.get(from).edges.push(edge);
    byId.get(to).edges.push(edge);
  }
  for (const node of nodes) node.degree = node.edges.length;

  // Superseded is not a status: a record is superseded while a supersedes link points at it.
  const replaced = new Set();
  for (const edge of edges) if (edge.relation === 'supersedes') replaced.add(edge.from);

  // Waiting, as the overview defines it: a prerequisite that is neither done nor dropped.
  for (const edge of edges) {
    if (edge.relation !== 'depends_on') continue;
    const prerequisite = byId.get(edge.from);
    const dependent = byId.get(edge.to);
    if (statusClosed(prerequisite.record.status)) continue;
    dependent.waitsOn.push(prerequisite.id);
    if (!statusClosed(dependent.record.status)) {
      edge.blocking = true;
      prerequisite.unblocks.push(dependent.id);
    }
  }

  for (const node of nodes) {
    const { status, kind } = node.record;
    const superseded = Boolean(node.record.isSuperseded) || replaced.has(node.id);
    node.waiting = node.waitsOn.length > 0 && !statusClosed(status);
    node.holder = holderOf(node.record);
    // Claimed, but the session behind the claim is gone: the status still says doing, the
    // work has stopped. Only a claim with someone behind it counts as in progress.
    if (status === 'doing') node.state = node.holder === 'ended' ? 'stopped' : 'doing';
    else if (superseded) node.state = 'superseded';
    else if (status === 'dropped') node.state = 'dropped';
    else if (status === 'done') node.state = 'done';
    else if (node.waiting) node.state = 'blocked';
    else if (kind === 'task') node.state = 'ready';
    else node.state = 'open';
    node.finished = node.state === 'done' || node.state === 'dropped' || node.state === 'superseded';
    node.active = status === 'doing' || (kind === 'task' && status === 'open' && !superseded);
  }

  // Conflicts that still matter: both sides unfinished.
  for (const edge of edges) {
    if (edge.relation !== 'conflicts_with') continue;
    const a = byId.get(edge.from);
    const b = byId.get(edge.to);
    if (a.finished || b.finished) continue;
    edge.open = true;
    a.conflicts.push(b.id);
    b.conflicts.push(a.id);
  }

  // Two agents in progress on overlapping files. Not a link: derived, like the overview does.
  // Work whose session ended is in nobody's hands, so it collides with nothing right now.
  const doing = nodes.filter((node) => node.state === 'doing');
  for (let i = 0; i < doing.length; i++) {
    for (let j = i + 1; j < doing.length; j++) {
      const a = doing[i];
      const b = doing[j];
      if (a.record.projectId !== b.record.projectId) continue;
      if ((a.record.assignee ?? '') === (b.record.assignee ?? '')) continue;
      const paths = sharedPaths(a.record.paths, b.record.paths);
      if (!paths.length) continue;
      a.collisions.push({ id: b.id, paths });
      b.collisions.push({ id: a.id, paths });
      const edge = {
        key: `c${a.id}-${b.id}`,
        linkId: null,
        relation: 'collision',
        from: a.id,
        to: b.id,
        flow: false,
        note: '',
        blocking: false,
        open: true,
        paths,
      };
      edges.push(edge);
      a.edges.push(edge);
      b.edges.push(edge);
    }
  }

  // Containment. The first parent link decides the lane; a loop in the data is cut at its smallest id.
  for (const edge of edges) {
    if (edge.relation !== 'part_of') continue;
    byId.get(edge.to).parents.push(edge.from);
  }
  for (const node of nodes) node.parent = node.parents.length ? node.parents[0] : null;
  const settled = new Set();
  for (const node of nodes) {
    if (settled.has(node.id)) continue;
    const path = [];
    const onPath = new Set();
    let at = node;
    while (at && !settled.has(at.id)) {
      if (onPath.has(at.id)) {
        const loop = path.slice(path.indexOf(at.id));
        byId.get(Math.min(...loop)).parent = null;
        break;
      }
      onPath.add(at.id);
      path.push(at.id);
      at = at.parent == null ? null : byId.get(at.parent);
    }
    for (const id of path) settled.add(id);
  }
  for (const node of nodes) {
    if (node.parent != null) byId.get(node.parent).children.push(node.id);
  }
  const resolveTop = (node) => {
    const chain = [];
    let at = node;
    while (at.parent != null && at._top === undefined) {
      chain.push(at);
      at = byId.get(at.parent);
    }
    let top = at._top !== undefined ? at._top : at.id;
    let depth = at._top !== undefined ? at.depth : 0;
    if (at._top === undefined) at._top = top;
    for (let i = chain.length - 1; i >= 0; i--) {
      depth += 1;
      chain[i]._top = top;
      chain[i].depth = depth;
    }
  };
  for (const node of nodes) resolveTop(node);
  for (const node of nodes) {
    node.top = node._top;
    delete node._top;
  }

  // Progress of everything a record contains, however deep.
  const deepestFirst = [...nodes].sort((a, b) => b.depth - a.depth || a.id - b.id);
  const tally = new Map();
  const empty = () => ({ total: 0, done: 0, doing: 0, stopped: 0, blocked: 0, ready: 0, other: 0, dropped: 0 });
  for (const node of deepestFirst) {
    if (node.children.length && !tally.has(node.id)) tally.set(node.id, empty());
    if (node.parent == null) continue;
    if (!tally.has(node.parent)) tally.set(node.parent, empty());
    const into = tally.get(node.parent);
    if (node.state === 'dropped' || node.state === 'superseded') into.dropped += 1;
    else {
      into.total += 1;
      if (node.state === 'done') into.done += 1;
      else if (node.state === 'doing') into.doing += 1;
      else if (node.state === 'stopped') into.stopped += 1;
      else if (node.state === 'blocked') into.blocked += 1;
      else if (node.state === 'ready') into.ready += 1;
      else into.other += 1;
    }
    const own = tally.get(node.id);
    if (own) for (const key of Object.keys(into)) into[key] += own[key];
  }
  for (const node of nodes) node.progress = tally.get(node.id) ?? null;

  // The project most records belong to. A record of another project says so on its card.
  const perProject = new Map();
  for (const node of nodes) perProject.set(node.record.projectId, (perProject.get(node.record.projectId) ?? 0) + 1);
  let homeProject = null;
  let most = 0;
  for (const [projectId, count] of [...perProject].sort((a, b) => a[0] - b[0])) {
    if (count > most) {
      most = count;
      homeProject = projectId;
    }
  }

  // In progress, oldest claim first: the order the rest of the app lists them in. The records
  // whose session ended are listed apart, in the same order.
  const byClaim = (a, b) => (a.record.claimedAt ?? a.record.updatedAt ?? 0) - (b.record.claimedAt ?? b.record.updatedAt ?? 0) || a.id - b.id;
  const inProgress = doing.slice().sort(byClaim).map((node) => node.id);
  const stopped = nodes.filter((node) => node.state === 'stopped').sort(byClaim).map((node) => node.id);

  return { nodes, byId, edges, inProgress, stopped, homeProject, linkCount: edges.filter((edge) => edge.linkId != null).length };
}

/** The record at the other end of an edge. */
export function otherEnd(edge, id) {
  return edge.from === id ? edge.to : edge.from;
}

/**
 * Which records the map shows.
 *
 * Always: work that is open or in progress, and every ancestor of a shown record.
 * By default also: unfinished notes, decisions and results that link to something unfinished
 * or that replaced an older record, and finished records that open work links to directly or
 * that a shown record replaced.
 * Folded away, each behind its own count:
 * - "finished": every other record that has links (finished ones, and notes that link only to them);
 * - "unlinked": records without any link that are not open work.
 */
export function selectVisible(model, options = {}) {
  const { showFinished = false, showUnlinked = false, pinned = [] } = options;
  const { nodes, byId } = model;
  const base = new Set();
  const unlinked = [];

  for (const node of nodes) {
    if (node.active) base.add(node.id);
    else if (node.degree === 0 && node.children.length === 0) unlinked.push(node.id);
  }
  const isUnlinked = new Set(unlinked);

  // Unfinished records that link to something unfinished, or that stand in place of an older record.
  for (const node of nodes) {
    if (node.finished || node.active || isUnlinked.has(node.id)) continue;
    const counts = (edge) => !byId.get(otherEnd(edge, node.id)).finished || (edge.relation === 'supersedes' && edge.to === node.id);
    if (node.edges.some(counts)) base.add(node.id);
  }
  // Finished records one link away from open work (containment does not count: a lane says how much is done).
  for (const node of nodes) {
    if (!node.finished || isUnlinked.has(node.id)) continue;
    if (node.edges.some((edge) => edge.relation !== 'part_of' && byId.get(otherEnd(edge, node.id)).active)) base.add(node.id);
  }
  // What a shown record replaced, and what that one replaced.
  let grew = true;
  while (grew) {
    grew = false;
    for (const edge of model.edges) {
      if (edge.relation !== 'supersedes' || !base.has(edge.to) || base.has(edge.from)) continue;
      base.add(edge.from);
      grew = true;
    }
  }

  const linkedTotal = nodes.length - unlinked.length;
  const withAncestors = (set) => {
    for (const id of [...set]) {
      let at = byId.get(id);
      while (at && at.parent != null && !set.has(at.parent)) {
        set.add(at.parent);
        at = byId.get(at.parent);
      }
    }
    return set;
  };
  withAncestors(base);
  const foldedFinished = linkedTotal - [...base].filter((id) => !isUnlinked.has(id)).length;

  const visible = new Set(base);
  if (showFinished) for (const node of nodes) if (!isUnlinked.has(node.id)) visible.add(node.id);
  const shelf = new Set();
  if (showUnlinked) {
    for (const id of unlinked) {
      visible.add(id);
      shelf.add(id);
    }
  }
  const forced = new Set();
  for (const id of pinned ?? []) {
    if (!byId.has(id) || visible.has(id)) continue;
    visible.add(id);
    forced.add(id);
    if (isUnlinked.has(id)) shelf.add(id);
  }
  withAncestors(visible);

  return {
    visible,
    shelf, // shown records without links: laid out on a shelf of their own
    forced, // folded records that are shown only because they were asked for
    counts: {
      total: nodes.length,
      finished: foldedFinished, // how many the "finished" fold holds
      unlinked: unlinked.length, // how many the "without links" fold holds
      hiddenFinished: showFinished ? 0 : foldedFinished,
      hiddenUnlinked: showUnlinked ? 0 : unlinked.length,
    },
  };
}
