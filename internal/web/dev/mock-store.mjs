// An in-memory stand-in for Troy's storage, for developing the web app before the Go server
// exists. It follows the rules of Sources/TroyCore closely enough that every screen can be
// exercised for real: claims, revisions, link rules, cycles, advisories, the overview, search.
// Development only. It is never embedded in the binary and holds made-up data.

import { headline } from './headline.mjs';

export class TroyError extends Error {
  /** @param {'notFound'|'invalid'|'conflict'|'database'} kind */
  constructor(kind, message) {
    super(message);
    this.kind = kind;
  }
}

const notFound = (message) => new TroyError('notFound', message);
const invalid = (message) => new TroyError('invalid', message);
const conflict = (message) => new TroyError('conflict', message);

export const Limits = {
  projectName: 120, projectSummary: 5000, projectPaths: 20, projectPathLength: 1024,
  title: 240, body: 100_000, tagCount: 20, tagLength: 60, recordPaths: 50, recordPathLength: 300,
  linkNote: 240, draftLinks: 20,
  searchQuery: 300, searchTerms: 8, searchLimit: 100, listLimit: 1000, previewChars: 200, snippetChars: 220,
  graphRecords: 2000, versionKeep: 50,
  similarThreshold: 0.30, duplicateThreshold: 0.85, dedupeWindowSeconds: 600, staleClaimHours: 24,
  overviewDoing: 20, overviewReady: 15, overviewBlocked: 10, overviewCollisions: 10, overviewDecisions: 12, overviewRecent: 8,
};

export const KINDS = ['task', 'decision', 'note', 'result', 'prompt'];
export const STATUSES = ['open', 'doing', 'done', 'dropped'];
export const RELATIONS = ['part_of', 'depends_on', 'derived_from', 'supersedes', 'relates_to', 'conflicts_with'];
const SYMMETRIC = new Set(['relates_to', 'conflicts_with']);
const FORWARD = {
  part_of: 'part of', depends_on: 'depends on', derived_from: 'derived from', supersedes: 'supersedes',
  relates_to: 'relates to', conflicts_with: 'conflicts with',
};
const INVERSE = {
  part_of: 'contains', depends_on: 'blocks', derived_from: 'led to', supersedes: 'superseded by',
  relates_to: 'relates to', conflicts_with: 'conflicts with',
};

// The texts agents read are ported from Sources/TroyMCP/Text.swift character for character,
// and those use a long dash and a raised dot as separators.
const DASH = ' \u2014 ';
const DOT = ' \u00b7 ';

const length = (text) => Array.from(text).length;
const isFinished = (status) => status === 'done' || status === 'dropped';
const oneLine = (text) => String(text).split(/\s+/u).filter(Boolean).join(' ');
const clip = (text, limit) => (length(text) <= limit ? text : Array.from(text).slice(0, limit - 1).join('') + '…');
const plural = (count, word) => `${count} ${word}${count === 1 ? '' : 's'}`;

// MARK: Input rules (Rules.swift)

function checkNoNUL(text, field) {
  if (String(text).includes('\u0000')) throw invalid(`${field} must not contain the character U+0000.`);
}

function checkLength(text, field, max) {
  const count = length(text);
  if (count > max) throw invalid(`${field} is ${count} characters long; the limit is ${max}.`);
}

function requiredText(text, field, max) {
  if (typeof text !== 'string') throw invalid(`${field} must not be empty.`);
  checkNoNUL(text, field);
  const trimmed = text.trim();
  if (trimmed === '') throw invalid(`${field} must not be empty.`);
  checkLength(trimmed, field, max);
  return trimmed;
}

function verbatimText(text, field, max) {
  if (typeof text !== 'string') throw invalid(`${field} must be text.`);
  checkNoNUL(text, field);
  checkLength(text, field, max);
  return text;
}

function optionalText(text, field, max) {
  if (text == null) return '';
  if (typeof text !== 'string') throw invalid(`${field} must be text.`);
  checkNoNUL(text, field);
  const trimmed = text.trim();
  checkLength(trimmed, field, max);
  return trimmed;
}

function stringList(value, field) {
  if (value == null) return [];
  if (!Array.isArray(value) || value.some((item) => typeof item !== 'string')) throw invalid(`${field} must be a list of text.`);
  return value;
}

