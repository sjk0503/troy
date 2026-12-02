// Pure rules about records and links that several screens share. No DOM, no fetch.

export const KINDS = ['task', 'decision', 'note', 'result', 'prompt'];
export const STATUSES = ['open', 'doing', 'done', 'dropped'];
export const RELATIONS = ['part_of', 'depends_on', 'derived_from', 'supersedes', 'relates_to', 'conflicts_with'];

export function isFinished(status) {
  return status === 'done' || status === 'dropped';
}

// MARK: Who is behind a record in progress

/**
 * Whether the session that claimed a record is still there: 'live', 'ended' or 'unknown',
 * and null for a record that is not in progress. A server from before the field existed
 * sends nothing, which is 'unknown': the claim counts, and nothing says its session is gone.
 */
export function holderOf(record) {
  if (!record || record.status !== 'doing') return null;
  return record.holder === 'live' || record.holder === 'ended' ? record.holder : 'unknown';
}

/** In progress by a session that is gone: nobody is working on it right now. */
export function hasEnded(record) {
  return holderOf(record) === 'ended';
}

/** In progress now: claimed, and nothing says the session behind the claim is gone. */
export function isLive(record) {
  const holder = holderOf(record);
  return holder === 'live' || holder === 'unknown';
}

/** Splits records in progress into those worked on now and those whose session has ended. */
export function byHolder(records) {
  const live = [];
  const ended = [];
  for (const record of records ?? []) {
    if (hasEnded(record)) ended.push(record);
    else if (isLive(record)) live.push(record);
  }
  return { live, ended };
}

// MARK: What a record's state looks like

/**
 * The ids of tasks that wait on unfinished work, from a graph snapshot: a task that is open
 * or in progress and depends on a record that is neither done nor dropped.
 */
export function blockedIds(records, links) {
  const byId = new Map(records.map((record) => [record.id, record]));
  const blocked = new Set();
  for (const link of links) {
    if (link.relation !== 'depends_on') continue;
    const waiting = byId.get(link.sourceId);
    const needed = byId.get(link.targetId);
    if (!waiting || !needed) continue;
    if (waiting.kind !== 'task' || isFinished(waiting.status)) continue;
    if (!isFinished(needed.status)) blocked.add(waiting.id);
  }
  return blocked;
}

/**
 * How a record is shown: 'doing', 'ended', 'ready', 'blocked', 'open', 'done' or 'dropped'.
 * 'ended' is a record in progress whose session is gone. An open task is 'ready' or 'blocked'
 * once the links are known (`blocked` is a Set of ids); until then, and for anything that is
 * not a task, open is just 'open'.
 */
export function displayState(record, blocked = null) {
  if (hasEnded(record)) return 'ended';
  if (record.status !== 'open') return record.status;
  if (record.kind !== 'task' || !blocked) return 'open';
  if (blocked.has(record.id)) return 'blocked';
  return record.isSuperseded ? 'open' : 'ready';
}

// MARK: Titles

