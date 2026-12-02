// The inspector: everything about the selected record, beside the view it was picked in.
// Reading order: what it is and where it stands, what to watch out for, its text, how it
// connects to the rest, then the lookup material (files, tags, history).

import { h, cx } from './dom.js';
import { icon, relationGlyph } from './icons.js';
import { L, language, particle } from './i18n.js';
import { ago, agentParts, timestamp } from './format.js';
import { peek, query, retry } from './state.js';
import { invalidate } from './render.js';
import { currentRoute, formatRoute, VIEWS } from './router.js';
import { groupLinks, hasEnded, historyEntries, isFinished, recordMarkdown, STATUSES } from './model.js';
import { renderMarkdown } from './markdown.js';
import {
  agent, ageLabel, button, claimAge, iconButton, kindIcon, kindName, loadError, plainState, recordId, releaseButton, skeleton, staleMark,
  stateBadge, stateGlyph, stateName, tagChip, titleLine,
} from './components.js';
import { linkMeaning, linkPhrase } from './relations.js';
import { closeInspector, copy, deleteRecord, graphHref, isLeaving, projectHref, recordHref, recordsHref, removeLink, setStatus } from './actions.js';
import { confirmDialog, openMenu } from './layer.js';
import { editRecord } from './editors/record.js';
import { addLink } from './editors/link.js';

/** Which records have their history open, and which earlier texts are shown. */
const historyOpen = new Set();
const bodyOpen = new Set();
let savingStatus = null;

// MARK: Status

function statusControl(record) {
  const change = async (status) => {
    if (status === record.status || savingStatus != null) return;
    savingStatus = status;
    invalidate();
    await setStatus(record, status);
    savingStatus = null;
    invalidate();
  };
  // Still "in progress" by its status, but with nobody behind it: chosen, and at rest.
  const ended = hasEnded(record);
  return h('div', { class: 'status-control', role: 'radiogroup', 'aria-label': L('Status', '상태') }, STATUSES.map((status) => {
    const on = record.status === status;
    return h('button', {
      class: cx('status-option', `status-${status}`, on && 'is-on', on && ended && 'is-ended', savingStatus === status && 'is-saving'), type: 'button', role: 'radio',
      'aria-checked': String(on), disabled: savingStatus != null && !on, key: status,
      title: status === 'doing' && !on
        ? L('Mark as in progress. This claims the record for you.', '진행 중으로 표시합니다. 이 기록을 내가 맡게 됩니다.')
        : status === 'open' && record.status === 'doing'
          ? L('Set back to open. This ends the claim.', '열림으로 되돌립니다. 담당이 해제됩니다.')
          : null,
      onClick: () => change(status),
    }, stateGlyph(on && ended ? 'ended' : status, { label: false }), h('span', null, stateName(status)));
  }));
}

function holderLine(record) {
  if (record.status !== 'doing') return null;
  if (hasEnded(record)) {
    // Who held it and since when, and the two ways on: release it, or let an agent take it.
    return h('div', { class: 'holder-box' },
      h('div', { class: 'holder is-ended' },
        agent(record.assignee),
        record.claimedAt != null && h('span', { class: 'holder-since' }, L(`claimed ${ago(record.claimedAt)}`, `${ago(record.claimedAt)} 맡음`)),
        releaseButton(record)),
      h('p', { class: 'holder-hint' }, L(
        'The session that claimed this is gone, so nobody is working on it right now. Release it to put it back with the tasks that can start, or leave it: an agent can take it over as it is.',
        '맡았던 세션이 끝나 지금은 아무도 작업하지 않습니다. 담당을 해제하면 바로 시작할 수 있는 할 일로 돌아가고, 그대로 두어도 에이전트가 이어받을 수 있습니다.')));
  }
  return h('div', { class: cx('holder', record.stale && 'is-stale') },
    agent(record.assignee),
    record.claimedAt != null && claimAge(record.claimedAt),
    record.stale && staleMark(),
    record.stale && releaseButton(record));
}

// MARK: Advisories

function recordLink(record, route) {
  return h('a', { class: 'inline-record', href: recordHref(record, route), title: record.title }, `#${record.id} ${record.headline}`);
}

