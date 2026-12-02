// The frame around every screen: the sidebar with the projects, the top bar, and the live
// strip, which lists what is in progress right now across all projects wherever you are.

import { h, cx } from './dom.js';
import { icon } from './icons.js';
import { L, language, setLanguage } from './i18n.js';
import { ago, age } from './format.js';
import { query, queryFrom, live } from './state.js';
import { invalidate } from './render.js';
import { currentRoute, formatRoute, navigate, viewRoute, VIEWS } from './router.js';
import { remember, remembered } from './storage.js';
import { themePreference, setTheme } from './theme.js';
import { openMenu } from './layer.js';
import { agent, agentName, stateGlyph, stateHint, stateName, staleMark, iconButton, counted } from './components.js';
import { hasEnded } from './model.js';
import { projectHref, projectRecordRoute, recordsHref } from './actions.js';
import { openPalette } from './palette.js';
import { newRecord } from './editors/record.js';
import { newProject, editProject, archiveProject, askDeleteProject } from './editors/project.js';

// MARK: Shared lookups

/** Active projects, most recently active first, or null while loading. */
export function activeProjects() {
  return query('/api/now').data?.projects ?? null;
}

/** Every project, archived ones included, or null while loading. */
export function everyProject() {
  return query('/api/projects?archived=1').data ?? null;
}

export function findProject(id) {
  return (everyProject() ?? activeProjects() ?? []).find((item) => item.project.id === id) ?? null;
}

export function projectName(id) {
  return findProject(id)?.project.name ?? `#${id}`;
}

/**
 * What is claimed across the active projects, told apart by who is behind the claim: `live`
 * is in progress now, `ended` is work whose session is gone, so nobody is working on it.
 * Each is a list of `{ record, projectName }`, oldest claim first. `liveIn` and `endedIn`
 * count them for one project. Everything that says "in progress" counts `live` only.
 */
export function claimedWork(now = query('/api/now').data) {
  const live = [];
  const ended = [];
  for (const item of now?.doing ?? []) (hasEnded(item.record) ? ended : live).push(item);
  const countIn = (list) => (projectId) => list.reduce((sum, item) => sum + (item.record.projectId === projectId ? 1 : 0), 0);
  return { known: now != null, live, ended, liveIn: countIn(live), endedIn: countIn(ended) };
}

// MARK: Sidebar

let showArchived = remembered('archived') === '1';

function projectRow(summary, route, work) {
  const { project, stats } = summary;
  const current = VIEWS.includes(route.view) && route.project === project.id;
  const archived = project.status === 'archived';
  // An archived project is not in the list of what is going on: its own count has to do.
  const doing = work.known && !archived ? work.liveIn(project.id) : stats.doing;
  const ended = work.known && !archived ? work.endedIn(project.id) : 0;
  const quiet = doing === 0 && ended === 0 && stats.openTasks === 0;
  return h('div', { class: cx('project-row', current && 'is-current', archived && 'is-archived'), key: `p${project.id}` },
    h('a', { class: 'project-link', href: projectHref(project.id, route), 'aria-current': current ? 'page' : null, title: project.name },
      h('span', { class: 'project-name' }, archived && icon('archive', { size: 13 }), h('span', { class: 'project-name-text' }, project.name)),
      h('span', { class: 'project-meta' },
        doing > 0 && h('span', { class: 'project-doing' }, stateGlyph('doing', { label: false }), L(`${doing} in progress`, `진행 중 ${doing}`)),
        // Only where nothing is in progress: otherwise the row says too much.
        doing === 0 && ended > 0 && h('span', { class: 'project-ended', title: stateHint('ended') }, stateGlyph('ended', { label: false }), `${stateName('ended')} ${ended}`),
        stats.openTasks > 0 && h('span', { class: 'project-open', title: L('Tasks that are open', '아직 시작하지 않은 할 일') }, L(`${stats.openTasks} to do`, `할 일 ${stats.openTasks}`)),
        quiet && h('span', { class: 'project-quiet' }, stats.lastActivity != null ? L(`active ${ago(stats.lastActivity)}`, `${ago(stats.lastActivity)} 활동`) : L('no records yet', '기록 없음')))),
    h('button', {
      class: 'icon-btn small project-more', type: 'button', title: L('Project actions', '프로젝트 작업'), 'aria-label': L(`Actions for ${project.name}`, `${project.name} 작업`),
      onClick: (event) => openMenu(event.currentTarget, [
        { label: L('Edit project…', '프로젝트 편집…'), icon: 'edit', onSelect: () => editProject(project) },
        { label: archived ? L('Unarchive', '보관 해제') : L('Archive', '보관'), icon: 'archive', onSelect: () => archiveProject(project, !archived) },
        'divider',
        { label: L('Delete…', '삭제…'), icon: 'trash', danger: true, onSelect: () => askDeleteProject(summary) },
      ], { align: 'start' }),
    }, icon('more', { size: 14 })));
}

