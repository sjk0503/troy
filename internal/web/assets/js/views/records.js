// "Records": every record of the scope as one filterable list. Rows are one line each with
// the full title; the chips for kind and state count what each would show, and double as a
// legend for the glyphs in the rows.

import { h, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { url } from '../api.js';
import { query, retry } from '../state.js';
import { invalidate } from '../render.js';
import { currentRoute, navigate, withRoute, KINDS, STATES, formatRoute } from '../router.js';
import { blockedIds, displayState } from '../model.js';
import { count as formatCount } from '../format.js';
import {
  agent, endedMark, ageLabel, button, emptyState, kindIcon, kindPlural, loadError, recordId, skeleton, staleMark, stateGlyph, stateHint,
  stateName, tagChip, titleLine,
} from '../components.js';
import { openMenu } from '../layer.js';
import { recordHref, recordsHref } from '../actions.js';
import { projectName } from '../shell.js';
import { newRecord } from '../editors/record.js';

const PAGE = 300;

/** What is typed in the filter field, ahead of the address (which follows after a pause). */
let typed = '';
let typedFor = null;
let typingTimer = null;
/** The last search answer, shown while the next one is on its way. */
let lastHits = null;
let shown = PAGE;
let shownFor = '';
let scrolledTo = null;

function setRoute(changes, { replace = true } = {}) {
  navigate(withRoute(currentRoute(), changes), { replace });
}

function toggled(list, item) {
  return list.includes(item) ? list.filter((value) => value !== item) : [...list, item];
}

function onType(value) {
  typed = value;
  clearTimeout(typingTimer);
  typingTimer = setTimeout(() => {
    const route = currentRoute();
    if (route.view === 'records' && route.q !== typed.trim()) {
      typedFor = typed.trim();
      setRoute({ q: typed.trim() });
    }
  }, 220);
  invalidate();
}

// MARK: Rows

function recordRow(record, state, route, { snippet = null, showProject = false } = {}) {
  const selected = route.record === record.id;
  const quiet = state === 'done' || state === 'dropped' || record.isSuperseded;
  const firstTag = record.tags[0];
  return h('a', {
    class: cx('record-row', `is-${state}`, selected && 'is-selected', quiet && 'is-quiet', record.isSuperseded && 'is-superseded', snippet != null && 'has-snippet'),
    key: `r${record.id}`, href: recordHref(record, route), 'aria-current': selected ? 'true' : null, 'data-record': record.id,
  },
  stateGlyph(state, { stale: record.stale }),
  kindIcon(record.kind),
  h('span', { class: 'record-main' },
    titleLine(record, { class: 'record-title' }),
    snippet != null && snippet !== '' && h('span', { class: 'record-snippet' }, snippet)),
  h('span', { class: 'record-side' },
    record.isSuperseded && h('span', { class: 'pill' }, stateName('superseded')),
    record.status === 'doing' && agent(record.assignee, { glyph: false }),
    // A claim whose session is gone says so; only a claim that may still be held is called stale.
    state === 'ended' ? endedMark() : record.stale && staleMark(),
    firstTag && h('span', { class: 'record-tags', title: record.tags.map((tag) => '#' + tag).join(' ') },
      tagChip(firstTag), record.tags.length > 1 && h('span', { class: 'record-tags-more' }, `+${record.tags.length - 1}`)),
    showProject && h('span', { class: 'record-project' }, projectName(record.projectId)),
    recordId(record.id),
    ageLabel(route.sort === 'created' ? record.createdAt : record.updatedAt)));
}

function moveSelection(event, visible, route) {
  const keys = { ArrowDown: 1, ArrowUp: -1, j: 1, k: -1 };
  let target = null;
  if (event.key in keys && !event.metaKey && !event.ctrlKey && !event.altKey) {
    const at = visible.findIndex((record) => record.id === route.record);
    const next = at < 0 ? (keys[event.key] > 0 ? 0 : visible.length - 1) : at + keys[event.key];
    target = visible[Math.max(0, Math.min(visible.length - 1, next))];
  } else if (event.key === 'Home') {
    target = visible[0];
  } else if (event.key === 'End') {
    target = visible[visible.length - 1];
  }
  if (!target) return;
  event.preventDefault();
  if (target.id !== route.record) navigate(withRoute(route, { record: target.id }), { replace: true });
}

// MARK: Filters

function chip({ label, count, on, glyph = null, title = null, onClick, key }) {
  return h('button', {
    class: cx('chip', on && 'is-on', count === 0 && !on && 'is-empty'), type: 'button', 'aria-pressed': String(on), title, onClick, key,
  }, glyph, h('span', { class: 'chip-label' }, label), count != null && h('span', { class: 'chip-count' }, formatCount(count)));
}

function tagButton(route, tags) {
  const sorted = [...tags].sort((a, b) => (b.count - a.count) || a.tag.localeCompare(b.tag));
  return h('button', {
    class: cx('btn small filter-btn', route.tag && 'is-on'), type: 'button', 'aria-haspopup': 'menu',
    title: L('Show only records with one tag', '태그 하나로 좁혀 보기'), disabled: sorted.length === 0 && !route.tag,
    onClick: (event) => openMenu(event.currentTarget, [
      route.tag && { label: L('Any tag', '모든 태그'), icon: 'close', onSelect: () => setRoute({ tag: '' }) },
      route.tag && 'divider',
      ...sorted.slice(0, 40).map((item) => ({
        label: `#${item.tag}`, hint: String(item.count), checked: route.tag.toLowerCase() === item.tag.toLowerCase(),
        onSelect: () => setRoute({ tag: item.tag }),
      })),
    ], { width: 220 }),
  }, icon('tag', { size: 14 }), h('span', { class: 'btn-label' }, route.tag ? `#${route.tag}` : L('Tag', '태그')), icon('chevronDown', { size: 12 }));
}

function sortButton(route, searching) {
  const label = searching ? L('Best match', '관련도순') : route.sort === 'created' ? L('Newest first', '최근 생성순') : L('Recently changed', '최근 변경순');
  return h('button', {
    class: 'btn small filter-btn', type: 'button', 'aria-haspopup': 'menu', disabled: searching,
    title: searching ? L('Search results are listed best match first', '검색 결과는 관련도순으로 나옵니다') : L('Order of the list', '목록 순서'),
    onClick: (event) => openMenu(event.currentTarget, [
      { label: L('Recently changed', '최근 변경순'), checked: route.sort !== 'created', onSelect: () => setRoute({ sort: 'updated' }) },
      { label: L('Newest first', '최근 생성순'), checked: route.sort === 'created', onSelect: () => setRoute({ sort: 'created' }) },
    ], { align: 'end' }),
  }, h('span', { class: 'btn-label' }, label), icon('chevronDown', { size: 12 }));
}

// MARK: The view

export function RecordsView(route) {
  const scope = route.project;
  const listEntry = query(url('/api/records', { project: scope, superseded: 1, limit: 1000 }));
  const graphEntry = query(url('/api/graph', { project: scope }));
  const tagsEntry = query(url('/api/tags', { project: scope }));

  // The field shows what is typed; the address catches up, and a change of address from
  // elsewhere (back, a link) replaces what is typed.
  if (typedFor !== route.q) {
    typed = route.q;
    typedFor = route.q;
  }
  const searching = route.q.trim() !== '';
  const searchEntry = searching ? query(url('/api/search', { q: route.q.trim(), project: scope, limit: 100 })) : null;
  if (searchEntry?.data !== undefined) lastHits = { q: route.q, scope, hits: searchEntry.data };
  if (!searching) lastHits = null;

  if (listEntry.data === undefined) {
    return h('div', { class: 'records', key: 'records' }, listEntry.error ? loadError(listEntry.error, () => retry(listEntry.path)) : skeleton(8));
  }

  const blocked = graphEntry.data ? blockedIds(graphEntry.data.records, graphEntry.data.links) : null;
  const stateOf = (record) => displayState(record, blocked);
  const hits = searching ? (searchEntry.data ?? (lastHits && lastHits.scope === scope ? lastHits.hits : null)) : null;
  const waiting = searching && searchEntry.data === undefined && !searchEntry.error;
  const snippets = new Map((hits ?? []).map((hit) => [hit.record.id, hit.snippet]));
  let base = searching ? (hits ?? []).map((hit) => hit.record) : listEntry.data;
  if (!searching) {
    const key = route.sort === 'created' ? 'createdAt' : 'updatedAt';
    base = [...base].sort((a, b) => (b[key] - a[key]) || (b.id - a.id));
  }

  const replaced = base.filter((record) => record.isSuperseded).length;
  const standing = route.superseded ? base : base.filter((record) => !record.isSuperseded);
  const wantedTag = route.tag.toLowerCase();
  const tagged = wantedTag ? standing.filter((record) => record.tags.some((tag) => tag.toLowerCase() === wantedTag)) : standing;
  const byKind = route.kinds.length > 0 ? tagged.filter((record) => route.kinds.includes(record.kind)) : tagged;
  const byState = route.states.length > 0 ? tagged.filter((record) => route.states.includes(stateOf(record))) : tagged;
  const visible = route.kinds.length > 0 ? byState.filter((record) => route.kinds.includes(record.kind)) : byState;

  const kindCounts = Object.fromEntries(KINDS.map((kind) => [kind, 0]));
  for (const record of byState) kindCounts[record.kind] += 1;
  const stateCounts = Object.fromEntries(STATES.map((state) => [state, 0]));
  for (const record of byKind) stateCounts[stateOf(record)] += 1;

  const filtered = route.kinds.length > 0 || route.states.length > 0 || route.tag !== '' || route.superseded;
  const listKey = `${scope}|${route.q}|${route.kinds}|${route.states}|${route.tag}|${route.superseded}|${route.sort}`;
  if (shownFor !== listKey) {
    shownFor = listKey;
    shown = PAGE;
  }
  // Keep the selected record on screen even when it lies beyond the first page.
  const selectedAt = visible.findIndex((record) => record.id === route.record);
  if (selectedAt >= shown) shown = Math.ceil((selectedAt + 1) / PAGE) * PAGE;
  const page = visible.slice(0, shown);
  const allScope = scope == null;

  return h('div', { class: 'records', key: 'records' },
    h('div', { class: 'records-tools' },
      h('div', { class: 'records-tools-row' },
        h('label', { class: 'filter-field' },
          icon('search'),
          h('input', {
            class: 'filter-input', type: 'search', value: typed, autocomplete: 'off', spellcheck: 'false',
            placeholder: allScope ? L('Search every project…', '모든 프로젝트에서 검색…') : L('Search this project…', '이 프로젝트에서 검색…'),
            'aria-label': L('Search records', '기록 검색'), 'data-records-search': true,
            onInput: (event) => onType(event.target.value),
            onKeydown: (event) => {
              if (event.key === 'Escape' && typed !== '') {
                event.preventDefault();
                event.stopPropagation();
                onType('');
              } else if (event.key === 'ArrowDown') {
                moveSelection(event, visible, route);
              }
            },
          }),
          typed !== '' && h('button', {
            class: 'icon-btn small', type: 'button', title: L('Clear search', '검색어 지우기'), 'aria-label': L('Clear search', '검색어 지우기'),
            onClick: () => onType(''),
          }, icon('close', { size: 14 }))),
        tagButton(route, tagsEntry.data ?? []),
        h('label', { class: 'check', title: L('Also list records that a newer record replaced', '더 새로운 기록으로 대체된 기록도 함께 봅니다') },
          h('input', { type: 'checkbox', checked: route.superseded, onChange: (event) => setRoute({ superseded: event.target.checked }) }),
          h('span', null, L('Include replaced', '대체된 기록 포함'), replaced > 0 && h('span', { class: 'check-count' }, ` ${replaced}`))),
        h('span', { class: 'records-tools-space' }),
        h('span', { class: 'records-total', role: 'status' },
          visible.length === base.length
            ? L(`${formatCount(visible.length)} ${visible.length === 1 ? 'record' : 'records'}`, `기록 ${formatCount(visible.length)}개`)
            : L(`${formatCount(visible.length)} of ${formatCount(base.length)}`, `${formatCount(base.length)}개 중 ${formatCount(visible.length)}개`)),
        sortButton(route, searching)),
      h('div', { class: 'records-chips' },
        h('div', { class: 'chip-group', role: 'group', 'aria-label': L('Kind', '종류') }, KINDS.map((kind) => chip({
          key: kind, label: kindPlural(kind), count: kindCounts[kind], on: route.kinds.includes(kind), glyph: kindIcon(kind),
          onClick: () => setRoute({ kinds: toggled(route.kinds, kind) }),
        }))),
        // "Session ended" is offered only when there is such a record, or when it is chosen.
        h('div', { class: 'chip-group', role: 'group', 'aria-label': L('State', '상태') }, STATES.filter((state) => state !== 'ended' || stateCounts.ended > 0 || route.states.includes('ended')).map((state) => chip({
          key: state, label: stateName(state), count: stateCounts[state], on: route.states.includes(state), glyph: stateGlyph(state, { label: false }),
          title: stateHint(state), onClick: () => setRoute({ states: toggled(route.states, state) }),
        }))),
        filtered && h('button', {
          class: 'link-btn', type: 'button', onClick: () => setRoute({ kinds: [], states: [], tag: '', superseded: false }),
        }, L('Clear filters', '필터 해제')))),
    searchEntry?.error
      ? loadError(searchEntry.error, () => retry(searchEntry.path))
      : visible.length === 0
        ? noRecords({ route, searching, filtered, total: listEntry.data.length, waiting })
        : h('div', {
          class: cx('record-list', waiting && 'is-waiting'), role: 'list', 'aria-label': L('Records', '기록'),
          onKeydown: (event) => {
            if (event.target.closest('.record-row')) moveSelection(event, visible, route);
          },
          updated: (node) => {
            // Bring a newly selected row into view, and keep keyboard focus on it.
            if (route.record == null || scrolledTo === route.record) return;
            const row = node.querySelector(`[data-record="${route.record}"]`);
            if (!row) return;
            scrolledTo = route.record;
            row.scrollIntoView({ block: 'nearest' });
            if (node.contains(document.activeElement)) row.focus({ preventScroll: true });
          },
          mounted: (node) => {
            const row = route.record != null && node.querySelector(`[data-record="${route.record}"]`);
            if (row) {
              scrolledTo = route.record;
              row.scrollIntoView({ block: 'center' });
            }
          },
        },
        page.map((record) => recordRow(record, stateOf(record), route, { snippet: searching ? snippets.get(record.id) ?? '' : null, showProject: allScope })),
        visible.length > shown && h('div', { class: 'record-more' },
          button(L(`Show ${Math.min(PAGE, visible.length - shown)} more`, `${Math.min(PAGE, visible.length - shown)}개 더 보기`), {
            onClick: () => {
              shown += PAGE;
              invalidate();
            },
          }),
          h('span', { class: 'field-hint' }, L(`${formatCount(visible.length - shown)} not shown`, `${formatCount(visible.length - shown)}개 숨김`))),
        searching && (hits?.length ?? 0) >= 100 && h('p', { class: 'record-note' },
          L('Showing the first 100 results. Add a word to narrow them down.', '처음 100개만 보입니다. 단어를 더 넣어 좁혀 보세요.')),
        !searching && listEntry.data.length >= 1000 && h('p', { class: 'record-note' },
          L('Showing the 1,000 most recently changed records. Search to find older ones.', '최근에 바뀐 기록 1,000개만 보입니다. 더 오래된 기록은 검색으로 찾으세요.'))));
}

function noRecords({ route, searching, filtered, total, waiting }) {
  if (waiting) return skeleton(5);
  if (searching) {
    return emptyState({
      icon: 'search',
      title: L(`No results for "${route.q}"`, `"${route.q}" 검색 결과가 없습니다`),
      message: L('Search finds records that contain every word you typed, in the title, the tags or the text.',
        '검색은 입력한 모든 단어가 제목, 태그, 본문 어딘가에 들어 있는 기록을 찾습니다.'),
      actions: [
        filtered && button(L('Clear filters', '필터 해제'), { onClick: () => setRoute({ kinds: [], states: [], tag: '', superseded: true }) }),
        route.project != null && h('a', { class: 'btn', href: formatRoute({ ...route, project: null, record: null }) }, L('Search every project', '모든 프로젝트에서 검색')),
      ],
    });
  }
  if (filtered && total > 0) {
    return emptyState({
      icon: 'records',
      title: L('No records match these filters', '조건에 맞는 기록이 없습니다'),
      message: L('Take a filter away to see more.', '필터를 줄이면 더 많은 기록이 보입니다.'),
      actions: button(L('Clear filters', '필터 해제'), { kind: 'primary', onClick: () => setRoute({ kinds: [], states: [], tag: '', superseded: false }) }),
    });
  }
  if (total > 0) {
    return emptyState({
      icon: 'records',
      title: L('Only replaced records here', '대체된 기록만 있습니다'),
      message: L('Every record in this scope was replaced by a newer one.', '이 범위의 기록은 모두 더 새로운 기록으로 대체되었습니다.'),
      actions: h('a', { class: 'btn', href: recordsHref(route.project, { superseded: true }) }, L('Include replaced', '대체된 기록 포함')),
    });
  }
  return emptyState({
    icon: 'records',
    title: L('No records yet', '아직 기록이 없습니다'),
    message: L('Agents save tasks, decisions and notes here as they work. You can also add one yourself.',
      '에이전트가 일하면서 할 일, 결정, 메모를 여기에 남깁니다. 직접 추가할 수도 있습니다.'),
    actions: button(L('New record', '새 기록'), { icon: 'plus', kind: 'primary', onClick: () => newRecord({ projectId: route.project }) }),
  });
}

/** Puts the cursor in the search field, for the "/" shortcut. */
export function focusRecordsSearch() {
  const field = document.querySelector('[data-records-search]');
  if (!field) return false;
  field.focus();
  field.select();
  return true;
}