const ELLIPSIS = '\u2026';
const CLAUSE_BREAK = /^(?:: | - |; |\. |, | \()/;

/**
 * A title as its core and the rest, using the short label the server made (`headline`).
 * The headline of a long title is its start, cut at a clause break ("Oversell guard: refuse
 * the order...") or, failing that, at a word. Lists show the core in full strength and the
 * rest quieter, so a row is understood at a glance and still says everything.
 *
 *   head    the core, without the headline's ellipsis
 *   tail    everything after it, as written (starting with the punctuation)
 *   rest    the same without the leading separator, for a line of its own
 *   clause  true when the cut is at a clause break, so the two parts read apart
 */
export function titleParts(record) {
  const title = String(record.title ?? '').split(/\s+/u).filter(Boolean).join(' ');
  const headline = String(record.headline ?? '');
  const whole = { head: title, tail: '', rest: '', clause: false };
  if (headline === '' || !headline.endsWith(ELLIPSIS)) return whole;
  const head = headline.slice(0, -1);
  // A headline made by another rule than the one known here: nothing to split on.
  if (head === '' || !title.startsWith(head) || title.length === head.length) return whole;
  const tail = title.slice(head.length);
  const clause = CLAUSE_BREAK.test(tail);
  const rest = clause ? tail.replace(/^(?:: | - |; |\. |, | )/, '') : tail.trimStart();
  return { head, tail, rest, clause };
}

// MARK: Packing cards

/**
 * Puts cards of different heights into `count` columns of equal width: each card, in order,
 * goes to the column that is shortest so far (the leftmost on a tie). The first cards stay
 * in the top row from left to right, and no column ends much lower than the others.
 * `heightOf(item)` is the card's height; `gap` is the space between two cards.
 * @returns {Array<Array>} the items of each column, top to bottom
 */
export function packColumns(items, count, heightOf, gap = 0) {
  const columns = Array.from({ length: Math.max(1, count) }, () => []);
  const heights = columns.map(() => 0);
  for (const item of items) {
    let target = 0;
    for (let index = 1; index < heights.length; index += 1) {
      if (heights[index] < heights[target] - 0.5) target = index;
    }
    columns[target].push(item);
    heights[target] += Math.max(0, Number(heightOf(item)) || 0) + gap;
  }
  return columns;
}

// MARK: Links seen from one record

/**
 * The groups a record's links are shown in. `side` says where the linked records stand in
 * the flow of work: 'before' this record (drawn to its left in the graph), 'after' it,
 * 'above' or 'below' in a containment, or 'beside' for links without a direction.
 */
export const LINK_GROUPS = [
  { key: 'conflicts', relation: 'conflicts_with', outgoing: null, side: 'beside' },
  { key: 'needs', relation: 'depends_on', outgoing: true, side: 'before' },
  { key: 'unblocks', relation: 'depends_on', outgoing: false, side: 'after' },
  { key: 'partOf', relation: 'part_of', outgoing: true, side: 'above' },
  { key: 'contains', relation: 'part_of', outgoing: false, side: 'below' },
  { key: 'cameFrom', relation: 'derived_from', outgoing: true, side: 'before' },
  { key: 'ledTo', relation: 'derived_from', outgoing: false, side: 'after' },
  { key: 'replaces', relation: 'supersedes', outgoing: true, side: 'before' },
  { key: 'replacedBy', relation: 'supersedes', outgoing: false, side: 'after' },
  { key: 'related', relation: 'relates_to', outgoing: null, side: 'beside' },
];

/** The group a LinkedRecord belongs to. */
export function linkGroupKey(linked) {
  const relation = linked.link.relation;
  const group = LINK_GROUPS.find((item) =>
    item.relation === relation && (item.outgoing === null || item.outgoing === linked.isOutgoing));
  return group ? group.key : 'related';
}

/** A record's links sorted into the groups above; empty groups are left out. */
export function groupLinks(links) {
  const byKey = new Map();
  for (const linked of links ?? []) {
    const key = linkGroupKey(linked);
    if (!byKey.has(key)) byKey.set(key, []);
    byKey.get(key).push(linked);
  }
  return LINK_GROUPS.filter((group) => byKey.has(group.key)).map((group) => ({ ...group, items: byKey.get(group.key) }));
}

/**
 * What to send to POST /api/links so that the link reads `groupKey` from `thisId`:
 * "this needs `otherId` first" is `this depends_on other`; "this unblocks other" is the reverse.
 */
export function linkRequest(groupKey, thisId, otherId) {
  const group = LINK_GROUPS.find((item) => item.key === groupKey);
  if (!group) return null;
  if (group.outgoing === false) return { from: otherId, to: thisId, relation: group.relation };
  return { from: thisId, to: otherId, relation: group.relation };
}

// MARK: History

/**
 * A record's earlier versions as changes, newest first. Each version holds the values a
 * change replaced; the value a field changed to is the same field in the nearest newer
 * version that has it, or else the current record. A version that changed nothing visible
 * is left out.
 */
export function historyEntries(versions, current) {
  const ordered = [...(versions ?? [])].sort((a, b) => (b.rev - a.rev) || (b.id - a.id));
  const result = [];
  ordered.forEach((version, index) => {
    const next = (field, fallback) => {
      for (let i = index - 1; i >= 0; i -= 1) {
        if (ordered[i][field] != null) return ordered[i][field];
      }
      return fallback;
    };
    const changes = [];
    if (version.title != null) {
      const now = next('title', current.title);
      if (version.title !== now) changes.push({ field: 'title', old: version.title, new: now });
    }
    if (version.kind != null) {
      const now = next('kind', current.kind);
      if (version.kind !== now) changes.push({ field: 'kind', old: version.kind, new: now });
    }
    if (version.status != null) {
      const now = next('status', current.status);
      if (version.status !== now) changes.push({ field: 'status', old: version.status, new: now });
    }
    for (const field of ['tags', 'paths']) {
      if (version[field] == null) continue;
      const before = version[field];
      const now = next(field, current[field] ?? []);
      if (before.length === now.length && before.every((item, i) => item === now[i])) continue;
      changes.push({
        field,
        added: now.filter((item) => !before.includes(item)),
        removed: before.filter((item) => !now.includes(item)),
      });
    }
    if (version.body != null) {
      const now = next('body', current.body ?? '');
      if (version.body !== now) {
        changes.push({ field: 'body', previous: version.body, delta: Array.from(now).length - Array.from(version.body).length });
      }
    }
    if (version.projectId != null) {
      const now = next('projectId', current.projectId);
      if (version.projectId !== now) changes.push({ field: 'project', old: version.projectId, new: now });
    }
    // A release is already told by the status line; a takeover has no other trace.
    if (version.assignee != null && version.status == null) changes.push({ field: 'holder', previous: version.assignee });
    if (changes.length > 0) {
      result.push({ id: version.id, rev: version.rev, actor: version.actor, changedAt: version.changedAt, changes });
    }
  });
  return result;
}

// MARK: The overview

/** What the in-progress record `id` waits on, from the overview's blocked list. */
export function waitingOn(overview, id) {
  const entry = (overview?.blocked ?? []).find((item) => item.record.id === id);
  return entry ? entry.waitingOn : [];
}

/** The collisions the record `id` is part of, each with the record on the other side. */
export function collisionsOf(overview, id) {
  const found = [];
  for (const collision of overview?.collisions ?? []) {
    if (collision.first.id === id) found.push({ ...collision, other: collision.second });
    else if (collision.second.id === id) found.push({ ...collision, other: collision.first });
  }
  return found;
}

/** Every record an overview mentions, by id: for showing a parent's name from its number. */
export function overviewIndex(overview) {
  const index = new Map();
  if (!overview) return index;
  const add = (record) => {
    if (record && !index.has(record.id)) index.set(record.id, record);
  };
  for (const record of overview.parentRecords ?? []) add(record);
  for (const list of [overview.doing, overview.ready, overview.decisions, overview.recent]) {
    for (const record of list ?? []) add(record);
  }
  for (const item of overview.blocked ?? []) {
    add(item.record);
    for (const record of item.waitingOn ?? []) add(record);
  }
  for (const item of overview.collisions ?? []) {
    add(item.first);
    add(item.second);
  }
  return index;
}

// MARK: Records as text

const PHRASES = {
  conflicts: 'conflicts with', needs: 'depends on', unblocks: 'blocks', partOf: 'part of', contains: 'contains',
  cameFrom: 'derived from', ledTo: 'led to', replaces: 'supersedes', replacedBy: 'superseded by', related: 'relates to',
};

/** The record and its links as Markdown, for pasting into a prompt or a note. */
export function recordMarkdown(detail) {
  const record = detail.record;
  const lines = [`# ${record.title}`, ''];
  let meta = `#${record.id}, ${record.kind}, ${record.status}`;
  if (record.status === 'doing' && record.assignee) meta += ` by ${record.assignee}`;
  if (record.tags.length > 0) meta += ', tags: ' + record.tags.join(', ');
  lines.push(meta);
  if (record.body) lines.push('', record.body);
  if (record.paths.length > 0) lines.push('', 'Paths:', ...record.paths.map((path) => `- \`${path}\``));
  if (detail.links.length > 0) {
    lines.push('', 'Links:');
    for (const linked of detail.links) {
      let line = `- ${PHRASES[linkGroupKey(linked)]} #${linked.other.id} ${linked.other.title}`;
      if (linked.link.note) line += ` (${linked.link.note})`;
      lines.push(line);
    }
  }
  return lines.join('\n');
}