export function Sidebar(route) {
  const active = activeProjects();
  const every = everyProject();
  const archived = (every ?? []).filter((item) => item.project.status === 'archived');
  const work = claimedWork();
  const doing = work.live.length;
  const allCurrent = VIEWS.includes(route.view) && route.project == null;
  const view = VIEWS.includes(route.view) ? route.view : 'now';

  return h('aside', { class: 'sidebar', 'aria-label': L('Projects and navigation', '프로젝트와 탐색') },
    h('a', { class: 'brand', href: '#/', title: 'Troy' },
      h('span', { class: 'brand-mark' }, icon('troy', { size: 18 })),
      h('span', { class: 'brand-name' }, 'Troy')),
    h('nav', { class: 'sidebar-scroll', 'aria-label': L('Projects', '프로젝트') },
      h('a', {
        class: cx('nav-item', allCurrent && 'is-current'), 'aria-current': allCurrent ? 'page' : null,
        href: formatRoute(viewRoute(route, view, null)),
      },
      icon('projects'),
      h('span', { class: 'nav-label' }, L('All projects', '모든 프로젝트')),
      doing > 0 && h('span', { class: 'nav-live', title: L(`${doing} in progress across all projects`, `전체 프로젝트에서 진행 중 ${doing}개`) },
        stateGlyph('doing', { label: false }), String(doing))),
      h('div', { class: 'nav-heading' },
        h('span', null, L('Projects', '프로젝트')),
        iconButton('plus', L('New project', '새 프로젝트'), () => newProject(), { small: true })),
      active == null
        ? h('div', { class: 'nav-loading' })
        : active.length === 0
          ? h('p', { class: 'nav-empty' }, L('No projects yet. An agent creates one with its first save.', '아직 프로젝트가 없습니다. 에이전트가 처음 저장할 때 만들어집니다.'))
          : active.map((summary) => projectRow(summary, route, work)),
      archived.length > 0 && h('button', {
        class: 'nav-quiet', type: 'button', 'aria-expanded': String(showArchived),
        onClick: () => {
          showArchived = !showArchived;
          remember('archived', showArchived ? '1' : null);
          invalidate();
        },
      }, icon(showArchived ? 'chevronDown' : 'chevronRight', { size: 12 }), L(`Archived (${archived.length})`, `보관된 프로젝트 (${archived.length})`)),
      showArchived && archived.map((summary) => projectRow(summary, route, work))),
    h('nav', { class: 'sidebar-foot', 'aria-label': L('More', '기타') },
      h('a', { class: cx('nav-item', route.view === 'insights' && 'is-current'), href: '#/insights', 'aria-current': route.view === 'insights' ? 'page' : null },
        icon('insights'), h('span', { class: 'nav-label' }, L('Insights', '인사이트'))),
      h('a', { class: cx('nav-item', route.view === 'settings' && 'is-current'), href: '#/settings', 'aria-current': route.view === 'settings' ? 'page' : null },
        icon('settings'), h('span', { class: 'nav-label' }, L('Settings', '설정')))));
}

// MARK: Top bar

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '');

