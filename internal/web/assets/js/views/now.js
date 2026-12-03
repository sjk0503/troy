// "Now": what is going on in a project, in the order a person asks about it. In progress
// first and largest, then what can start and what is blocked, then what collides, then the
// decisions in effect and what changed recently.

import { h, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { ago, displayWidth, homeRelative, count as formatCount } from '../format.js';
import { query, queryFrom, retry } from '../state.js';
import { invalidate } from '../render.js';
import { byHolder, hasEnded, overviewIndex, packColumns, waitingOn, collisionsOf, titleParts } from '../model.js';
import {
  agent, agentName, ageLabel, button, claimAge, counted, emptyState, holderNote, kindIcon, kindName, kindPlural, loadError, pathList, recordGlyph, recordId,
  releaseButton, skeleton, staleMark, stateGlyph, stateHint, stateName, titleLine,
} from '../components.js';
import { copyBrief, recordHref, recordsHref, projectHref } from '../actions.js';
import { currentRoute } from '../router.js';
import { claimedWork, totals } from '../shell.js';
import { newRecord } from '../editors/record.js';
import { editProject, newProject } from '../editors/project.js';
import { showAgentView } from '../brief.js';

const KINDS = ['task', 'decision', 'note', 'result', 'prompt'];

/** Sections the person opened all the way, by project and section. */
const expanded = new Set();
/** Summaries shown in full, by project. */
const summaryOpen = new Set();

function isExpanded(key) {
  return expanded.has(key);
}

function toggle(key) {
  if (expanded.has(key)) expanded.delete(key);
  else expanded.add(key);
  invalidate();
}

// MARK: Shared rows

function recordAnchor(record, route, className, children, extra = {}) {
  return h('a', {
    class: cx(className, route.record === record.id && 'is-selected'), href: recordHref(record, route), title: record.title, ...extra,
  }, children);
}

/** One line: status glyph, short title, number. */
function compactRow(record, state, route, { showKind = false, trailing = null } = {}) {
  return recordAnchor(record, route, cx('row', `row-${state}`), [
    stateGlyph(state),
    showKind && kindIcon(record.kind),
    titleLine(record, { class: 'row-title' }),
    trailing,
    recordId(record.id),
  ], { key: `r${record.id}` });
}

function sectionHead(title, count, { tone = '', hint = '', glyph = null, capped = false } = {}) {
  return h('div', { class: cx('section-head', tone && `tone-${tone}`), title: hint || null },
    glyph,
    h('h2', { class: 'section-title' }, title),
    count != null && h('span', { class: 'section-count' }, capped ? `${count}+` : String(count)));
}

/** A list that shows its first rows and offers the rest. */
function limited(key, items, limit, render, more = null) {
  const open = isExpanded(key);
  const shown = open ? items : items.slice(0, limit);
  return [
    shown.map(render),
    (items.length > limit || more) && h('div', { class: 'list-more' },
      items.length > limit && h('button', { class: 'link-btn', type: 'button', onClick: () => toggle(key), 'aria-expanded': String(open) },
        open ? L('Show fewer', '접기') : L(`Show ${items.length - limit} more`, `${items.length - limit}개 더 보기`)),
      more),
  ];
}

// MARK: In progress

/** The same warnings as small marks, for the compact card: what, and with which record. */
function cardMarks(record, overview, route) {
  const marks = [];
  for (const needed of waitingOn(overview, record.id)) {
    marks.push(h('a', {
      class: 'card-mark mark-wait', key: `w${needed.id}`, href: recordHref(needed, route),
      title: L(`Waits on "${needed.title}", which is not finished`, `"${needed.title}" 완료를 기다리는 중`),
    }, icon('blocked', { size: 12 }), L(`waits on #${needed.id}`, `#${needed.id} 기다리는 중`)));
  }
  for (const collision of collisionsOf(overview, record.id)) {
    const other = collision.other;
    marks.push(h('a', {
      class: 'card-mark mark-collide', key: `c${other.id}`, href: recordHref(other, route),
      title: collision.kind === 'pathOverlap'
        ? L(`Changes the same files as "${other.title}": ${collision.detail}`, `"${other.title}"와 같은 파일을 고치는 중: ${collision.detail}`)
        : L(`Conflicts with "${other.title}"`, `"${other.title}"와 충돌`),
    }, icon('warning', { size: 12 }), collision.kind === 'pathOverlap'
      ? L(`same files as #${other.id}`, `#${other.id}와 같은 파일`) : L(`conflicts with #${other.id}`, `#${other.id}와 충돌`)));
  }
  return marks.length > 0 ? h('div', { class: 'card-marks' }, marks) : null;
}

/** A sentence for one thing an in-progress record should watch out for. */
function cardWarnings(record, overview, route) {
  const notes = [];
  for (const needed of waitingOn(overview, record.id)) {
    notes.push(h('div', { class: 'card-note note-wait', key: `w${needed.id}` },
      icon('blocked', { size: 14 }),
      h('span', null,
        L('Waits on ', '먼저 끝나야 함: '),
        h('a', { class: 'inline-record', href: recordHref(needed, route), title: needed.title }, needed.headline),
        ' ',
        h('span', { class: 'note-state' }, hasEnded(needed)
          ? L(`(session ended${needed.assignee ? ', ' + agentName(needed.assignee) : ''})`, `(세션 종료${needed.assignee ? ', ' + agentName(needed.assignee) : ''})`)
          : needed.status === 'doing'
            ? L(`(in progress${needed.assignee ? ', ' + agentName(needed.assignee) : ''})`, `(진행 중${needed.assignee ? ', ' + agentName(needed.assignee) : ''})`)
            : L('(not started)', '(시작 전)')))));
  }
  for (const collision of collisionsOf(overview, record.id)) {
    const other = collision.other;
    if (collision.kind === 'pathOverlap') {
      notes.push(h('div', { class: 'card-note note-collide', key: `c${other.id}` },
        icon('warning', { size: 14 }),
        h('span', null,
          L('Same files as ', hasEnded(other) ? '같은 파일을 건드리던 작업: ' : '같은 파일 작업 중: '),
          h('a', { class: 'inline-record', href: recordHref(other, route), title: other.title }, other.headline),
          other.assignee ? ` (${agentName(other.assignee)}${holderNote(other)})` : '',
          collision.detail && [': ', h('code', { class: 'path' }, collision.detail)])));
    } else if (collision.kind === 'conflict') {
      notes.push(h('div', { class: 'card-note note-collide', key: `c${other.id}` },
        icon('warning', { size: 14 }),
        h('span', null,
          L('Conflicts with ', '충돌: '),
          h('a', { class: 'inline-record', href: recordHref(other, route), title: other.title }, other.headline),
          collision.detail && `: ${collision.detail}`)));
    }
  }
  return notes;
}

/**
 * A card for one record in progress. `overview` may be missing (the record's project is
 * still loading): then the card shows what the record alone tells. `compact` leaves out the
 * full title and the facts, for the page that lists every project.
 */
export function doingCard(record, overview, index, route, { compact = false } = {}) {
  const parents = (overview?.parents?.[record.id] ?? []).map((id) => index?.get(id) ?? { id, headline: `#${id}`, title: `#${id}`, projectId: record.projectId });
  // The core of the title large, and what follows it below: together they are the whole title.
  const parts = titleParts(record);
  return h('article', {
    class: cx('doing-card', compact && 'is-compact', record.stale && 'is-stale', route.record === record.id && 'is-selected'), key: `r${record.id}`, 'data-record': record.id,
  },
    h('div', { class: 'doing-head' },
      stateGlyph('doing', { stale: record.stale }),
      h('a', { class: 'doing-title', href: recordHref(record, route), title: record.title }, parts.clause ? parts.head : record.headline),
      recordId(record.id)),
    parts.rest !== '' && !compact && h('p', { class: 'doing-full' }, parts.clause ? parts.rest : `\u2026${parts.rest}`),
    h('div', { class: 'doing-who' },
      agent(record.assignee),
      record.claimedAt != null && claimAge(record.claimedAt),
      record.stale && staleMark(),
      record.stale && releaseButton(record)),
    !compact && (parents.length > 0 || record.paths.length > 0) && h('div', { class: 'doing-facts' },
      parents.length > 0 && h('div', { class: 'doing-fact' },
        h('span', { class: 'fact-label' }, L('Part of', '상위 작업')),
        h('span', { class: 'fact-value' }, parents.map((parent) =>
          h('a', { class: 'inline-record', href: recordHref(parent, route), title: parent.title }, parent.headline)))),
      record.paths.length > 0 && h('div', { class: 'doing-fact' },
        h('span', { class: 'fact-label' }, L('Files', '파일')),
        h('span', { class: 'fact-value' }, pathList(record.paths, 3)))),
    overview && (compact ? cardMarks(record, overview, route) : cardWarnings(record, overview, route)));
}

// MARK: Packing the cards
//
// Cards differ in height: one has two warnings, the next has none. In a grid every card of a
// row is stretched to the tallest, which leaves large empty areas inside the short ones. So
// the cards are packed into columns by their height instead. The first draw goes by an
// estimate; once drawn, the real heights are known and the cards move only if that changes
// where they belong.

const CARD_MIN = 340;
const CARD_GAP = 12;
/** What the last draw of the cards measured: how many columns fit, and each card's height. */
let measured = { columns: 0, withInspector: false, heights: new Map() };
/** What the last draw placed, to tell whether the real heights ask for another placing. */
let placed = { ids: [], signature: '' };

const columnsFor = (width) => Math.max(1, Math.min(4, Math.floor((width + CARD_GAP) / (CARD_MIN + CARD_GAP))));
const signatureOf = (columns) => columns.map((column) => column.map((record) => record.id).join(',')).join('|');

/** A card's height before it was ever drawn, from what it will show. Rough is enough. */
function estimateHeight(record, overview) {
  const parts = titleParts(record);
  const titleLines = Math.max(1, Math.ceil(displayWidth(parts.clause ? parts.head : record.headline) / 30));
  const restLines = parts.rest === '' ? 0 : Math.min(2, Math.ceil(displayWidth(parts.rest) / 44));
  const facts = ((overview?.parents?.[record.id] ?? []).length > 0 ? 1 : 0) + (record.paths.length > 0 ? 1 : 0);
  const notes = waitingOn(overview, record.id).length + collisionsOf(overview, record.id).length;
  return 30 + titleLines * 24 + restLines * 21 + 28 + (facts > 0 ? facts * 21 + 8 : 0) + notes * 62;
}

function measureCards(node) {
  const columns = columnsFor(node.clientWidth);
  const heights = new Map();
  for (const card of node.querySelectorAll('.doing-card')) heights.set(Number(card.dataset.record), card.offsetHeight);
  measured = { columns, withInspector: currentRoute().record != null, heights };
  const records = placed.ids.map((id) => ({ id }));
  const signature = signatureOf(packColumns(records, columns, (record) => heights.get(record.id) ?? 0, CARD_GAP));
  if (signature !== placed.signature) invalidate();
}

function packedCards(records, overview, index, route) {
  // Until the page was measured, and when the inspector has just opened or closed, a guess.
  let count = measured.columns;
  const withInspector = route.record != null;
  if (count === 0 || measured.withInspector !== withInspector) {
    const inspector = withInspector ? 430 : 0;
    count = columnsFor(Math.max(CARD_MIN, (globalThis.innerWidth ?? 1440) - 236 - 48 - inspector));
  }
  const columns = packColumns(records, count, (record) => measured.heights.get(record.id) ?? estimateHeight(record, overview), CARD_GAP);
  placed = { ids: records.map((record) => record.id), signature: signatureOf(columns) };
  return h('div', { class: 'doing-columns', mounted: measureCards, updated: measureCards },
    columns.map((column, at) => h('div', { class: 'doing-column', key: `column-${at}` },
      column.map((record) => doingCard(record, overview, index, route)))));
}

// MARK: Work whose session has ended

/** One record that is claimed by a session that is gone: who held it, since when, and a way out. */
function endedRow(record, route, project = null) {
  return h('div', { class: cx('ended-row', route.record === record.id && 'is-selected'), key: `r${record.id}` },
    stateGlyph('ended', { label: false }),
    h('a', { class: 'ended-link', href: recordHref(record, route), title: record.title },
      titleLine(record, { class: 'row-title' })),
    project && h('span', { class: 'ended-project' }, project),
    h('span', { class: 'ended-who' },
      agent(record.assignee, { glyph: false }),
      record.claimedAt != null && h('span', { class: 'ended-since' }, L(`claimed ${ago(record.claimedAt)}`, `${ago(record.claimedAt)} 맡음`))),
    recordId(record.id),
    releaseButton(record));
}

/**
 * Records that are still marked in progress although their session is gone. They are kept
 * apart from the work in progress, calm and without a pulse: nobody is working on them.
 * `items` are `{ record, projectName }`; the project is named when `showProject` is set.
 */
function endedSection(items, route, { showProject = false } = {}) {
  if (items.length === 0) return null;
  return h('section', { class: 'now-section now-ended', 'aria-label': stateName('ended') },
    h('div', { class: 'ended-head' },
      sectionHead(stateName('ended'), items.length, { glyph: stateGlyph('ended', { label: false }), hint: stateHint('ended') }),
      h('p', { class: 'ended-lead' }, L(
        'Claimed by a session that is gone, so nobody is working on these right now. Release one to put it back with the tasks that can start, or leave it: an agent can take it over as it is.',
        '맡았던 세션이 끝나 지금은 아무도 작업하지 않습니다. 담당을 해제하면 바로 시작할 수 있는 할 일로 돌아가고, 그대로 두어도 에이전트가 이어받을 수 있습니다.'))),
    h('div', { class: 'ended-list' }, items.map((item) => endedRow(item.record, route, showProject ? item.projectName : null))));
}

function doingSection(overview, index, route) {
  // In progress is what has a session behind it. What lost its session is listed after it.
  const { live: doing, ended } = byHolder(overview.doing);
  const hidden = overview.stats.doing - overview.doing.length;
  return [
    h('section', { class: 'now-section now-doing', 'aria-label': L('In progress', '진행 중') },
      sectionHead(L('In progress', '진행 중'), doing.length, {
        tone: doing.length > 0 ? 'doing' : '', glyph: doing.length > 0 ? stateGlyph('doing', { label: false }) : null,
        hint: L('Work being done now, and by whom. Oldest claim first.', '지금 누가 무엇을 하고 있는지 보여 줍니다. 먼저 맡은 순서입니다.'),
      }),
      doing.length === 0
        ? h('div', { class: 'quiet-box' },
          h('span', { class: 'st st-idle' }, h('span', { class: 'st-ring' })),
          h('div', null,
            h('strong', null, L('Nothing is in progress.', '진행 중인 작업이 없습니다.')),
            h('p', null, overview.ready.length > 0
              ? L('An agent claims a task when it starts one. The tasks below can start now.', '에이전트가 작업을 시작하면 여기에 나타납니다. 아래 할 일은 바로 시작할 수 있습니다.')
              : L('An agent claims a task when it starts one. Work shows up here by itself.', '에이전트가 작업을 시작하면 여기에 저절로 나타납니다.'))))
        : packedCards(doing, overview, index, route),
      hidden > 0 && h('p', { class: 'list-note' }, L(`${hidden} more claimed records are not listed here. Records shows them all.`, `맡은 기록 ${hidden}개가 더 있습니다. 기록 화면에서 모두 볼 수 있습니다.`))),
    endedSection(ended.map((record) => ({ record, projectName: overview.project.name })), route),
  ];
}

// MARK: Next: can start, blocked, watch out

function readyColumn(overview, route) {
  const ready = overview.ready;
  const capped = ready.length >= 15;
  const projectId = overview.project.id;
  return h('section', { class: 'panel', 'aria-label': stateName('ready') },
    sectionHead(stateName('ready'), ready.length, {
      tone: 'ready', capped, hint: L('Open tasks that wait on nothing.', '기다리는 것이 없는 할 일입니다.'),
    }),
    ready.length === 0
      ? h('p', { class: 'panel-empty' }, L('No open task is free to start.', '바로 시작할 수 있는 할 일이 없습니다.'))
      : h('div', { class: 'rows' }, limited(`${projectId}:ready`, ready, 6, (record) => compactRow(record, 'ready', route),
        capped && h('a', { class: 'link-btn', href: recordsHref(projectId, { states: ['ready'] }) }, L('See all in Records', '기록에서 모두 보기')))));
}

function waitingLine(needed, route) {
  return h('a', { class: 'wait-on', href: recordHref(needed, route), title: needed.title, key: `w${needed.id}` },
    h('span', { class: 'wait-label' }, L('waits on', '선행:')),
    recordGlyph(needed, { label: false }),
    titleLine(needed, { class: 'wait-title' }),
    h('span', { class: 'wait-state' }, hasEnded(needed)
      ? `${needed.assignee ? agentName(needed.assignee) : ''}${holderNote(needed)}`.replace(/^, /, '')
      : needed.status === 'doing' ? (needed.assignee ? agentName(needed.assignee) : stateName('doing')) : L('not started', '시작 전')));
}

function blockedColumn(overview, route) {
  // A record that is in progress and waiting is already above, with the wait on its card.
  const blocked = overview.blocked.filter((item) => item.record.status !== 'doing');
  const capped = overview.blocked.length >= 10;
  const projectId = overview.project.id;
  return h('section', { class: 'panel', 'aria-label': stateName('blocked') },
    sectionHead(stateName('blocked'), blocked.length, {
      tone: 'blocked', capped, hint: L('These wait for the records listed under them to finish.', '아래에 적힌 기록이 끝나야 시작할 수 있습니다.'),
    }),
    blocked.length === 0
      ? h('p', { class: 'panel-empty' }, L('Nothing waits on unfinished work.', '끝나지 않은 작업을 기다리는 할 일이 없습니다.'))
      : h('div', { class: 'rows' }, limited(`${projectId}:blocked`, blocked, 5, (item) => h('div', { class: 'blocked-item', key: `r${item.record.id}` },
        compactRow(item.record, 'blocked', route),
        h('div', { class: 'wait-list', 'aria-label': L('Waits on', '먼저 끝나야 함') },
          item.waitingOn.map((needed) => waitingLine(needed, route)))),
      capped && h('a', { class: 'link-btn', href: recordsHref(projectId, { states: ['blocked'] }) }, L('See all in Records', '기록에서 모두 보기')))));
}

/** A collision as a plain sentence. */
function collisionSentence(collision) {
  const { first, second, kind } = collision;
  if (kind === 'pathOverlap') {
    const a = first.assignee ? agentName(first.assignee) : L('one agent', '한 에이전트');
    const b = second.assignee ? agentName(second.assignee) : L('another agent', '다른 에이전트');
    // Work whose session ended is not being changed by anyone, but it is still unfinished.
    if (hasEnded(first) && hasEnded(second)) {
      return L('Two unfinished pieces of work touch the same files. Both sessions have ended.', '끝나지 않은 두 작업이 같은 파일을 건드립니다. 두 세션 모두 끝났습니다.');
    }
    if (hasEnded(first) || hasEnded(second)) {
      const working = hasEnded(first) ? b : a;
      const gone = hasEnded(first) ? a : b;
      return L(`${working} is changing files that unfinished work of ${gone} also touches. That session has ended.`,
        `${working}: ${gone}의 끝나지 않은 작업이 건드리던 파일을 고치고 있습니다. 그 세션은 끝났습니다.`);
    }
    return L(`${a} and ${b} are both changing the same files.`, `${a}, ${b}: 같은 파일을 동시에 고치고 있습니다.`);
  }
  if (kind === 'conflict') {
    return first.kind === 'decision' && second.kind === 'decision'
      ? L('Two decisions contradict each other.', '두 결정이 서로 모순됩니다.')
      : L('These two records conflict.', '두 기록이 서로 충돌합니다.');
  }
  return L('One is in progress while the other, which it needs, is not finished.', '먼저 끝나야 할 기록이 끝나기 전에 진행 중입니다.');
}

function collisionItem(collision, route) {
  const side = (record) => h('a', { class: 'collision-record', href: recordHref(record, route), title: record.title },
    record.status === 'doing' ? recordGlyph(record, { label: false }) : kindIcon(record.kind),
    titleLine(record, { class: 'row-title' }),
    recordId(record.id));
  return h('div', { class: cx('collision', `collision-${collision.kind}`), key: `c${collision.first.id}-${collision.second.id}-${collision.kind}` },
    h('div', { class: 'collision-head' }, icon('warning', { size: 14 }), h('span', null, collisionSentence(collision))),
    side(collision.first),
    side(collision.second),
    collision.detail && h('div', { class: 'collision-detail' },
      collision.kind === 'pathOverlap' ? h('code', { class: 'path' }, collision.detail) : collision.detail));
}

function watchColumn(overview, route) {
  const collisions = overview.collisions;
  const projectId = overview.project.id;
  return h('section', { class: 'panel', 'aria-label': L('Watch out', '주의') },
    sectionHead(L('Watch out', '주의'), collisions.length, {
      tone: collisions.length > 0 ? 'danger' : '', capped: collisions.length >= 10,
      hint: L('Unfinished records that may get in each other\'s way.', '끝나지 않은 기록끼리 서로 방해할 수 있는 경우입니다.'),
    }),
    collisions.length === 0
      ? h('p', { class: 'panel-empty' }, icon('check', { size: 14 }), L('Nothing collides.', '겹치는 작업이 없습니다.'))
      : h('div', { class: 'rows' }, limited(`${projectId}:watch`, collisions, 4, (collision) => collisionItem(collision, route))));
}

// MARK: Decisions and recent changes

function decisionRow(record, route) {
  return recordAnchor(record, route, 'decision-row', [
    kindIcon('decision'),
    h('span', { class: 'decision-text' },
      titleLine(record, { class: 'decision-title', wrap: true }),
      record.preview && h('span', { class: 'decision-why' }, record.preview)),
    h('span', { class: 'decision-meta' }, ageLabel(record.createdAt)),
  ], { key: `r${record.id}` });
}

function decisionsColumn(overview, route) {
  const decisions = overview.decisions;
  const total = overview.kindCounts.decision ?? 0;
  const projectId = overview.project.id;
  return h('section', { class: 'panel', 'aria-label': L('Decisions in effect', '유효한 결정') },
    sectionHead(L('Decisions in effect', '유효한 결정'), decisions.length, {
      capped: decisions.length >= 12, hint: L('Not dropped and not replaced, newest first.', '중단되거나 대체되지 않은 결정입니다. 최신순입니다.'),
    }),
    decisions.length === 0
      ? h('p', { class: 'panel-empty' }, total > 0
        ? L(`None in effect; ${total} replaced or dropped.`, `유효한 결정이 없습니다. ${total}개는 대체되었거나 중단되었습니다.`)
        : L('No decisions yet. Agents save one whenever they choose between options.', '아직 결정이 없습니다. 에이전트가 선택을 내릴 때마다 저장합니다.'))
      : h('div', { class: 'rows' }, limited(`${projectId}:decisions`, decisions, 5, (record) => decisionRow(record, route),
        decisions.length >= 12 && h('a', { class: 'link-btn', href: recordsHref(projectId, { kinds: ['decision'] }) }, L('See all in Records', '기록에서 모두 보기')))));
}

function recentColumn(overview, route) {
  const recent = overview.recent;
  const projectId = overview.project.id;
  return h('section', { class: 'panel', 'aria-label': L('Recent changes', '최근 변경') },
    sectionHead(L('Recent changes', '최근 변경'), null, {
      hint: L('The latest records not listed elsewhere on this page.', '이 화면의 다른 곳에 나오지 않은 최근 기록입니다.'),
    }),
    recent.length === 0
      ? h('p', { class: 'panel-empty' }, L('Nothing else changed lately.', '그 밖에 최근 바뀐 기록이 없습니다.'))
      : h('div', { class: 'rows' },
        recent.map((record) => recordAnchor(record, route, cx('row', isQuiet(record) && 'is-quiet', record.status === 'dropped' && 'is-dropped'), [
          kindIcon(record.kind),
          titleLine(record, { class: 'row-title' }),
          h('span', { class: 'row-state' }, record.isSuperseded ? stateName('superseded') : stateName(record.status)),
          ageLabel(record.updatedAt),
        ], { key: `r${record.id}` })),
        h('div', { class: 'list-more' }, h('a', { class: 'link-btn', href: recordsHref(projectId) }, L('All records', '모든 기록')))));
}

function isQuiet(record) {
  return record.status === 'done' || record.status === 'dropped' || record.isSuperseded;
}

// MARK: Project header

function projectHeader(overview) {
  const { project, stats } = overview;
  const summary = project.summary.trim();
  const long = Array.from(summary).length > 180 || summary.includes('\n');
  const open = summaryOpen.has(project.id);
  const kinds = KINDS.map((kind) => [kind, overview.kindCounts[kind] ?? 0]).filter(([, count]) => count > 0);
  return h('header', { class: 'now-header' },
    h('div', { class: 'now-header-main' },
      summary
        ? h('p', { class: cx('now-summary', long && !open && 'is-clamped') }, summary,
          long && h('button', {
            class: 'link-btn', type: 'button', onClick: () => {
              if (open) summaryOpen.delete(project.id);
              else summaryOpen.add(project.id);
              invalidate();
            },
          }, open ? L('Show less', '접기') : L('Show more', '더 보기')))
        : h('p', { class: 'now-summary is-missing' },
          L('No summary yet. ', '아직 요약이 없습니다. '),
          h('button', { class: 'link-btn', type: 'button', onClick: () => editProject(project) }, L('Add one', '추가하기')),
          L(' so agents and people know what this project is.', ': 에이전트와 사람이 이 프로젝트가 무엇인지 알 수 있습니다.')),
      h('div', { class: 'now-meta' },
        project.paths.length > 0
          ? h('span', { class: 'now-folder', title: project.paths.join('\n') }, icon('folder', { size: 14 }),
            h('code', { class: 'path' }, homeRelative(project.paths[0])),
            project.paths.length > 1 && h('span', { class: 'paths-more' }, `+${project.paths.length - 1}`))
          : h('button', { class: 'now-folder is-missing link-btn', type: 'button', onClick: () => editProject(project),
            title: L('Agents working in a linked folder are matched to this project', '연결된 폴더에서 일하는 에이전트는 이 프로젝트로 연결됩니다') },
          icon('folder', { size: 14 }), L('Link a folder', '폴더 연결')),
        h('span', { class: 'now-count' }, counted(stats.records, 'record', '기록')),
        kinds.length > 0 && h('span', { class: 'kind-counts' }, kinds.map(([kind, count]) => h('a', {
          class: 'kind-count', key: kind, href: recordsHref(project.id, { kinds: [kind], superseded: true }),
          title: L('Show them in Records', '기록에서 보기'),
        }, kindIcon(kind), L(
          [h('span', null, formatCount(count)), h('span', { class: 'kind-count-name' }, (count === 1 ? kindName(kind) : kindPlural(kind)).toLowerCase())],
          [h('span', { class: 'kind-count-name' }, kindPlural(kind)), h('span', null, formatCount(count))])))),
        stats.lastActivity != null && h('span', { class: 'now-activity' }, L('last change ', '최근 변경 '), ageLabel(stats.lastActivity, { phrase: true })))),
    h('div', { class: 'now-actions' },
      button(L('Copy session brief', '인계 메모 복사'), {
        icon: 'copy', onClick: () => copyBrief(project.id),
        title: L('Copy this project\'s state as text, to paste into a new AI session', '이 프로젝트의 현재 상태를 텍스트로 복사해 새 AI 세션에 붙여 넣습니다'),
      }),
      button(L('What agents see', '에이전트가 보는 내용'), {
        icon: 'eye', onClick: () => showAgentView(project),
        title: L('The text an agent gets at the start of a session, and what it costs in tokens', '세션을 시작할 때 에이전트가 받는 텍스트와 그 토큰 비용'),
      }),
      h('button', {
        class: 'icon-btn', type: 'button', title: L('Edit project', '프로젝트 편집'), 'aria-label': L('Edit project', '프로젝트 편집'),
        onClick: () => editProject(project),
      }, icon('edit'))));
}

function emptyProject(overview) {
  const project = overview.project;
  const folder = project.paths[0];
  return h('div', { class: 'now-empty' },
    emptyState({
      icon: 'now',
      title: L('Nothing saved here yet', '아직 저장된 기록이 없습니다'),
      message: folder
        ? L(`Start an AI session in ${homeRelative(folder)}. The agent saves its tasks, decisions and findings here as it works, and this page fills in by itself.`,
          `${homeRelative(folder)}에서 AI 세션을 시작하세요. 에이전트가 일하면서 할 일, 결정, 알아낸 것을 여기에 저장하고, 이 화면은 저절로 채워집니다.`)
        : L('Link the folder this project lives in, then start an AI session there. The agent saves its tasks, decisions and findings here as it works.',
          '이 프로젝트의 폴더를 연결한 뒤 그곳에서 AI 세션을 시작하세요. 에이전트가 일하면서 할 일, 결정, 알아낸 것을 여기에 저장합니다.'),
      actions: [
        !folder && button(L('Link a folder', '폴더 연결'), { icon: 'folder', kind: 'primary', onClick: () => editProject(project) }),
        button(L('Add a record yourself', '직접 기록 추가'), { icon: 'plus', kind: folder ? 'primary' : '', onClick: () => newRecord({ projectId: project.id }) }),
        h('a', { class: 'btn', href: '#/settings/clients' }, icon('plug'), h('span', { class: 'btn-label' }, L('Connect an AI client', 'AI 클라이언트 연결'))),
      ],
    }));
}

// MARK: One project

function projectNow(route) {
  const entry = query(`/api/projects/${route.project}/overview`);
  const overview = entry.data;
  if (overview === undefined) {
    return h('div', { class: 'now', key: `now-${route.project}` },
      entry.error ? loadError(entry.error, () => retry(entry.path)) : skeleton(6));
  }
  const index = overviewIndex(overview);
  return h('div', { class: 'now', key: `now-${route.project}` },
    projectHeader(overview),
    overview.stats.records === 0
      ? emptyProject(overview)
      : [
        doingSection(overview, index, route),
        h('div', { class: 'now-columns three' }, readyColumn(overview, route), blockedColumn(overview, route), watchColumn(overview, route)),
        h('div', { class: 'now-columns two' }, decisionsColumn(overview, route), recentColumn(overview, route)),
      ]);
}

// MARK: All projects

function projectCard(summary, now, work, route) {
  const { project, stats } = summary;
  const overview = queryFrom(now, `/api/projects/${project.id}/overview`).data;
  const blocked = overview ? overview.blocked.filter((item) => item.record.status !== 'doing').length : null;
  const doing = work.liveIn(project.id);
  const ended = work.endedIn(project.id);
  return h('a', { class: cx('project-card', doing > 0 && 'is-live'), href: projectHref(project.id, route), key: `p${project.id}` },
    h('div', { class: 'project-card-head' },
      h('h3', { class: 'project-card-name' }, project.name),
      doing > 0 && h('span', { class: 'project-card-live' }, stateGlyph('doing', { label: false }), L(`${doing} in progress`, `진행 중 ${doing}`))),
    project.summary.trim()
      ? h('p', { class: 'project-card-summary' }, project.summary.trim())
      : h('p', { class: 'project-card-summary is-missing' }, L('No summary yet.', '아직 요약이 없습니다.')),
    h('div', { class: 'project-card-stats' },
      overview && overview.ready.length > 0 && h('span', { class: 'stat stat-ready' }, stateGlyph('ready', { label: false }),
        L(`${overview.ready.length}${overview.ready.length >= 15 ? '+' : ''} can start`, `시작 가능 ${overview.ready.length}${overview.ready.length >= 15 ? '+' : ''}`)),
      blocked != null && blocked > 0 && h('span', { class: 'stat stat-blocked' }, stateGlyph('blocked', { label: false }), L(`${blocked} waiting`, `대기 ${blocked}`)),
      ended > 0 && h('span', { class: 'stat stat-ended', title: stateHint('ended') }, stateGlyph('ended', { label: false }), `${stateName('ended')} ${ended}`),
      overview && overview.collisions.length > 0 && h('span', { class: 'stat stat-danger' }, icon('warning', { size: 14 }),
        L(`${overview.collisions.length} to watch`, `주의 ${overview.collisions.length}`)),
      h('span', { class: 'stat' }, counted(stats.records, 'record', '기록'))),
    h('div', { class: 'project-card-foot' },
      project.paths.length > 0 && h('span', { class: 'project-card-folder' }, icon('folder', { size: 13 }), h('code', { class: 'path' }, homeRelative(project.paths[0]))),
      h('span', { class: 'project-card-age' }, stats.lastActivity != null ? L(`last change ${ago(stats.lastActivity)}`, `최근 변경 ${ago(stats.lastActivity)}`) : L('no records yet', '기록 없음'))));
}

function allNow(route) {
  const now = query('/api/now');
  if (now.data === undefined) {
    return h('div', { class: 'now', key: 'now-all' }, now.error ? loadError(now.error, () => retry(now.path)) : skeleton(6));
  }
  const projects = now.data.projects;
  // In progress is what has a session behind it; what lost its session is listed after it.
  const work = claimedWork(now.data);
  const doing = work.live;
  const byProject = new Map();
  for (const item of doing) {
    if (!byProject.has(item.record.projectId)) byProject.set(item.record.projectId, { name: item.projectName, records: [] });
    byProject.get(item.record.projectId).records.push(item.record);
  }
  return h('div', { class: 'now', key: 'now-all' },
    h('header', { class: 'now-header' },
      h('div', { class: 'now-header-main' },
        h('p', { class: 'now-summary' }, L('Everything your agents are working on, across projects.', '모든 프로젝트에서 에이전트가 하고 있는 일을 한곳에서 봅니다.')),
        h('div', { class: 'now-meta' }, h('span', { class: 'now-count' }, totals(projects)))),
      h('div', { class: 'now-actions' }, button(L('New project', '새 프로젝트'), { icon: 'plus', onClick: () => newProject() }))),
    h('section', { class: 'now-section now-doing', 'aria-label': L('In progress', '진행 중') },
      sectionHead(L('In progress', '진행 중'), doing.length, { tone: doing.length > 0 ? 'doing' : '', glyph: doing.length > 0 ? stateGlyph('doing', { label: false }) : null }),
      doing.length === 0
        ? h('div', { class: 'quiet-box' },
          h('span', { class: 'st st-idle' }, h('span', { class: 'st-ring' })),
          h('div', null,
            h('strong', null, L('Nothing is in progress in any project.', '어느 프로젝트에도 진행 중인 작업이 없습니다.')),
            h('p', null, L('An agent claims a task when it starts one. Work shows up here by itself.', '에이전트가 작업을 시작하면 여기에 저절로 나타납니다.'))))
        : [...byProject.entries()].map(([projectId, group]) => {
          const overview = queryFrom(now, `/api/projects/${projectId}/overview`).data;
          const index = overview ? overviewIndex(overview) : null;
          return h('div', { class: 'doing-group', key: `g${projectId}` },
            h('a', { class: 'doing-group-name', href: projectHref(projectId, route) }, icon('folder', { size: 14 }), group.name,
              h('span', { class: 'section-count' }, String(group.records.length)), icon('chevronRight', { size: 12 })),
            h('div', { class: 'doing-grid' }, group.records.map((record) => doingCard(record, overview, index, route, { compact: true }))));
        })),
    endedSection(work.ended, route, { showProject: projects.length > 1 }),
    h('section', { class: 'now-section', 'aria-label': L('Projects', '프로젝트') },
      sectionHead(L('Projects', '프로젝트'), projects.length),
      h('div', { class: 'project-grid' }, projects.map((summary) => projectCard(summary, now, work, route)))));
}

export function NowView(route) {
  return route.project == null ? allNow(route) : projectNow(route);
}