function advisoryLine(advisory, route) {
  const other = advisory.other;
  const name = `#${other.id} ${other.headline}`;
  const link = recordLink(other, route);
  if (advisory.kind === 'pathOverlap' && hasEnded(other)) {
    // Nobody is changing those files now, but the work that touched them is not finished.
    const who = other.assignee ?? L('another session', '다른 세션');
    return h('div', { class: 'advisory advisory-danger' }, icon('warning', { size: 14 }), h('span', null,
      L([link, `, unfinished work of ${who} whose session has ended, touches the same files: `],
        [`세션이 끝난 ${who}의 끝나지 않은 작업 `, link, `${particle(name, '이', '가')} 같은 파일을 건드립니다: `]),
      h('code', { class: 'path' }, advisory.detail)));
  }
  if (advisory.kind === 'pathOverlap') {
    const who = other.assignee ?? L('another session', '다른 세션');
    const mine = agentParts(other.assignee).isPerson;
    return h('div', { class: 'advisory advisory-danger' }, icon('warning', { size: 14 }), h('span', null,
      L([mine ? 'You are working on ' : `${who} is working on `, link, ', which touches the same files: '],
        [mine ? '내가 작업 중인 ' : `${who}${particle(who, '이', '가')} 작업 중인 `, link, `${particle(name, '이', '가')} 같은 파일을 건드립니다: `]),
      h('code', { class: 'path' }, advisory.detail)));
  }
  if (advisory.kind === 'unfinishedDependency') {
    return h('div', { class: 'advisory advisory-wait' }, icon('blocked', { size: 14 }), h('span', null,
      L(['Waits on ', link, ', which is not finished.'], [link, `${particle(name, '이', '가')} 끝나야 진행할 수 있습니다.`]),
      advisory.detail && ` (${advisory.detail})`));
  }
  return h('div', { class: 'advisory advisory-danger' }, icon('warning', { size: 14 }), h('span', null,
    L(['Conflicts with ', link], [link, `${particle(name, '과', '와')} 충돌합니다`]),
    advisory.detail ? `: ${advisory.detail}` : L('.', '.')));
}

// MARK: Links