export function shortcutLabel(key) {
  return isMac ? `⌘${key}` : `Ctrl ${key}`;
}

function viewTabs(route) {
  const tabs = [
    ['now', 'now', L('Now', '현황'), L('What is going on (1)', '지금 무슨 일이 일어나고 있는지 (1)')],
    ['graph', 'graph', L('Graph', '그래프'), L('How the records connect (2)', '기록이 어떻게 이어지는지 (2)')],
    ['records', 'records', L('Records', '기록'), L('Every record, with filters (3)', '모든 기록과 필터 (3)')],
  ];
  return h('nav', { class: 'tabs', 'aria-label': L('Views', '보기') }, tabs.map(([view, glyph, label, hint]) => {
    const current = route.view === view;
    return h('a', {
      class: cx('tab', current && 'is-current'), href: formatRoute(viewRoute(route, view)), title: hint, 'aria-current': current ? 'page' : null, key: view,
    }, icon(glyph), h('span', null, label));
  }));
}

function liveIndicator() {
  const status = live.status;
  const text = status === 'live' ? L('Live', '실시간')
    : status === 'offline' ? L('Disconnected', '연결 끊김')
      : status === 'reconnecting' ? L('Reconnecting', '다시 연결 중') : L('Connecting', '연결 중');
  const hint = status === 'live'
    ? L('This page updates by itself when an agent or you change something.', '에이전트나 내가 무언가를 바꾸면 이 화면이 스스로 갱신됩니다.')
    : status === 'offline'
      ? L('Troy is not answering. Run "troy ui" to start it again.', 'Troy가 응답하지 않습니다. "troy ui"를 실행해 다시 시작하세요.')
      : L('Looking for the Troy server…', 'Troy 서버를 찾는 중…');
  return h('span', { class: cx('live', `live-${status}`), title: hint, role: 'status' }, h('span', { class: 'live-dot' }), h('span', { class: 'live-text' }, text));
}

function themeButton() {
  const preference = themePreference();
  const glyph = preference === 'light' ? 'sun' : preference === 'dark' ? 'moon' : 'monitor';
  const label = L('Theme', '테마');
  return h('button', {
    class: 'icon-btn', type: 'button', title: label, 'aria-label': label, 'aria-haspopup': 'menu',
    onClick: (event) => openMenu(event.currentTarget, [
      { label: L('Follow the system', '시스템 설정 따르기'), icon: 'monitor', checked: preference === 'system', onSelect: () => setTheme('system') },
      { label: L('Light', '밝게'), icon: 'sun', checked: preference === 'light', onSelect: () => setTheme('light') },
      { label: L('Dark', '어둡게'), icon: 'moon', checked: preference === 'dark', onSelect: () => setTheme('dark') },
    ], { align: 'end' }),
  }, icon(glyph));
}

function languageButton() {
  const korean = language() === 'ko';
  const hint = korean ? 'Switch to English' : '한국어로 바꾸기';
  return h('button', {
    class: 'icon-btn lang-btn', type: 'button', title: hint, 'aria-label': hint, lang: korean ? 'en' : 'ko',
    onClick: () => setLanguage(korean ? 'en' : 'ko'),
  }, h('span', { class: 'lang-now', 'aria-hidden': 'true' }, korean ? '한' : 'EN'));
}

export function Topbar(route) {
  const scoped = VIEWS.includes(route.view);
  const title = route.view === 'settings' ? L('Settings', '설정')
    : route.view === 'insights' ? L('Insights', '인사이트')
      : route.project == null ? L('All projects', '모든 프로젝트') : projectName(route.project);
  const project = scoped && route.project != null ? findProject(route.project)?.project : null;
  return h('header', { class: 'topbar' },
    h('div', { class: 'topbar-title' },
      h('h1', { class: 'topbar-name', title }, title),
      project?.status === 'archived' && h('span', { class: 'pill' }, L('Archived', '보관됨'))),
    scoped && viewTabs(route),
    h('div', { class: 'topbar-space' }),
    h('button', {
      class: 'search-btn', type: 'button', onClick: () => openPalette(),
      title: L(`Search records, projects and commands (${shortcutLabel('K')})`, `기록, 프로젝트, 명령 검색 (${shortcutLabel('K')})`),
    }, icon('search'), h('span', { class: 'search-btn-text' }, L('Search or jump to…', '검색 또는 이동…')), h('kbd', null, shortcutLabel('K'))),
    h('button', {
      class: 'btn primary new-record', type: 'button', onClick: () => newRecord({ projectId: scoped ? route.project : null }),
      title: L('New record', '새 기록'),
    }, icon('plus'), h('span', { class: 'btn-label' }, L('New record', '새 기록'))),
    languageButton(),
    themeButton(),
    liveIndicator());
}

