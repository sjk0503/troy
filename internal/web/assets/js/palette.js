// The command palette (Ctrl+K or Cmd+K): find a record, jump to a project, run a command.
// Records are looked up in the current project by default, and in all of them on a toggle.

import { h, cx } from './dom.js';
import { icon } from './icons.js';
import { L, language, setLanguage } from './i18n.js';
import { api, url } from './api.js';
import { peek } from './state.js';
import { drawLayerNow, invalidateLayer } from './render.js';
import { currentRoute, navigate, viewRoute, VIEWS } from './router.js';
import { setTheme } from './theme.js';
import { addLayerPart, closeMenu } from './layer.js';
import { agent, kindIcon, recordGlyph, recordId, stateGlyph, titleLine } from './components.js';
import { isLive } from './model.js';
import { copyBrief, projectRecordRoute, recordRoute } from './actions.js';
import { newRecord } from './editors/record.js';
import { newProject } from './editors/project.js';
import { showAgentView } from './brief.js';

let isOpen = false;
let text = '';
let everywhere = false;
let hits = null;
let hitsFor = '';
let searching = false;
let active = 0;
let timer = null;
let returnFocus = null;

export function openPalette() {
  if (isOpen) return;
  const route = currentRoute();
  returnFocus = document.activeElement;
  isOpen = true;
  text = '';
  hits = null;
  hitsFor = '';
  searching = false;
  active = 0;
  everywhere = !(VIEWS.includes(route.view) && route.project != null);
  closeMenu();
  // Drawn at once, so the input has focus before the keys typed right after the shortcut.
  drawLayerNow();
}

export function closePalette() {
  if (!isOpen) return;
  isOpen = false;
  clearTimeout(timer);
  invalidateLayer();
  const target = returnFocus;
  returnFocus = null;
  if (target?.isConnected) setTimeout(() => target.focus?.(), 0);
}

export function paletteIsOpen() {
  return isOpen;
}

function scopeProject() {
  const route = currentRoute();
  return VIEWS.includes(route.view) ? route.project : null;
}

function search() {
  clearTimeout(timer);
  const wanted = text.trim();
  const key = `${everywhere ? 'all' : scopeProject()}|${wanted}`;
  if (wanted === '') {
    hits = null;
    hitsFor = '';
    searching = false;
    return;
  }
  if (key === hitsFor) return;
  searching = true;
  timer = setTimeout(async () => {
    try {
      const found = await api.get(url('/api/search', { q: wanted, project: everywhere ? null : scopeProject(), limit: 8 }));
      if (key !== `${everywhere ? 'all' : scopeProject()}|${text.trim()}`) return;
      hits = found;
    } catch {
      hits = [];
    }
    hitsFor = key;
    searching = false;
    active = 0;
    invalidateLayer();
  }, 160);
}

function matches(label, wanted) {
  if (wanted === '') return true;
  const hay = label.toLowerCase();
  return wanted.toLowerCase().split(/\s+/).filter(Boolean).every((word) => hay.includes(word));
}