function linkRow(linked, group, record, route) {
  const other = linked.other;
  const quiet = isFinished(other.status) || other.isSuperseded;
  // In "needs first", unfinished work is what holds this record up.
  const waiting = group.key === 'needs' && !isFinished(other.status) && !isFinished(record.status);
  // What waits on this unfinished record is blocked by it, and is shown that way.
  const held = group.key === 'unblocks' && !isFinished(record.status) && other.status === 'open' && other.kind === 'task';
  const state = held && !other.isSuperseded ? 'blocked' : plainState(other);
  return h('div', { class: cx('link-row', quiet && 'is-quiet', other.status === 'dropped' && 'is-dropped'), key: `l${linked.link.id}` },
    h('a', { class: 'link-main', href: recordHref(other, route), title: other.title },
      stateGlyph(state, { stale: other.stale }),
      h('span', { class: 'link-text' },
        titleLine(other, { class: 'link-title', wrap: true }),
        h('span', { class: 'link-meta' },
          kindIcon(other.kind, { size: 14 }),
          recordId(other.id),
          other.status === 'doing' && other.assignee && agent(other.assignee, { glyph: false }),
          waiting && h('span', { class: 'link-wait' }, L('not finished yet', '아직 안 끝남')),
          other.projectId !== record.projectId && h('span', { class: 'link-project' }, icon('folder', { size: 12 }), L('another project', '다른 프로젝트'))),
        linked.link.note && h('span', { class: 'link-note' }, linked.link.note))),
    iconButton('close', L(`Remove this link to #${other.id}`, `#${other.id} 연결 끊기`), () => confirmDialog({
      title: L('Remove this link?', '이 연결을 끊을까요?'),
      message: L(`Only the link between #${record.id} and #${other.id} (${linkPhrase(group.key).toLowerCase()}) is removed. Both records stay.`,
        `#${record.id}${particle(`#${record.id}`, '과', '와')} #${other.id}의 연결(${linkPhrase(group.key)})만 끊습니다. 두 기록은 그대로 남습니다.`),
      confirm: L('Remove link', '연결 끊기'),
      danger: true,
      onConfirm: async () => {
        await removeLink(linked.link);
      },
    }), { small: true, class: 'link-remove' }));
}

function linksSection(detail, route) {
  const record = detail.record;
  const groups = groupLinks(detail.links);
  return h('section', { class: 'insp-section' },
    h('div', { class: 'insp-head' },
      h('h3', { class: 'insp-title' }, L('Links', '연결')),
      detail.links.length > 0 && h('span', { class: 'section-count' }, String(detail.links.length)),
      h('span', { class: 'insp-head-space' }),
      h('a', {
        class: 'btn ghost small', href: graphHref(record),
        title: L('See this record and what it connects to as a graph', '이 기록과 연결된 기록을 그래프로 봅니다'),
      }, icon('graph', { size: 14 }), h('span', { class: 'btn-label' }, L('Show in graph', '그래프에서 보기'))),
      button(L('Add link', '연결 추가'), { icon: 'plus', small: true, kind: 'ghost', onClick: () => addLink(record) })),
    groups.length === 0
      ? h('p', { class: 'insp-empty' }, L('Not linked to anything yet. Links show what this needs, what waits on it and where it came from.',
        '아직 연결된 기록이 없습니다. 연결하면 무엇이 먼저 필요한지, 무엇이 이 기록을 기다리는지, 어디서 나왔는지 보입니다.'))
      : groups.map((group) => {
        const blocking = group.key === 'needs' && !isFinished(record.status) && group.items.some((item) => !isFinished(item.other.status));
        return h('div', { class: cx('link-group', `link-group-${group.key}`), key: group.key },
          h('div', { class: 'link-group-head' },
            relationGlyph(group.relation, group.side, { blocking }),
            h('span', { class: 'link-group-name' }, linkPhrase(group.key)),
            h('span', { class: 'section-count' }, String(group.items.length)),
            h('span', { class: 'link-group-hint' }, linkMeaning(group.key))),
          group.items.map((linked) => linkRow(linked, group, record, route)));
      }));
}

// MARK: History

function changeLine(change, version) {
  const arrow = h('span', { class: 'change-arrow', 'aria-hidden': 'true' }, icon('arrowRight', { size: 12 }));
  const line = (label, ...value) => h('div', { class: 'change', key: change.field },
    h('span', { class: 'change-label' }, label), h('span', { class: 'change-value' }, value));
  switch (change.field) {
    case 'title':
      return line(L('Title', '제목'), h('span', { class: 'change-old' }, change.old), arrow, h('span', null, change.new));
    case 'kind':
      return line(L('Kind', '종류'), h('span', { class: 'change-old' }, kindName(change.old)), arrow, h('span', null, kindName(change.new)));
    case 'status':
      return line(L('Status', '상태'), h('span', { class: 'change-old' }, stateName(change.old)), arrow, stateBadge(change.new));
    case 'tags':
    case 'paths': {
      const label = change.field === 'tags' ? L('Tags', '태그') : L('Files', '파일');
      if (change.added.length === 0 && change.removed.length === 0) return line(label, h('span', { class: 'change-old' }, L('reordered', '순서 변경')));
      return line(label,
        change.added.map((item) => h('span', { class: 'change-added' }, `+${item}`)),
        change.removed.map((item) => h('span', { class: 'change-removed' }, `−${item}`)));
    }
    case 'project':
      return line(L('Project', '프로젝트'), h('span', { class: 'change-old' }, `#${change.old}`), arrow, h('span', null, `#${change.new}`));
    case 'holder':
      return line(L('Taken over', '넘겨받음'), h('span', { class: 'change-old' }, L(`from ${change.previous}`, `${change.previous}에게서`)));
    default: {
      const key = `${version.id}`;
      const open = bodyOpen.has(key);
      const delta = change.delta === 0 ? '' : change.delta > 0
        ? L(`+${change.delta} characters`, `+${change.delta}자`) : L(`−${-change.delta} characters`, `−${-change.delta}자`);
      return h('div', { class: 'change change-body', key: 'body' },
        h('span', { class: 'change-label' }, L('Text', '본문')),
        h('span', { class: 'change-value' },
          h('span', null, L('changed', '변경')), delta && h('span', { class: 'change-old' }, delta),
          h('button', {
            class: 'link-btn', type: 'button', 'aria-expanded': String(open),
            onClick: () => {
              if (open) bodyOpen.delete(key);
              else bodyOpen.add(key);
              invalidate();
            },
          }, open ? L('Hide earlier text', '이전 본문 숨기기') : L('Show earlier text', '이전 본문 보기'))),
        open && h('div', { class: 'earlier-body' },
          change.previous.trim() === ''
            ? h('p', { class: 'insp-empty' }, L('(empty)', '(비어 있음)'))
            : h('div', { static: `md:${language()}:${change.previous}` }, renderMarkdown(change.previous))));
    }
  }
}

function historySection(detail, versions) {
  const record = detail.record;
  const entries = historyEntries(versions ?? [], record);
  const open = historyOpen.has(record.id);
  return h('section', { class: 'insp-section' },
    h('button', {
      class: 'insp-head insp-toggle', type: 'button', 'aria-expanded': String(open),
      onClick: () => {
        if (open) historyOpen.delete(record.id);
        else historyOpen.add(record.id);
        invalidate();
      },
    },
    icon(open ? 'chevronDown' : 'chevronRight', { size: 12 }),
    h('h3', { class: 'insp-title' }, L('History', '변경 이력')),
    h('span', { class: 'section-count' }, String(entries.length)),
    !open && entries.length > 0 && h('span', { class: 'insp-head-note' },
      L('last by ', '마지막 변경: '), agent(entries[0].actor, { glyph: false }), ', ', ageLabel(entries[0].changedAt, { phrase: true }))),
    open && h('div', { class: 'history' },
      entries.map((entry) => h('div', { class: 'history-entry', key: `v${entry.id}` },
        h('div', { class: 'history-who' }, agent(entry.actor), h('time', { class: 'age', title: timestamp(entry.changedAt) }, timestamp(entry.changedAt))),
        entry.changes.map((change) => changeLine(change, entry)))),
      h('div', { class: 'history-entry is-origin' },
        h('div', { class: 'history-who' }, agent(record.source), h('time', { class: 'age' }, timestamp(record.createdAt))),
        h('div', { class: 'change' }, h('span', { class: 'change-label' }, L('Created', '생성')),
          h('span', { class: 'change-value change-old' }, L('the first version', '첫 버전'))))));
}

// MARK: The record

function moreMenu(event, detail) {
  const record = detail.record;
  openMenu(event.currentTarget, [
    { label: L(`Copy "#${record.id}"`, `"#${record.id}" 복사`), icon: 'copy', onSelect: () => copy(`#${record.id}`) },
    { label: L('Copy a link to this record', '이 기록의 링크 복사'), icon: 'link',
      onSelect: () => copy(`${window.location.origin}${window.location.pathname}${formatRoute({ view: 'now', project: record.projectId, record: record.id })}`) },
    { label: L('Copy as Markdown', 'Markdown으로 복사'), icon: 'file', onSelect: () => copy(recordMarkdown(detail)) },
    'divider',
    { label: L('Delete…', '삭제…'), icon: 'trash', danger: true, onSelect: () => confirmDialog({
      title: L('Delete this record?', '이 기록을 삭제할까요?'),
      message: L(`"${record.title}" (#${record.id}) will be permanently deleted with its ${record.linkCount} links and its history. The records it links to are kept. This cannot be undone.`,
        `"${record.title}" (#${record.id}) 기록이 연결 ${record.linkCount}개와 변경 이력까지 영구 삭제됩니다. 연결돼 있던 다른 기록은 그대로 남습니다. 되돌릴 수 없습니다.`),
      confirm: L('Delete', '삭제'),
      danger: true,
      onConfirm: () => deleteRecord(record),
    }) },
  ], { align: 'end' });
}

function derivedState(detail) {
  const record = detail.record;
  if (hasEnded(record)) return 'ended';
  if (record.isSuperseded) return 'superseded';
  if (record.kind !== 'task' || record.status !== 'open') return null;
  return detail.advisories.some((advisory) => advisory.kind === 'unfinishedDependency') ? 'blocked' : 'ready';
}

function recordView(detail, versions, route) {
  const record = detail.record;
  const derived = derivedState(detail);
  const replacedBy = detail.links.filter((linked) => linked.link.relation === 'supersedes' && !linked.isOutgoing);
  const elsewhere = route.project !== record.projectId;
  return [
    h('header', { class: 'insp-bar' },
      h('span', { class: 'insp-kind' }, kindIcon(record.kind), kindName(record.kind)),
      recordId(record.id),
      elsewhere && h('a', { class: 'insp-project', href: projectHref(record.projectId, route), title: L('Go to this project', '이 프로젝트로 이동') },
        icon('folder', { size: 13 }), h('span', null, detail.project.name)),
      h('span', { class: 'insp-head-space' }),
      button(L('Edit', '편집'), { icon: 'edit', small: true, onClick: () => editRecord(record), title: L('Edit this record (E)', '이 기록 편집 (E)') }),
      h('button', {
        class: 'icon-btn small', type: 'button', title: L('More actions', '더 보기'), 'aria-label': L('More actions', '더 보기'), 'aria-haspopup': 'menu',
        onClick: (event) => moreMenu(event, detail),
      }, icon('more', { size: 14 })),
      iconButton('close', L('Close (Esc)', '닫기 (Esc)'), () => closeInspector(), { small: true })),
    h('div', { class: 'insp-body' },
      h('h2', { class: cx('insp-record-title', record.status === 'dropped' && 'is-dropped') }, record.title),
      h('div', { class: 'insp-status' },
        statusControl(record),
        derived && h('p', { class: 'insp-derived' }, stateBadge(derived), h('span', null, derived === 'ready'
          ? L('It waits on nothing.', '기다리는 것이 없습니다.')
          : derived === 'blocked'
            ? L('It waits on work that is not finished.', '아직 끝나지 않은 작업을 기다립니다.')
            : derived === 'ended'
              ? L('Nobody is working on it right now.', '지금은 아무도 작업하지 않습니다.')
              : L('A newer record took its place.', '더 새로운 기록이 자리를 대신했습니다.')))),
      holderLine(record),
      replacedBy.length > 0 && h('div', { class: 'advisories' }, replacedBy.map((linked) => h('div', { class: 'advisory advisory-quiet', key: `s${linked.link.id}` },
        icon('replaced', { size: 14 }),
        h('span', null, L('Replaced by ', '이 기록을 대체한 기록: '), recordLink(linked.other, route), linked.link.note && `: ${linked.link.note}`)))),
      detail.advisories.length > 0 && h('div', { class: 'advisories', role: 'note', 'aria-label': L('Watch out', '주의') },
        detail.advisories.map((advisory) => advisoryLine(advisory, route))),
      record.body.trim() !== '' && h('div', { class: 'insp-text', static: `md:${language()}:${record.body}` }, renderMarkdown(record.body)),
      linksSection(detail, route),
      record.paths.length > 0 && h('section', { class: 'insp-section' },
        h('div', { class: 'insp-head' }, h('h3', { class: 'insp-title' }, L('Files', '파일')), h('span', { class: 'section-count' }, String(record.paths.length))),
        h('ul', { class: 'insp-paths' }, record.paths.map((path) => h('li', { key: path }, icon('file', { size: 13 }), h('code', { class: 'path' }, path))))),
      record.tags.length > 0 && h('section', { class: 'insp-section' },
        h('div', { class: 'insp-head' }, h('h3', { class: 'insp-title' }, L('Tags', '태그'))),
        h('div', { class: 'insp-tags' }, record.tags.map((tag) => tagChip(tag, {
          href: recordsHref(VIEWS.includes(route.view) ? route.project : record.projectId, { tag, superseded: true }),
        })))),
      historySection(detail, versions),
      h('footer', { class: 'insp-foot' },
        h('span', null, L('Created by ', '만든 이: '), agent(record.source, { glyph: false }), ', ', timestamp(record.createdAt)),
        h('span', null, L('Updated ', '수정: '), timestamp(record.updatedAt), L(`, revision ${record.rev}`, `, 리비전 ${record.rev}`)))),
  ];
}

export function Inspector(route) {
  if (route.record == null || !VIEWS.includes(route.view) || isLeaving('record', route.record)) return null;
  const entry = query(`/api/records/${route.record}`);
  const versions = query(`/api/records/${route.record}/versions`);
  let content;
  if (entry.data !== undefined) {
    content = recordView(entry.data, versions.data, route);
  } else if (entry.error) {
    content = [
      h('header', { class: 'insp-bar' }, recordId(route.record), h('span', { class: 'insp-head-space' }),
        iconButton('close', L('Close (Esc)', '닫기 (Esc)'), () => closeInspector(), { small: true })),
      entry.error.kind === 'notFound'
        ? h('div', { class: 'insp-body' }, h('div', { class: 'insp-gone' },
          icon('info'), h('div', null,
            h('strong', null, L(`Record #${route.record} is no longer here.`, `#${route.record} 기록은 이제 없습니다.`)),
            h('p', null, L('It was deleted, by you or by an agent.', '나 또는 에이전트가 삭제했습니다.')))))
        : loadError(entry.error, () => retry(entry.path)),
    ];
  } else {
    content = [h('header', { class: 'insp-bar' }, recordId(route.record)), skeleton(5)];
  }
  return h('aside', { class: 'inspector', key: 'inspector', 'aria-label': L('Selected record', '선택한 기록') },
    // Keyed by record: another record starts at the top, the same one keeps its scroll position.
    h('div', { class: 'insp-scroll', key: `record-${route.record}` }, content));
}

/** The record the inspector shows, if it has loaded: for shortcuts. */
export function inspectedRecord() {
  const route = currentRoute();
  if (route.record == null) return null;
  return peek(`/api/records/${route.record}`)?.record ?? null;
}