// MARK: The live strip

/** How many chips fit in the strip; the rest go behind the "more" button. Measured after drawing. */
let fits = Infinity;

function measureStrip(row) {
  const chips = Array.from(row.querySelectorAll('.live-chip'));
  const gap = 8;
  const widths = chips.map((chip) => chip.getBoundingClientRect().width);
  const all = widths.reduce((sum, width) => sum + width, 0) + gap * Math.max(0, chips.length - 1);
  let next = Infinity;
  if (all > row.clientWidth + 0.5) {
    // Not all fit: leave room for the button that lists the rest.
    const button = row.querySelector('.strip-more');
    const room = row.clientWidth - (button ? button.getBoundingClientRect().width : 96) - gap;
    let used = 0;
    next = 0;
    for (const width of widths) {
      if (used + width > room + 0.5) break;
      used += width + gap;
      next += 1;
    }
    next = Math.max(1, next);
  }
  if (next !== fits) {
    fits = next;
    invalidate();
  }
}

function liveChip(item, route, clipped, showProject) {
  const record = item.record;
  const selected = route.record === record.id;
  return h('a', {
    class: cx('live-chip', record.stale && 'is-stale', selected && 'is-selected', clipped && 'is-clipped'), key: `r${record.id}`,
    href: formatRoute(projectRecordRoute(record, route)), title: record.title, tabindex: clipped ? -1 : null, 'aria-hidden': clipped ? 'true' : null,
  },
  stateGlyph('doing', { stale: record.stale, label: false }),
  h('span', { class: 'live-chip-text' },
    h('span', { class: 'live-chip-title' }, record.headline),
    h('span', { class: 'live-chip-meta' },
      agent(record.assignee, { glyph: false }),
      record.claimedAt != null && h('span', { class: 'live-chip-age' }, age(record.claimedAt)),
      record.stale && staleMark(),
      showProject && h('span', { class: 'live-chip-project' }, item.projectName))));
}

function readyHint(route, now) {
  const projects = now.data.projects;
  // What could start: the open project's ready tasks, or those of the project touched last.
  const target = route.project != null && VIEWS.includes(route.view)
    ? projects.find((item) => item.project.id === route.project)
    : projects.find((item) => item.stats.openTasks > 0);
  if (!target || target.stats.openTasks === 0) return null;
  const overview = queryFrom(now, `/api/projects/${target.project.id}/overview`).data;
  if (!overview || overview.ready.length === 0) return null;
  const shown = overview.ready.slice(0, 3);
  return h('div', { class: 'strip-next' },
    h('span', { class: 'strip-next-label' }, route.project == null
      ? L(`Can start now in ${target.project.name}:`, `${target.project.name}에서 바로 시작할 수 있는 일:`)
      : L('Can start now:', '바로 시작할 수 있는 일:')),
    shown.map((record) => h('a', {
      class: 'ready-chip', key: `r${record.id}`, href: formatRoute(projectRecordRoute(record, route)), title: record.title,
    }, stateGlyph('ready', { label: false }), h('span', { class: 'ready-chip-title' }, record.headline))),
    overview.ready.length > shown.length && h('a', { class: 'strip-link', href: recordsHref(target.project.id, { states: ['ready'] }) },
      L(`${overview.ready.length - shown.length} more`, `${overview.ready.length - shown.length}개 더`)));
}