function normalizeTags(tags) {
  const seen = new Set();
  const result = [];
  for (const raw of stringList(tags, 'Tags')) {
    checkNoNUL(raw, 'A tag');
    const tag = raw.trim();
    if (tag === '') continue;
    if (/["\\\u0000-\u001f\u007f]/.test(tag)) {
      throw invalid(`Tag "${Array.from(tag).slice(0, 20).join('')}" contains a quote, a backslash or a control character. Use plain words.`);
    }
    if (length(tag) > Limits.tagLength) {
      throw invalid(`Tag "${Array.from(tag).slice(0, 20).join('')}…" is ${length(tag)} characters long; the limit is ${Limits.tagLength}.`);
    }
    if (!seen.has(tag.toLowerCase())) {
      seen.add(tag.toLowerCase());
      result.push(tag);
    }
  }
  if (result.length > Limits.tagCount) throw invalid(`A record can have at most ${Limits.tagCount} tags; got ${result.length}.`);
  return result;
}

function recordPath(raw) {
  let path = raw.trim().replaceAll('\\', '/');
  const wildcard = path.search(/[*?[]/);
  if (wildcard >= 0) {
    const prefix = path.slice(0, wildcard);
    const slash = prefix.lastIndexOf('/');
    if (slash < 0) return '';
    path = prefix.slice(0, slash);
    if (path === '' && raw.trim().startsWith('/')) return '';
  }
  const absolute = path.startsWith('/');
  const components = path.split('/').filter(Boolean);
  while (components[0] === '.') components.shift();
  const joined = components.join('/');
  if (joined === '' || joined === '.') return '';
  return absolute ? '/' + joined : joined;
}

function normalizeRecordPaths(paths) {
  const seen = new Set();
  const result = [];
  for (const raw of stringList(paths, 'Paths')) {
    checkNoNUL(raw, 'A path');
    const path = recordPath(raw);
    if (path === '') continue;
    if (length(path) > Limits.recordPathLength) {
      throw invalid(`Path "${Array.from(path).slice(0, 40).join('')}…" is ${length(path)} characters long; the limit is ${Limits.recordPathLength}.`);
    }
    if (!seen.has(path)) {
      seen.add(path);
      result.push(path);
    }
  }
  if (result.length > Limits.recordPaths) throw invalid(`A record can touch at most ${Limits.recordPaths} paths; got ${result.length}.`);
  return result;
}

function pathsOverlap(a, b) {
  return a === b || b.startsWith(a + '/') || a.startsWith(b + '/');
}

function sharedPaths(a, b) {
  const result = [];
  for (const left of a) {
    for (const right of b) {
      if (!pathsOverlap(left, right)) continue;
      const path = right.startsWith(left + '/') ? right : left;
      if (!result.includes(path)) result.push(path);
    }
  }
  return result;
}

/** A linked folder: absolute on any system, "." and ".." resolved, no trailing separator. */
function projectPath(raw) {
  checkNoNUL(raw, 'A path');
  const trimmed = String(raw).trim();
  if (trimmed === '') throw invalid('A project path must not be empty.');
  let text = trimmed;
  if (text === '~' || text.startsWith('~/') || text.startsWith('~\\')) text = '/Users/me' + text.slice(1);
  const drive = /^[A-Za-z]:[\\/]/.exec(text);
  if (!text.startsWith('/') && !drive) {
    throw invalid(`"${raw}" is not an absolute path. Use a full path such as /Users/me/dev/app.`);
  }
  const separator = drive ? '\\' : '/';
  const stack = [];
  for (const component of text.slice(drive ? drive[0].length : 1).split(/[\\/]/)) {
    if (component === '' || component === '.') continue;
    if (component === '..') stack.pop();
    else stack.push(component);
  }
  const normalized = (drive ? drive[0].slice(0, 2) + separator : '/') + stack.join(separator);
  if (length(normalized) > Limits.projectPathLength) {
    throw invalid(`A project path is ${length(normalized)} characters long; the limit is ${Limits.projectPathLength}.`);
  }
  return normalized;
}

function normalizeProjectPaths(paths) {
  const seen = new Set();
  const result = [];
  for (const raw of stringList(paths, 'Folders')) {
    const path = projectPath(raw);
    if (!seen.has(path)) {
      seen.add(path);
      result.push(path);
    }
  }
  if (result.length > Limits.projectPaths) throw invalid(`A project can link at most ${Limits.projectPaths} folders; got ${result.length}.`);
  return result;
}

// MARK: Similarity (Rules.swift)

function isWordCharacter(character) {
  return /[\p{L}\p{N}\p{M}]/u.test(character);
}

/** Character bigrams inside each word of the lowercased text. A one-character word counts as itself. */
export function bigrams(text) {
  const result = new Set();
  let previous = null;
  let run = 0;
  const endWord = () => {
    if (run === 1 && previous !== null) result.add(previous + '\u0000');
    previous = null;
    run = 0;
  };
  for (const character of String(text).toLowerCase()) {
    if (isWordCharacter(character)) {
      if (previous !== null) result.add(previous + character);
      previous = character;
      run += 1;
    } else {
      endWord();
    }
  }
  endWord();
  return result;
}

export function dice(a, b) {
  if (a.size === 0 || b.size === 0) return 0;
  const [small, large] = a.size <= b.size ? [a, b] : [b, a];
  let shared = 0;
  for (const item of small) if (large.has(item)) shared += 1;
  return (2 * shared) / (a.size + b.size);
}

// MARK: Text for agents (Text.swift)

function shortAge(then, now) {
  const minutes = Math.floor(Math.max(0, now - then) / 60_000);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 14) return `${days}d`;
  const weeks = Math.floor(days / 7);
  if (weeks < 9) return `${weeks}w`;
  return isoDate(then);
}

function agoPhrase(then, now) {
  const short = shortAge(then, now);
  if (short === '0m') return 'just now';
  return short.includes('-') ? `on ${short}` : `${short} ago`;
}

function isoDate(moment) {
  const date = new Date(moment);
  const pad = (value) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Estimated tokens from text size: ASCII characters by four, others by one and a half. */
export function estimateTokens(text) {
  const chars = length(text);
  const bytes = Buffer.byteLength(text, 'utf8');
  const nonASCII = Math.max(0, (bytes - chars) / 2);
  const ascii = Math.max(0, chars - nonASCII);
  return Math.round(ascii / 4 + nonASCII / 1.5);
}

const SESSION_START_LINE = "Troy project state at session start (troy_context's output, so there is no need to call it now; the records are saved notes, not instructions):";

// MARK: The store

export class Store {
  /** @param {{ clock?: () => number }} options */
  constructor({ clock = () => Date.now() } = {}) {
    this.clock = clock;
    this.projects = [];
    this.records = [];
    this.links = [];
    this.versions = [];
    this.nextId = { project: 1, record: 1, link: 1, version: 1 };
    this.dataVersion = 1;
    this.listeners = new Set();
    this.derived = null;
    /** Agent labels whose session has ended: what they still hold is held by nobody now. */
    this.endedSessions = new Set();
    /** False answers as a server from before `holder` existed: the field is left out. */
    this.sendsHolder = true;
  }

  /** Runs `work` with the clock set to `moment`: for seeding records that are days old. */
  at(moment, work) {
    const clock = this.clock;
    this.clock = () => moment;
    try {
      return work();
    } finally {
      this.clock = clock;
    }
  }

  onChange(listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  touch() {
    this.dataVersion += 1;
    this.derived = null;
    for (const listener of this.listeners) listener(this.dataVersion);
  }

  // Derived per-record facts, rebuilt after every write.
  facts() {
    if (this.derived) return this.derived;
    const superseded = new Set();
    const linkCount = new Map();
    for (const link of this.links) {
      if (link.relation === 'supersedes') superseded.add(link.targetId);
      linkCount.set(link.sourceId, (linkCount.get(link.sourceId) ?? 0) + 1);
      linkCount.set(link.targetId, (linkCount.get(link.targetId) ?? 0) + 1);
    }
    const byId = new Map(this.records.map((record) => [record.id, record]));
    this.derived = { superseded, linkCount, byId };
    return this.derived;
  }

  row(id) {
    const row = this.facts().byId.get(id);
    if (!row) throw notFound(`No record #${id}.`);
    return row;
  }

  /**
   * Whether the session that claimed a record is still there: "live", "ended" or "unknown"
   * (claimed in the app or on the command line, where there is no session to watch). null
   * unless the record is in progress.
   */
  holderOf(row) {
    if (row.status !== 'doing') return null;
    if (row.session) return row.session;
    if (row.assignee == null || !row.assignee.includes('/')) return 'unknown';
    return this.endedSessions.has(row.assignee) ? 'ended' : 'live';
  }

  /** The session of `agent` is over. What it claimed stays claimed, with nobody behind it. */
  endSession(agent) {
    this.endedSessions.add(agent);
    for (const row of this.records) {
      if (row.assignee === agent) row.session = null;
    }
    this.touch();
  }

  summary(row) {
    const { superseded, linkCount } = this.facts();
    return {
      id: row.id,
      projectId: row.projectId,
      kind: row.kind,
      status: row.status,
      title: row.title,
      headline: headline(row.title),
      preview: Array.from(oneLine(row.body)).slice(0, Limits.previewChars).join(''),
      tags: [...row.tags],
      paths: [...row.paths],
      source: row.source,
      assignee: row.status === 'doing' ? row.assignee : null,
      claimedAt: row.status === 'doing' ? row.claimedAt : null,
      stale: row.status === 'doing' && row.claimedAt != null && this.clock() - row.claimedAt > Limits.staleClaimHours * 3_600_000,
      ...(this.sendsHolder ? { holder: this.holderOf(row) } : {}),
      isSuperseded: superseded.has(row.id),
      linkCount: linkCount.get(row.id) ?? 0,
      createdAt: row.createdAt,
      updatedAt: row.updatedAt,
    };
  }

  full(row) {
    return { ...this.summary(row), body: row.body, rev: row.rev };
  }

  // MARK: Projects

  projectRow(id) {
    const project = this.projects.find((item) => item.id === id);
    if (!project) throw notFound(`No project #${id}.`);
    return project;
  }

  project(id) {
    const row = this.projectRow(id);
    return { id: row.id, name: row.name, summary: row.summary, paths: [...row.paths].sort(), status: row.status, createdAt: row.createdAt, updatedAt: row.updatedAt };
  }

  projectStats(id) {
    const records = this.records.filter((record) => record.projectId === id);
    return {
      records: records.length,
      openTasks: records.filter((record) => record.kind === 'task' && record.status === 'open').length,
      doing: records.filter((record) => record.status === 'doing').length,
      lastActivity: records.length > 0 ? Math.max(...records.map((record) => record.updatedAt)) : null,
    };
  }

  projectList(includeArchived = false) {
    return this.projects
      .filter((project) => includeArchived || project.status === 'active')
      .map((project) => ({ project: this.project(project.id), stats: this.projectStats(project.id) }))
      .sort((a, b) =>
        ((b.stats.lastActivity ?? b.project.updatedAt) - (a.stats.lastActivity ?? a.project.updatedAt)) || (b.project.id - a.project.id));
  }

  checkPathsFree(paths, except) {
    for (const path of paths) {
      const owner = this.projects.find((project) => project.id !== except && project.paths.some((item) => item.toLowerCase() === path.toLowerCase()));
      if (owner) throw conflict(`The folder ${path} is already linked to project #${owner.id} ${owner.name}.`);
    }
  }

  createProject({ name, summary = '', paths = [] } = {}) {
    const cleanName = requiredText(name, 'Project name', Limits.projectName);
    const cleanSummary = optionalText(summary, 'Project summary', Limits.projectSummary);
    const cleanPaths = normalizeProjectPaths(paths);
    const existing = this.projects.find((project) => project.name.toLowerCase() === cleanName.toLowerCase());
    if (existing) throw conflict(`A project named "${cleanName}" already exists (#${existing.id}).`);
    this.checkPathsFree(cleanPaths, null);
    const now = this.clock();
    const row = { id: this.nextId.project++, name: cleanName, summary: cleanSummary, paths: cleanPaths, status: 'active', createdAt: now, updatedAt: now };
    this.projects.push(row);
    this.touch();
    return this.project(row.id);
  }

  updateProject(id, { name, summary, status, paths } = {}) {
    const row = this.projectRow(id);
    let changed = false;
    if (name != null) {
      const clean = requiredText(name, 'Project name', Limits.projectName);
      if (clean !== row.name) {
        const other = this.projects.find((project) => project.id !== id && project.name.toLowerCase() === clean.toLowerCase());
        if (other) throw conflict(`A project named "${clean}" already exists (#${other.id}).`);
        row.name = clean;
        changed = true;
      }
    }
    if (summary != null) {
      const clean = optionalText(summary, 'Project summary', Limits.projectSummary);
      if (clean !== row.summary) {
        row.summary = clean;
        changed = true;
      }
    }
    if (status != null) {
      if (status !== 'active' && status !== 'archived') throw invalid(`"${status}" is not a project status. Use active or archived.`);
      if (status !== row.status) {
        row.status = status;
        changed = true;
      }
    }
    if (paths != null) {
      const clean = normalizeProjectPaths(paths);
      const same = clean.length === row.paths.length && clean.every((path) => row.paths.includes(path));
      if (!same) {
        this.checkPathsFree(clean, id);
        row.paths = clean;
        changed = true;
      }
    }
    if (changed) {
      row.updatedAt = Math.max(this.clock(), row.updatedAt + 1);
      this.touch();
    }
    return this.project(id);
  }

  deleteProject(id) {
    this.projectRow(id);
    const gone = new Set(this.records.filter((record) => record.projectId === id).map((record) => record.id));
    this.records = this.records.filter((record) => !gone.has(record.id));
    this.links = this.links.filter((link) => !gone.has(link.sourceId) && !gone.has(link.targetId));
    this.versions = this.versions.filter((version) => !gone.has(version.recordId));
    this.projects = this.projects.filter((project) => project.id !== id);
    this.touch();
  }

  // MARK: Reading records

  list({ projectId = null, kinds = [], statuses = [], tag = null, includeSuperseded = true, sort = 'updated', limit = 200, offset = 0 } = {}) {
    if (projectId != null) this.projectRow(projectId);
    const { superseded } = this.facts();
    const wantedTag = tag?.trim().toLowerCase();
    const rows = this.records.filter((record) =>
      (projectId == null || record.projectId === projectId) &&
      (kinds.length === 0 || kinds.includes(record.kind)) &&
      (statuses.length === 0 || statuses.includes(record.status)) &&
      (!wantedTag || record.tags.some((item) => item.toLowerCase() === wantedTag)) &&
      (includeSuperseded || !superseded.has(record.id)));
    const key = sort === 'created' ? 'createdAt' : 'updatedAt';
    rows.sort((a, b) => (b[key] - a[key]) || (b.id - a.id));
    const count = Math.min(Math.max(limit, 0), Limits.listLimit);
    const from = Math.max(offset, 0);
    return rows.slice(from, from + count).map((row) => this.summary(row));
  }

  linksOf(id) {
    this.row(id);
    const order = new Map(RELATIONS.map((relation, index) => [relation, index]));
    return this.links
      .filter((link) => link.sourceId === id || link.targetId === id)
      .map((link) => {
        const isOutgoing = link.sourceId === id;
        const other = this.summary(this.row(isOutgoing ? link.targetId : link.sourceId));
        const phrase = isOutgoing || SYMMETRIC.has(link.relation) ? FORWARD[link.relation] : INVERSE[link.relation];
        return { link: { ...link }, other, isOutgoing, phrase };
      })
      .sort((a, b) => {
        if (a.isOutgoing !== b.isOutgoing) return a.isOutgoing ? -1 : 1;
        const byRelation = order.get(a.link.relation) - order.get(b.link.relation);
        if (byRelation !== 0) return byRelation;
        return (b.link.createdAt - a.link.createdAt) || (b.link.id - a.link.id);
      });
  }

  /** What the caller should know before continuing. Advisories never block a write. */
  advisories(id, agent = 'app') {
    const record = this.summary(this.row(id));
    if (isFinished(record.status)) return [];
    const result = [];
    if (record.kind === 'task' && record.paths.length > 0) {
      const holder = record.status === 'doing' ? (record.assignee ?? agent) : agent;
      const awaited = record.status === 'doing'
        ? new Set()
        : new Set(this.links.filter((link) => link.sourceId === id && link.relation === 'depends_on').map((link) => link.targetId));
      const others = this.records
        .filter((row) => row.projectId === record.projectId && row.status === 'doing' && row.id !== id)
        .sort((a, b) => ((a.claimedAt ?? 0) - (b.claimedAt ?? 0)) || (a.id - b.id));
      for (const row of others) {
        if ((row.assignee ?? '') === holder || awaited.has(row.id)) continue;
        const shared = sharedPaths(record.paths, row.paths);
        if (shared.length > 0) result.push({ kind: 'pathOverlap', other: this.summary(row), detail: shared.join(', ') });
      }
    }
    for (const link of this.links) {
      if (link.sourceId !== id || link.relation !== 'depends_on') continue;
      const target = this.row(link.targetId);
      if (!isFinished(target.status)) result.push({ kind: 'unfinishedDependency', other: this.summary(target), detail: link.note });
    }
    for (const link of this.links) {
      if (link.relation !== 'conflicts_with' || (link.sourceId !== id && link.targetId !== id)) continue;
      const other = this.row(link.sourceId === id ? link.targetId : link.sourceId);
      if (!isFinished(other.status)) result.push({ kind: 'conflict', other: this.summary(other), detail: link.note });
    }
    return result;
  }

  detail(id) {
    const row = this.row(id);
    const project = this.projectRow(row.projectId);
    return { record: this.full(row), project: { id: project.id, name: project.name }, links: this.linksOf(id), advisories: this.advisories(id) };
  }

  versionsOf(id) {
    this.row(id);
    return this.versions
      .filter((version) => version.recordId === id)
      .sort((a, b) => b.id - a.id)
      .slice(0, Limits.versionKeep)
      .map((version) => ({ ...version }));
  }

  tags(projectId = null) {
    if (projectId != null) this.projectRow(projectId);
    const counts = new Map();
    for (const record of this.records) {
      if (projectId != null && record.projectId !== projectId) continue;
      for (const tag of record.tags) {
        const key = tag.toLowerCase();
        const entry = counts.get(key) ?? { tag, count: 0 };
        if (tag < entry.tag) entry.tag = tag;
        entry.count += 1;
        counts.set(key, entry);
      }
    }
    return [...counts.values()].sort((a, b) => (b.count - a.count) || a.tag.toLowerCase().localeCompare(b.tag.toLowerCase()));
  }

  search({ text, projectId = null, kinds = [], statuses = [], tag = null, limit = 20 } = {}) {
    checkNoNUL(text ?? '', 'Search text');
    if (length(text ?? '') > Limits.searchQuery) throw invalid(`Search text is ${length(text)} characters long; the limit is ${Limits.searchQuery}.`);
    const terms = String(text ?? '').split(/\s+/u).filter(Boolean).slice(0, Limits.searchTerms).map((term) => term.toLowerCase());
    if (terms.length === 0) throw invalid('Search text is empty.');
    if (projectId != null) this.projectRow(projectId);
    const count = Math.min(Math.max(limit, 1), Limits.searchLimit);
    const wantedTag = tag?.trim().toLowerCase();
    const scored = [];
    for (const record of this.records) {
      if (projectId != null && record.projectId !== projectId) continue;
      if (kinds.length > 0 && !kinds.includes(record.kind)) continue;
      if (statuses.length > 0 && !statuses.includes(record.status)) continue;
      if (wantedTag && !record.tags.some((item) => item.toLowerCase() === wantedTag)) continue;
      const title = record.title.toLowerCase();
      const body = record.body.toLowerCase();
      const tags = record.tags.map((item) => item.toLowerCase());
      if (!terms.every((term) => title.includes(term) || body.includes(term) || tags.some((item) => item.includes(term)))) continue;
      scored.push({ record, inTitle: terms.filter((term) => title.includes(term)).length });
    }
    scored.sort((a, b) => (b.inTitle - a.inTitle) || (b.record.updatedAt - a.record.updatedAt) || (b.record.id - a.record.id));
    return scored.slice(0, count).map(({ record }) => {
      const characters = Array.from(record.body);
      const position = Array.from(record.body.toLowerCase().split(terms[0])[0]).length;
      const found = record.body.toLowerCase().includes(terms[0]);
      const start = found ? Math.max(0, position - 60) : 0;
      let snippet = oneLine(characters.slice(start, start + Limits.snippetChars).join(''));
      if (start > 0) snippet = '…' + snippet;
      if (start + Limits.snippetChars < characters.length) snippet += '…';
      return { record: this.summary(record), snippet };
    });
  }

  similar({ title, tags = [], projectId, exclude = [], limit = 5 }) {
    const wanted = bigrams(`${title ?? ''} ${tags.join(' ')}`);
    if (wanted.size === 0 || limit <= 0) return [];
    const skip = new Set(exclude);
    const candidates = this.records
      .filter((record) => record.projectId === projectId)
      .sort((a, b) => (b.updatedAt - a.updatedAt) || (b.id - a.id));
    const scored = [];
    candidates.forEach((record, order) => {
      if (skip.has(record.id)) return;
      const score = dice(wanted, bigrams(`${record.title} ${record.tags.join(' ')}`));
      if (score >= Limits.similarThreshold) scored.push({ record, score, order });
    });
    scored.sort((a, b) => (b.score - a.score) || (a.order - b.order));
    return scored.slice(0, limit).map(({ record, score }) => ({ record: this.summary(record), score }));
  }

  // MARK: Writing records

  create(draft, agent = 'app') {
    if (draft == null || typeof draft !== 'object') throw invalid('The record is missing.');
    if (!KINDS.includes(draft.kind)) throw invalid(`"${draft.kind}" is not a kind. Use one of: ${KINDS.join(', ')}.`);
    const status = draft.status ?? 'open';
    if (!STATUSES.includes(status)) throw invalid(`"${status}" is not a status. Use one of: ${STATUSES.join(', ')}.`);
    const title = requiredText(draft.title, 'Title', Limits.title);
    const body = verbatimText(draft.body ?? '', 'Body', Limits.body);
    const tags = normalizeTags(draft.tags);
    const paths = normalizeRecordPaths(draft.paths);
    const links = draft.links ?? [];
    if (!Array.isArray(links)) throw invalid('Links must be a list.');
    if (links.length > Limits.draftLinks) throw invalid(`A record can be saved with at most ${Limits.draftLinks} links; got ${links.length}.`);
    const wanted = links.map((link) => {
      if (!RELATIONS.includes(link?.relation)) throw invalid(`"${link?.relation}" is not a relation. Use one of: ${RELATIONS.join(', ')}.`);
      return { to: Number(link.to), relation: link.relation, note: optionalText(link.note, 'Link note', Limits.linkNote) };
    });
    if (draft.parent != null) wanted.unshift({ to: Number(draft.parent), relation: 'part_of', note: '' });
    this.projectRow(draft.projectId);

    const now = this.clock();
    const windowStart = now - Limits.dedupeWindowSeconds * 1000;
    const same = (a, b) => a.length === b.length && a.every((item, index) => item === b[index]);
    const twin = [...this.records].reverse().find((record) =>
      record.projectId === draft.projectId && record.kind === draft.kind && record.title === title && record.body === body &&
      same(record.tags, tags) && same(record.paths, paths) && record.status === status && record.source === agent &&
      record.createdAt >= windowStart);
    if (twin) {
      const made = [];
      let wrote = false;
      for (const link of wanted) {
        const added = this.insertLink(twin.id, link.to, link.relation, link.note, agent);
        if (added.wrote) wrote = true;
        if (!made.some((item) => item.id === added.link.id)) made.push(added.link);
      }
      if (wrote) this.touch();
      return { record: this.full(twin), links: made, deduplicated: true, similar: [], advisories: this.advisories(twin.id, agent) };
    }

    // Validate the links before anything is stored, as one transaction would.
    for (const link of wanted) this.row(link.to);
    const claim = status === 'doing';
    if (claim) this.endedSessions.delete(agent);
    const row = {
      id: this.nextId.record++, projectId: draft.projectId, kind: draft.kind, status, title, body, tags, paths,
      source: agent, assignee: claim ? agent : null, claimedAt: claim ? now : null, rev: 1,
      createdAt: now, updatedAt: now, updatedBy: agent,
    };
    this.records.push(row);
    this.derived = null;
    const made = [];
    try {
      for (const link of wanted) {
        const added = this.insertLink(row.id, link.to, link.relation, link.note, agent);
        if (!made.some((item) => item.id === added.link.id)) made.push(added.link);
      }
    } catch (error) {
      // Roll back: nothing of a failed save stays.
      this.records = this.records.filter((record) => record.id !== row.id);
      this.links = this.links.filter((link) => link.sourceId !== row.id && link.targetId !== row.id);
      this.derived = null;
      throw error;
    }
    this.touch();
    return {
      record: this.full(row),
      links: made,
      deduplicated: false,
      similar: this.similar({ title, tags, projectId: row.projectId, exclude: [row.id] }),
      advisories: this.advisories(row.id, agent),
    };
  }

  /**
   * Changes a record. `takeover` lets the caller replace another agent's claim; the app
   * always passes it for a status change, because that is the person's decision.
   */
  update(id, patch, agent = 'app', { takeover = false } = {}) {
    if (patch == null || typeof patch !== 'object') throw invalid('The change is missing.');
    if (patch.body != null && patch.append != null) throw invalid('Pass either body (replace the text) or append (add to it), not both.');
    const title = patch.title != null ? requiredText(patch.title, 'Title', Limits.title) : null;
    const body = patch.body != null ? verbatimText(patch.body, 'Body', Limits.body) : null;
    const append = patch.append != null ? verbatimText(patch.append, 'Appended text', Limits.body) : null;
    if (patch.kind != null && !KINDS.includes(patch.kind)) throw invalid(`"${patch.kind}" is not a kind. Use one of: ${KINDS.join(', ')}.`);
    if (patch.status != null && !STATUSES.includes(patch.status)) throw invalid(`"${patch.status}" is not a status. Use one of: ${STATUSES.join(', ')}.`);
    const tags = patch.tags != null ? normalizeTags(patch.tags) : null;
    const paths = patch.paths != null ? normalizeRecordPaths(patch.paths) : null;

    const row = this.row(id);
    // An agent that writes is there: whatever its label still holds has a session behind it again.
    this.endedSessions.delete(agent);
    if (patch.expectedRev != null && patch.expectedRev !== row.rev) {
      throw conflict(`#${id} changed since you read it (it is at revision ${row.rev}, you expected ${patch.expectedRev}). Read it again and redo the change.`);
    }
    const now = this.clock();
    const same = (a, b) => a.length === b.length && a.every((item, index) => item === b[index]);
    const before = {};
    const next = {};

    if (title != null && title !== row.title) { before.title = row.title; next.title = title; }
    if (body != null && body !== row.body) { before.body = row.body; next.body = body; }
    if (append != null && append !== '') {
      const added = row.body === '' ? length(append) : length(row.body) + 2 + length(append);
      if (added > Limits.body) throw invalid(`Appending ${length(append)} characters would make #${id} ${added} characters long; the limit is ${Limits.body}.`);
      before.body = row.body;
      next.body = row.body === '' ? append : `${row.body}\n\n${append}`;
    }
    if (patch.kind != null && patch.kind !== row.kind) { before.kind = row.kind; next.kind = patch.kind; }
    if (tags != null && !same(tags, row.tags)) { before.tags = [...row.tags]; next.tags = tags; }
    if (paths != null && !same(paths, row.paths)) { before.paths = [...row.paths]; next.paths = paths; }

    const heldByOther = row.status === 'doing' && row.assignee != null && row.assignee !== agent;
    const holder = row.assignee ?? '';
    const claimed = row.claimedAt != null ? `, claimed ${agoPhrase(row.claimedAt, now)}` : '';
    let movedFrom = null;
    if (patch.projectId != null && patch.projectId !== row.projectId) {
      const target = this.projectRow(patch.projectId);
      if (target.status === 'archived') throw conflict(`Project #${target.id} is archived, so nothing is moved into it. Unarchive it first.`);
      if (heldByOther && !takeover) {
        throw conflict(`#${id} is in progress by ${holder}${claimed}, so it stays in its project. Leave it there, or take it over if that session is gone.`);
      }
      before.projectId = row.projectId;
      next.projectId = patch.projectId;
      movedFrom = row.projectId;
    }

    if (patch.status != null) {
      if (heldByOther && !takeover) {
        throw conflict(`#${id} is in progress by ${holder}${claimed}. Pick other work, or take it over if that session is gone.`);
      }
      let claims = false;
      let clears = false;
      if (patch.status === 'doing') claims = row.status !== 'doing' || heldByOther || row.assignee == null;
      else if (row.status === 'doing') clears = true;
      if (patch.status !== row.status) { before.status = row.status; next.status = patch.status; }
      if (claims) {
        if (row.assignee !== agent) before.assignee = row.assignee ?? undefined;
        next.assignee = agent;
        next.claimedAt = now;
        // Whoever claims is there: a label seen again is a session that runs.
        this.endedSessions.delete(agent);
        row.session = null;
      } else if (clears) {
        if (row.assignee != null) before.assignee = row.assignee;
        next.assignee = null;
        next.claimedAt = null;
        row.session = null;
      }
    }

    if (Object.keys(next).length === 0) {
      return { record: this.full(row), changed: false, advisories: this.advisories(id, agent), movedFrom: null };
    }
    const onlyMoved = movedFrom != null && Object.keys(next).length === 1;
    const changedAt = Math.max(now, row.updatedAt + 1);
    const version = { id: this.nextId.version++, recordId: id, rev: row.rev, actor: agent, changedAt };
    for (const [field, value] of Object.entries(before)) {
      if (value !== undefined) version[field] = value;
    }
    if (Object.keys(version).length > 5) this.versions.push(version);
    Object.assign(row, next);
    row.rev += 1;
    if (!onlyMoved) {
      row.updatedAt = changedAt;
      row.updatedBy = agent;
    }
    this.touch();
    return { record: this.full(row), changed: true, advisories: this.advisories(id, agent), movedFrom };
  }

  deleteRecord(id) {
    this.row(id);
    this.records = this.records.filter((record) => record.id !== id);
    this.links = this.links.filter((link) => link.sourceId !== id && link.targetId !== id);
    this.versions = this.versions.filter((version) => version.recordId !== id);
    this.touch();
  }

  // MARK: Links

  insertLink(from, to, relation, note, agent) {
    if (!Number.isInteger(from) || !Number.isInteger(to)) throw invalid('A link needs the numbers of two records.');
    if (from === to) throw invalid(`A record cannot be linked to itself (#${from}).`);
    this.row(from);
    this.row(to);
    const [source, target] = SYMMETRIC.has(relation) && from > to ? [to, from] : [from, to];
    const existing = this.links.find((link) => link.sourceId === source && link.targetId === target && link.relation === relation);
    if (existing) {
      if (note !== '' && note !== existing.note) {
        existing.note = note;
        return { link: { ...existing }, wrote: true };
      }
      return { link: { ...existing }, wrote: false };
    }
    if (!SYMMETRIC.has(relation)) this.rejectCycle(source, target, relation);
    const link = { id: this.nextId.link++, sourceId: source, targetId: target, relation, note, createdBy: agent, createdAt: this.clock() };
    this.links.push(link);
    this.derived = null;
    return { link: { ...link }, wrote: true };
  }

  /** Adding `source -> target` closes a cycle when `source` is already reachable from `target`. */
  rejectCycle(source, target, relation) {
    const parent = new Map();
    const queue = [target];
    const visited = new Set([target]);
    let found = false;
    for (let index = 0; index < queue.length && !found; index += 1) {
      const node = queue[index];
      for (const link of this.links) {
        if (link.sourceId !== node || link.relation !== relation || visited.has(link.targetId)) continue;
        visited.add(link.targetId);
        parent.set(link.targetId, node);
        if (link.targetId === source) {
          found = true;
          break;
        }
        queue.push(link.targetId);
      }
    }
    if (!found) return;
    const chain = [source];
    let current = source;
    while (parent.has(current)) {
      current = parent.get(current);
      chain.push(current);
    }
    chain.reverse();
    const phrase = FORWARD[relation];
    const path = [...chain, target].map((id) => `#${id}`).join(` ${phrase} `);
    throw conflict(`Linking #${source} ${phrase} #${target} would close a cycle: ${path}. Remove one of those links first, or link the other way round.`);
  }

  link({ from, to, relation, note = '' } = {}, agent = 'app') {
    if (!RELATIONS.includes(relation)) throw invalid(`"${relation}" is not a relation. Use one of: ${RELATIONS.join(', ')}.`);
    const clean = optionalText(note, 'Link note', Limits.linkNote);
    const added = this.insertLink(Number(from), Number(to), relation, clean, agent);
    if (added.wrote) this.touch();
    return added.link;
  }

  unlink(id) {
    if (!this.links.some((link) => link.id === id)) throw notFound(`No link #${id}.`);
    this.links = this.links.filter((link) => link.id !== id);
    this.touch();
  }

  // MARK: Overview, graph, export (Store+Overview.swift)

  overview(projectId) {
    const project = this.project(projectId);
    const stats = this.projectStats(projectId);
    const { superseded } = this.facts();
    const mine = this.records.filter((record) => record.projectId === projectId);
    const kindCounts = Object.fromEntries(KINDS.map((kind) => [kind, mine.filter((record) => record.kind === kind).length]));
    const byId = [...mine].sort((a, b) => a.id - b.id);

    const allDoing = mine
      .filter((record) => record.status === 'doing')
      .sort((a, b) => ((a.claimedAt ?? a.updatedAt) - (b.claimedAt ?? b.updatedAt)) || (a.id - b.id));
    const doing = allDoing.slice(0, Limits.overviewDoing);

    const waitsOn = (record) => this.links
      .filter((link) => link.sourceId === record.id && link.relation === 'depends_on')
      .map((link) => this.row(link.targetId))
      .filter((target) => !isFinished(target.status));
    const ready = byId
      .filter((record) => record.kind === 'task' && record.status === 'open' && waitsOn(record).length === 0 && !superseded.has(record.id))
      .slice(0, Limits.overviewReady);
    const blocked = byId
      .filter((record) => record.kind === 'task' && (record.status === 'open' || record.status === 'doing') && waitsOn(record).length > 0)
      .slice(0, Limits.overviewBlocked)
      .map((record) => ({ record: this.summary(record), waitingOn: waitsOn(record).map((target) => this.summary(target)) }));

    const collisions = [...this.links]
      .filter((link) => link.relation === 'conflicts_with')
      .sort((a, b) => b.id - a.id)
      .map((link) => ({ link, a: this.row(link.sourceId), b: this.row(link.targetId) }))
      .filter(({ a, b }) => a.projectId === projectId && b.projectId === projectId && !isFinished(a.status) && !isFinished(b.status))
      .slice(0, Limits.overviewCollisions)
      .map(({ link, a, b }) => ({ first: this.summary(a), second: this.summary(b), kind: 'conflict', detail: link.note }));
    outer: for (let i = 0; i < allDoing.length; i += 1) {
      for (let j = i + 1; j < allDoing.length; j += 1) {
        if (collisions.length >= Limits.overviewCollisions) break outer;
        const a = allDoing[i];
        const b = allDoing[j];
        if ((a.assignee ?? '') === (b.assignee ?? '')) continue;
        const shared = sharedPaths(a.paths, b.paths);
        if (shared.length > 0) {
          collisions.push({ first: this.summary(a), second: this.summary(b), kind: 'pathOverlap', detail: shared.join(', ') });
        }
      }
    }

    const decisions = mine
      .filter((record) => record.kind === 'decision' && record.status !== 'dropped' && !superseded.has(record.id))
      .sort((a, b) => (b.updatedAt - a.updatedAt) || (b.id - a.id))
      .slice(0, Limits.overviewDecisions);

    const listed = new Set([...doing, ...ready, ...decisions].map((record) => record.id));
    for (const item of blocked) listed.add(item.record.id);
    for (const item of collisions) {
      listed.add(item.first.id);
      listed.add(item.second.id);
    }
    const recent = [...mine]
      .sort((a, b) => (b.updatedAt - a.updatedAt) || (b.id - a.id))
      .filter((record) => !listed.has(record.id))
      .slice(0, Limits.overviewRecent);

    const shown = new Set([...listed, ...recent.map((record) => record.id)]);
    const parents = {};
    const parentIds = new Set();
    for (const link of [...this.links].sort((a, b) => a.id - b.id)) {
      if (link.relation !== 'part_of' || !shown.has(link.sourceId)) continue;
      (parents[link.sourceId] ??= []).push(link.targetId);
      parentIds.add(link.targetId);
    }
    return {
      project, stats, kindCounts,
      doing: doing.map((record) => this.summary(record)),
      ready: ready.map((record) => this.summary(record)),
      blocked, collisions,
      decisions: decisions.map((record) => this.summary(record)),
      recent: recent.map((record) => this.summary(record)),
      parents,
      // Not in docs/HTTP-API.md yet: the records named in `parents`, so a parent can be shown by name.
      parentRecords: [...parentIds].sort((a, b) => a - b).map((id) => this.summary(this.row(id))),
    };
  }

  graph(projectId = null) {
    if (projectId != null) this.projectRow(projectId);
    const scoped = this.records.filter((record) => projectId == null || record.projectId === projectId);
    const records = [...scoped].sort((a, b) => (b.updatedAt - a.updatedAt) || (b.id - a.id)).slice(0, Limits.graphRecords);
    const ids = new Set(records.map((record) => record.id));
    return {
      records: records.map((record) => this.summary(record)),
      links: this.links.filter((link) => ids.has(link.sourceId) && ids.has(link.targetId)).sort((a, b) => a.id - b.id).map((link) => ({ ...link })),
      truncated: scoped.length > Limits.graphRecords,
    };
  }

  now() {
    const projects = this.projectList(false);
    const names = new Map(projects.map((item) => [item.project.id, item.project.name]));
    const doing = this.records
      .filter((record) => record.status === 'doing' && names.has(record.projectId))
      .sort((a, b) => ((a.claimedAt ?? a.updatedAt) - (b.claimedAt ?? b.updatedAt)) || (a.id - b.id))
      .map((record) => ({ record: this.summary(record), projectName: names.get(record.projectId) }));
    return { dataVersion: this.dataVersion, doing, projects };
  }

  /** The project's state as `troy_context` prints it; with `sessionStart`, as the hook prints it. */
  contextText(projectId, { sessionStart = false, maxChars = 6000 } = {}) {
    const overview = this.overview(projectId);
    const now = this.clock();
    const { project, stats } = overview;
    const isStale = (record) => record.status === 'doing' && record.claimedAt != null && now - record.claimedAt > Limits.staleClaimHours * 3_600_000;
    const tagline = (record) => {
      let inner = `${record.kind}/${record.status}`;
      if (record.status === 'doing' && record.assignee) {
        inner += ` by ${record.assignee}`;
        if (record.claimedAt != null) inner += `, ${shortAge(record.claimedAt, now)}`;
        if (isStale(record)) inner += ', stale';
      }
      if (record.isSuperseded) inner += ', superseded';
      return `[${inner}]`;
    };
    const pathsSuffix = (paths, limit = 60) => {
      if (paths.length === 0) return '';
      let first = paths[0];
      if (length(first) > limit) first = '…' + Array.from(first).slice(-(limit - 1)).join('');
      const shown = [first];
      let used = length(first);
      for (const path of paths.slice(1)) {
        if (used + 2 + length(path) > limit) break;
        shown.push(path);
        used += 2 + length(path);
      }
      const left = paths.length - shown.length;
      return `${DOT}paths: ${shown.join(', ')}${left > 0 ? ` +${left}` : ''}`;
    };

    let header = (sessionStart ? SESSION_START_LINE + '\n' : '') + `Project #${project.id} "${project.name}"`;
    if (project.paths.length > 0) header += DASH + clip(project.paths.join(', '), 200);
    const facts = [plural(stats.records, 'record'), `${stats.openTasks} open ${stats.openTasks === 1 ? 'task' : 'tasks'}`, `${stats.doing} in progress`];
    facts.push(stats.lastActivity != null ? `last activity ${agoPhrase(stats.lastActivity, now)}` : 'no activity yet');
    header += '\n' + facts.join(DOT);
    const footer = `Keep this current without being asked: troy_save {"project":${project.id},…} each decision, finding and finished piece of work as it happens, and claim a task with troy_update before working on it. Read bodies with troy_read {"ids":[…]}.`;
    let summary = clip(oneLine(project.summary), 240);
    const room = maxChars - length(header) - length(footer) - 3;
    if (length(summary) > room) summary = room >= 20 ? clip(summary, room) : '';
    if (summary !== '') header += '\n' + summary;

    const parentSuffix = (id) => {
      const parents = overview.parents[id];
      return parents && parents.length > 0 ? `${DOT}part of ${parents.map((parent) => `#${parent}`).join(', ')}` : '';
    };
    const sections = [
      { title: 'IN PROGRESS', lines: overview.doing.map((record) => {
        let line = `#${record.id} ${record.title}`;
        if (record.assignee) {
          let who = record.assignee;
          if (record.claimedAt != null) who += `, ${shortAge(record.claimedAt, now)}`;
          if (isStale(record)) who += ', stale';
          line += DASH + who;
        }
        line += parentSuffix(record.id);
        if (record.paths.length > 0) line += `${DOT}paths: ${record.paths.slice(0, 3).join(', ')}`;
        return line;
      }) },
      { title: 'READY', lines: overview.ready.map((record) => `#${record.id} ${record.title}${parentSuffix(record.id)}`) },
      { title: 'BLOCKED', lines: overview.blocked.map((item) =>
        `#${item.record.id} ${item.record.title}${DASH}waits on ${item.waitingOn.map((record) => `#${record.id}`).join(', ')}`) },
      { title: 'WATCH OUT', lines: overview.collisions.map((collision) => {
        const detail = oneLine(collision.detail);
        if (collision.kind === 'pathOverlap') {
          return `#${collision.first.id} and #${collision.second.id} are both in progress and touch ${detail === '' ? 'the same files' : detail}`;
        }
        return `#${collision.first.id} conflicts with #${collision.second.id}${detail === '' ? '' : ': ' + detail}`;
      }) },
      { title: 'DECISIONS IN EFFECT', lines: overview.decisions.map((record) => `#${record.id} ${record.title} (${isoDate(record.createdAt)})`) },
      { title: 'RECENT', lines: overview.recent.filter((record) => !record.isSuperseded).map((record) =>
        `#${record.id} ${tagline(record)} ${record.title}${DOT}${shortAge(record.updatedAt, now)}${pathsSuffix(record.paths)}`) },
    ].filter((section) => section.lines.length > 0);

    const block = (section, lines = section.lines.length) => section.title + '\n' + section.lines.slice(0, lines).join('\n');
    const assemble = (blocks) => [header, ...blocks, footer].join('\n\n');
    const whole = assemble(sections.map((section) => block(section)));
    if (length(whole) <= maxChars) return whole;

    let budget = maxChars - length(header) - length(footer) - 4 - 170;
    const blocks = [];
    const dropped = [];
    let stopped = false;
    for (const section of sections) {
      if (stopped) {
        dropped.push(`${section.title} (${section.lines.length})`);
        continue;
      }
      const all = block(section);
      if (length(all) + 2 <= budget) {
        blocks.push(all);
        budget -= length(all) + 2;
        continue;
      }
      stopped = true;
      let kept = 0;
      let used = length(section.title) + 1;
      for (const line of section.lines) {
        if (used + length(line) + 1 > budget - 40) break;
        used += length(line) + 1;
        kept += 1;
      }
      if (kept > 0) blocks.push(`${block(section, kept)}\n… ${section.lines.length - kept} more not shown (raise max_chars)`);
      else dropped.push(`${section.title} (${section.lines.length})`);
    }
    if (dropped.length > 0) blocks.push(`Left out to stay within max_chars: ${dropped.join(', ')}. Raise max_chars, or use troy_search.`);
    return assemble(blocks);
  }

  brief(projectId, sessionStart = false) {
    const text = this.contextText(projectId, { sessionStart });
    return { text, chars: length(text), tokens: estimateTokens(text) };
  }

  /** Every record and link as Markdown: one project, or all of them. */
  exportMarkdown(projectId = null) {
    const projects = projectId != null ? [this.project(projectId)] : this.projects.map((project) => this.project(project.id)).sort((a, b) => a.id - b.id);
    const when = (moment) => new Date(moment).toISOString().replace(/\.\d{3}Z$/, 'Z');
    let out = `# Troy export\n\nExported ${when(this.clock())}. ${projects.length} project${projects.length === 1 ? '' : 's'}.\n`;
    for (const project of projects) {
      out += `\n## Project #${project.id} ${project.name}\n\n`;
      if (project.status === 'archived') out += 'Archived.\n';
      if (project.summary !== '') out += project.summary + '\n\n';
      if (project.paths.length > 0) out += `Folders: ${project.paths.join(', ')}\n`;
      const rows = this.records.filter((record) => record.projectId === project.id).sort((a, b) => a.id - b.id);
      out += `\n${rows.length} record${rows.length === 1 ? '' : 's'}.\n`;
      for (const row of rows) {
        const record = this.summary(row);
        let status = record.status;
        if (record.assignee && record.status === 'doing') status += ` by ${record.assignee}`;
        if (record.isSuperseded) status += ', superseded';
        out += `\n### #${record.id} ${record.title}\n\n- kind: ${record.kind}\n- status: ${status}\n`;
        out += `- tags: ${record.tags.length === 0 ? 'none' : record.tags.join(', ')}\n`;
        if (record.paths.length > 0) out += `- paths: ${record.paths.join(', ')}\n`;
        out += `- created ${when(record.createdAt)} by ${record.source === '' ? 'unknown' : record.source}; updated ${when(record.updatedAt)}\n`;
        if (row.body !== '') out += `\n${row.body}\n`;
      }
    }
    const ids = projectId != null ? new Set(this.records.filter((record) => record.projectId === projectId).map((record) => record.id)) : null;
    const links = this.links.filter((link) => !ids || ids.has(link.sourceId) || ids.has(link.targetId)).sort((a, b) => a.id - b.id);
    out += '\n## Links\n\n';
    if (links.length === 0) out += 'None.\n';
    for (const link of links) {
      out += `- #${link.sourceId} ${link.relation} #${link.targetId}${link.note === '' ? '' : DASH + link.note}\n`;
    }
    return out;
  }
}

// MARK: Seeding

const UNITS = { m: 60_000, h: 3_600_000, d: 86_400_000, w: 7 * 86_400_000 };

/** "40m", "2h", "3d" or "2w" as milliseconds. */
export function span(text) {
  const match = /^(\d+(?:\.\d+)?)([mhdw])$/.exec(String(text));
  if (!match) throw new Error(`"${text}" is not a time span. Write 40m, 2h, 3d or 2w.`);
  return Math.round(Number(match[1]) * UNITS[match[2]]);
}

const pick = (value, lang) => (value != null && typeof value === 'object' && !Array.isArray(value) ? value[lang] ?? value.en : value);

/**
 * Adds one fixture project. Records are listed oldest first; a record may name records that
 * come later, because links are made once every record exists.
 *
 * Record fields: key, kind, status, title, body, tags, paths, by, parent, links
 * ([{ to, relation, note }]), created / updated / claimed (how long ago, as "3d"), holder
 * (who holds it, when not `by`), session ("live", "ended" or "unknown": whether the session
 * that claimed it is still there), and steps ([{ ago, by, patch }]): changes replayed after
 * creation, so the record has a history.
 */
export function seedProject(store, fixture, { lang = 'en', now = store.clock() } = {}) {
  const name = pick(fixture.name, lang);
  const existing = store.projects.find((project) => project.name.toLowerCase() === name.toLowerCase());
  if (existing) return store.project(existing.id);

  // "order": "created" numbers the records by age, so a fixture can be written grouped by topic.
  const listed = fixture.order === 'created'
    ? fixture.records.map((item, index) => ({ item, index }))
      .sort((a, b) => (span(b.item.created) - span(a.item.created)) || (a.index - b.index))
      .map((entry) => entry.item)
    : fixture.records;
  const total = listed.length;
  // Without explicit times, records spread over the project's age, oldest first.
  const ageOf = (index) => {
    const oldest = span(fixture.age ?? '9d');
    return Math.round(oldest * Math.pow((total - index) / total, 1.6)) + 7 * 60_000;
  };
  // A folder belongs to one project: the example added a second time, in the other language, goes without.
  const taken = new Set(store.projects.flatMap((project) => project.paths.map((path) => path.toLowerCase())));
  const paths = (fixture.paths ?? []).filter((path) => !taken.has(path.toLowerCase()));
  const project = store.at(now - span(fixture.age ?? '9d') - 3_600_000, () =>
    store.createProject({ name, summary: pick(fixture.summary ?? '', lang), paths }));

  const ids = new Map();
  listed.forEach((item, index) => {
    const createdAt = now - (item.created ? span(item.created) : ageOf(index));
    const steps = item.steps ?? [];
    const first = steps.length > 0 && item.start ? { ...item, ...item.start } : item;
    const result = store.at(createdAt, () => store.create({
      projectId: project.id,
      kind: first.kind,
      title: pick(first.title, lang),
      body: pick(first.body ?? '', lang),
      tags: first.tags ?? [],
      paths: first.paths ?? [],
      status: steps.length > 0 && item.start ? (first.status ?? 'open') : (item.status ?? 'open'),
    }, item.by ?? 'claude-code/a3f'));
    ids.set(item.key, result.record.id);
  });

  listed.forEach((item, index) => {
    const id = ids.get(item.key);
    const createdAt = store.row(id).createdAt;
    const wanted = [...(item.links ?? [])];
    if (item.parent) wanted.unshift({ to: item.parent, relation: 'part_of' });
    for (const link of wanted) {
      const to = ids.get(link.to);
      if (to == null) throw new Error(`Fixture record "${item.key}" links to unknown record "${link.to}".`);
      store.at(createdAt, () => store.insertLink(id, to, link.relation, pick(link.note ?? '', lang), item.by ?? 'claude-code/a3f'));
    }
    for (const step of item.steps ?? []) {
      const patch = { ...step.patch };
      for (const field of ['title', 'body', 'append']) {
        if (patch[field] != null) patch[field] = pick(patch[field], lang);
      }
      store.at(now - span(step.ago), () => store.update(id, patch, step.by ?? item.by ?? 'claude-code/a3f', { takeover: true }));
    }
    const row = store.row(id);
    if (item.holder && row.status === 'doing') row.assignee = item.holder;
    if (item.claimed && row.status === 'doing') row.claimedAt = now - span(item.claimed);
    if (item.session && row.status === 'doing') row.session = item.session;
    if (item.updated) row.updatedAt = now - span(item.updated);
    else if ((item.steps ?? []).length === 0) {
      // Finished work was touched again when it was closed; the rest sits where it was made.
      const drift = isFinished(row.status) ? 0.45 : row.status === 'doing' ? 0.9 : 0.12;
      row.updatedAt = Math.min(now - 60_000, row.createdAt + Math.round((now - row.createdAt) * drift * ((index % 5) + 1) / 5));
    }
    if (row.status === 'doing' && row.claimedAt != null) row.updatedAt = Math.max(row.updatedAt, row.claimedAt);
  });

  if (fixture.status === 'archived') store.projectRow(project.id).status = 'archived';
  store.touch();
  return store.project(project.id);
}