/** Everything the palette offers for the text typed so far, in sections. */
function sections() {
  const route = currentRoute();
  const wanted = text.trim();
  const now = peek('/api/now');
  const projects = now?.projects ?? [];
  const project = scopeProject();
  const names = new Map(projects.map((item) => [item.project.id, item.project.name]));
  const result = [];

  // Records: what is in progress while nothing is typed, search results after.
  if (wanted === '') {
    // Only what has a session behind it is in progress now.
    const doing = (now?.doing ?? []).filter((item) => isLive(item.record) && (everywhere || project == null || item.record.projectId === project)).slice(0, 6);
    if (doing.length > 0) {
      result.push({
        title: L('In progress now', '지금 진행 중'),
        items: doing.map((item) => ({
          key: `r${item.record.id}`, record: item.record, projectName: everywhere || project == null ? item.projectName : null,
          run: () => navigate(projectRecordRoute(item.record)),
        })),
      });
    }
  } else if (hits != null) {
    result.push({
      title: everywhere || project == null ? L('Records in all projects', '모든 프로젝트의 기록') : L(`Records in ${names.get(project) ?? ''}`, `${names.get(project) ?? ''}의 기록`),
      empty: hits.length === 0 ? L('No record contains all of these words.', '이 단어를 모두 포함한 기록이 없습니다.') : null,
      items: hits.map((hit) => ({
        key: `r${hit.record.id}`, record: hit.record, snippet: hit.snippet,
        projectName: everywhere || project == null ? names.get(hit.record.projectId) ?? null : null,
        run: () => navigate(recordRoute(hit.record)),
      })),
    });
  }

  const view = VIEWS.includes(route.view) ? route.view : 'now';
  const liveIn = (projectId) => (now?.doing ?? []).filter((item) => item.record.projectId === projectId && isLive(item.record)).length;
  const projectItems = projects.filter((item) => matches(item.project.name, wanted)).slice(0, wanted === '' ? 5 : 8).map((item) => ({
    key: `p${item.project.id}`, glyph: 'folder', label: item.project.name,
    hint: liveIn(item.project.id) > 0 ? L(`${liveIn(item.project.id)} in progress`, `진행 중 ${liveIn(item.project.id)}`) : '',
    live: liveIn(item.project.id) > 0,
    run: () => navigate(viewRoute(route, view, item.project.id)),
  }));
  if (projectItems.length > 0) result.push({ title: L('Projects', '프로젝트'), items: projectItems });

  const current = project != null ? projects.find((item) => item.project.id === project)?.project : null;
  const commands = [
    { glyph: 'plus', label: L('New record', '새 기록'), run: () => newRecord({ projectId: project }) },
    { glyph: 'plus', label: L('New project', '새 프로젝트'), run: () => newProject() },
    VIEWS.includes(route.view) && { glyph: 'now', label: L('Go to Now', '현황으로 이동'), hint: '1', run: () => navigate(viewRoute(route, 'now')) },
    VIEWS.includes(route.view) && { glyph: 'graph', label: L('Go to Graph', '그래프로 이동'), hint: '2', run: () => navigate(viewRoute(route, 'graph')) },
    VIEWS.includes(route.view) && { glyph: 'records', label: L('Go to Records', '기록으로 이동'), hint: '3', run: () => navigate(viewRoute(route, 'records')) },
    { glyph: 'projects', label: L('All projects', '모든 프로젝트'), run: () => navigate({ view: 'now', project: null, record: null }) },
    current && { glyph: 'copy', label: L('Copy session brief', '인계 메모 복사'), run: () => copyBrief(current.id) },
    current && { glyph: 'eye', label: L('What agents see at session start', '세션 시작 때 에이전트가 보는 내용'), run: () => showAgentView(current) },
    { glyph: 'plug', label: L('Connect an AI client', 'AI 클라이언트 연결'), run: () => navigate({ view: 'settings', section: 'clients' }) },
    { glyph: 'settings', label: L('Settings', '설정'), run: () => navigate({ view: 'settings', section: null }) },
    { glyph: 'sun', label: L('Theme: light', '테마: 밝게'), run: () => setTheme('light') },
    { glyph: 'moon', label: L('Theme: dark', '테마: 어둡게'), run: () => setTheme('dark') },
    { glyph: 'monitor', label: L('Theme: follow the system', '테마: 시스템 설정 따르기'), run: () => setTheme('system') },
    language() === 'ko'
      ? { glyph: 'arrowRight', label: 'Switch to English', run: () => setLanguage('en') }
      : { glyph: 'arrowRight', label: '한국어로 바꾸기', run: () => setLanguage('ko') },
  ].filter(Boolean).filter((command) => matches(command.label, wanted)).map((command, index) => ({ key: `c${index}-${command.label}`, ...command }));
  if (commands.length > 0) result.push({ title: L('Commands', '명령'), items: wanted === '' ? commands.slice(0, 6) : commands });
  return result;
}