/** A menu of records, under their project's name when they come from more than one. */
function workMenu(items, heading = null) {
  const menu = heading ? [{ heading }] : [];
  const several = new Set(items.map((item) => item.record.projectId)).size > 1;
  let last = null;
  for (const item of [...items].sort((a, b) => a.projectName.localeCompare(b.projectName))) {
    if (several && item.projectName !== last) {
      menu.push({ heading: item.projectName });
      last = item.projectName;
    }
    menu.push({
      label: item.record.headline,
      hint: `${agentName(item.record.assignee)} ${item.record.claimedAt != null ? age(item.record.claimedAt) : ''}`.trim(),
      onSelect: () => navigate(projectRecordRoute(item.record, currentRoute())),
    });
  }
  return menu;
}

/** Work whose session has ended: one calm button that lists it. Nothing here pulses. */
function endedNote(ended) {
  if (ended.length === 0) return null;
  return h('button', {
    class: 'strip-ended', type: 'button', 'aria-haspopup': 'menu', title: stateHint('ended'),
    onClick: (event) => openMenu(event.currentTarget,
      workMenu(ended, L('Claimed, but the session is gone: nobody is working on these now', '맡았던 세션이 끝나 지금은 아무도 작업하지 않습니다')),
      { align: 'end', width: 380 }),
  }, stateGlyph('ended', { label: false }), h('span', null, `${stateName('ended')} ${ended.length}`), icon('chevronDown', { size: 12 }));
}

export function LiveStrip(route) {
  const now = query('/api/now');
  if (now.data === undefined) return h('section', { class: 'strip is-loading', 'aria-label': L('In progress now', '지금 진행 중') });
  const projects = now.data.projects;
  if (projects.length === 0) return null;
  // In progress now is what has a session behind it; work whose session ended is named apart.
  const { live: doing, ended } = claimedWork(now.data);

  if (doing.length === 0) {
    return h('section', { class: 'strip is-idle', 'aria-label': L('In progress now', '지금 진행 중') },
      h('div', { class: 'strip-label' }, h('span', { class: 'st st-idle' }, h('span', { class: 'st-ring' })),
        h('span', null, L('Nothing is in progress right now.', '지금 진행 중인 작업이 없습니다.'))),
      endedNote(ended),
      readyHint(route, now));
  }

  const several = new Set(doing.map((item) => item.record.projectId)).size > 1 || projects.length > 1;
  const hidden = Number.isFinite(fits) ? Math.max(0, doing.length - fits) : 0;
  return h('section', { class: 'strip', 'aria-label': L('In progress now', '지금 진행 중') },
    h('div', { class: 'strip-label' },
      stateGlyph('doing', { label: false }),
      h('span', { class: 'strip-label-text' }, L('In progress now', '지금 진행 중')),
      h('span', { class: 'strip-count' }, String(doing.length))),
    h('div', { class: 'strip-row', mounted: measureStrip, updated: measureStrip },
      h('div', { class: 'strip-items' },
        doing.map((item, index) => liveChip(item, route, index >= fits, several && item.record.projectId !== route.project))),
      hidden > 0 && h('button', {
        class: 'strip-more', type: 'button', 'aria-haspopup': 'menu',
        title: L(`Show all ${doing.length} records in progress`, `진행 중인 기록 ${doing.length}개 모두 보기`),
        onClick: (event) => openMenu(event.currentTarget, workMenu(doing), { align: 'end', width: 380 }),
      }, L(`+${hidden} more`, `+${hidden}개 더`), icon('chevronDown', { size: 12 }))),
    endedNote(ended));
}

/** For the summary line under "All projects". */
export function totals(projects) {
  const records = projects.reduce((sum, item) => sum + item.stats.records, 0);
  return `${counted(projects.length, 'project', '프로젝트')}, ${counted(records, 'record', '기록')}`;
}

if (typeof window !== 'undefined') {
  // A wider or narrower window fits a different number of chips.
  window.addEventListener('resize', () => {
    fits = Infinity;
    invalidate();
  });
}