function row(item, isActive, onRun, onHover) {
  const content = item.record
    ? [
      recordGlyph(item.record),
      kindIcon(item.record.kind),
      h('span', { class: 'palette-text' },
        titleLine(item.record, { class: 'palette-title' }),
        item.snippet && h('span', { class: 'palette-snippet' }, item.snippet)),
      isLive(item.record) && agent(item.record.assignee, { glyph: false }),
      item.projectName && h('span', { class: 'palette-project' }, item.projectName),
      recordId(item.record.id),
    ]
    : [
      h('span', { class: 'palette-glyph' }, icon(item.glyph, { size: 15 })),
      h('span', { class: 'palette-text' }, h('span', { class: 'palette-title' }, item.label)),
      item.live && stateGlyph('doing', { label: false }),
      item.hint && h('span', { class: cx('palette-hint', item.live && 'is-live') }, item.hint),
    ];
  return h('button', {
    class: cx('palette-row', isActive && 'is-active'), type: 'button', role: 'option', 'aria-selected': String(isActive), key: item.key, tabindex: -1,
    onClick: onRun, onMousemove: onHover,
    updated: (node) => {
      if (isActive) node.scrollIntoView({ block: 'nearest' });
    },
  }, content);
}

function Palette() {
  if (!isOpen) return null;
  const groups = sections();
  const flat = groups.flatMap((group) => group.items);
  if (active >= flat.length) active = Math.max(0, flat.length - 1);
  const project = scopeProject();
  const run = (item) => {
    closePalette();
    item.run();
  };
  let index = -1;
  return h('div', {
    class: 'palette-scrim', 'data-modal': true,
    onMousedown: (event) => {
      if (event.target === event.currentTarget) closePalette();
    },
  },
  h('div', {
    class: 'palette', role: 'dialog', 'aria-modal': 'true', 'aria-label': L('Search and commands', '검색과 명령'),
    onKeydown: (event) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        closePalette();
      } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        if (flat.length > 0) active = (active + (event.key === 'ArrowDown' ? 1 : -1) + flat.length) % flat.length;
        invalidateLayer();
      } else if (event.key === 'Enter') {
        event.preventDefault();
        if (flat[active]) run(flat[active]);
      } else if (event.key === 'Tab') {
        // One field and a toggle: Tab switches between this project and all of them.
        event.preventDefault();
        if (project != null) {
          everywhere = !everywhere;
          hitsFor = '';
          search();
          invalidateLayer();
        }
      }
    },
  },
  h('div', { class: 'palette-field' },
    icon('search'),
    h('input', {
      class: 'palette-input', type: 'text', value: text, autocomplete: 'off', spellcheck: 'false', role: 'combobox', 'aria-expanded': 'true',
      'aria-label': L('Search records, projects and commands', '기록, 프로젝트, 명령 검색'),
      placeholder: L('Search records, projects and commands…', '기록, 프로젝트, 명령 검색…'),
      mounted: (node) => node.focus(),
      onInput: (event) => {
        text = event.target.value;
        active = 0;
        search();
        invalidateLayer();
      },
    }),
    project != null && h('button', {
      class: cx('palette-scope', everywhere && 'is-on'), type: 'button', 'aria-pressed': String(everywhere),
      title: L('Search records in every project (Tab)', '모든 프로젝트의 기록에서 검색 (Tab)'),
      onClick: () => {
        everywhere = !everywhere;
        hitsFor = '';
        search();
        invalidateLayer();
      },
    }, everywhere ? L('All projects', '모든 프로젝트') : L('This project', '이 프로젝트'), h('kbd', null, 'Tab'))),
  h('div', { class: 'palette-results', role: 'listbox' },
    groups.map((group) => h('div', { class: 'palette-group', key: group.title },
      h('div', { class: 'palette-heading' }, group.title),
      group.empty && h('p', { class: 'palette-empty' }, group.empty),
      group.items.map((item) => {
        index += 1;
        const at = index;
        return row(item, at === active, () => run(item), () => {
          if (active !== at) {
            active = at;
            invalidateLayer();
          }
        });
      }))),
    searching && hits == null && h('p', { class: 'palette-empty' }, L('Searching…', '검색 중…')),
    flat.length === 0 && !searching && h('p', { class: 'palette-empty' }, L('Nothing matches.', '일치하는 항목이 없습니다.'))),
  h('div', { class: 'palette-foot' },
    h('span', null, h('kbd', null, '↑'), h('kbd', null, '↓'), L(' to move', ' 이동')),
    h('span', null, h('kbd', null, 'Enter'), L(' to open', ' 열기')),
    h('span', null, h('kbd', null, 'Esc'), L(' to close', ' 닫기')))));
}

addLayerPart(Palette);
