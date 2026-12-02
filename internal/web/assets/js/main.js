// Troy's web app. This file starts everything and draws the frame around the current view:
// sidebar, top bar, live strip, the view, and the inspector beside it.

import { h, patch, cx } from './dom.js';
import { icon } from './icons.js';
import { initLanguage, onLanguageChange, L } from './i18n.js';
import { initTheme, onThemeChange } from './theme.js';
import { startRouter, currentRoute, navigate, formatRoute, parseRoute, viewRoute, VIEWS } from './router.js';
import { beginDraw, endDraw, connectLive, disconnectLive, isCurrent, onDataChange, query, refresh, live } from './state.js';
import { onSignedIn, onSignedOut, startSession } from './api.js';
import { setDrawing, invalidate, invalidateLayer, drawNow } from './render.js';
import { remember, remembered } from './storage.js';
import { drawLayer, dialogIsOpen, menuIsOpen, toast } from './layer.js';
import { Sidebar, Topbar, LiveStrip, claimedWork } from './shell.js';
import { NowView } from './views/now.js';
import { RecordsView, focusRecordsSearch } from './views/records.js';
import { SettingsView } from './views/settings.js';
import { FirstRunView } from './views/firstrun.js';
import { InsightsView } from './views/insights.js';
import { GraphView } from './graph-host.js';
import { Inspector, inspectedRecord } from './inspector.js';
import { openPalette, closePalette, paletteIsOpen } from './palette.js';
import { newRecord, editRecord } from './editors/record.js';
import { closeInspector, copy, isLeaving } from './actions.js';

const pageRoot = document.getElementById('app');
const layerRoot = document.getElementById('layer');

let signedOut = false;
/** Signed out after having been signed in (Troy was restarted), rather than never signed in. */
let lostSession = false;
/** True while the address is the home the app picked by itself, not one the person chose. */
let pickedHome = false;
let goneProject = null;

// MARK: The page

function SignedOut() {
  return h('div', { class: 'signed-out' },
    h('div', { class: 'signed-out-card' },
      h('span', { class: 'brand-mark start-mark' }, icon('troy', { size: 26 })),
      lostSession
        ? h('h1', { class: 'start-title' }, L('Open Troy again', 'Troy를 다시 열어 주세요'))
        : h('h1', { class: 'start-title' }, L('Open Troy from the terminal', '터미널에서 Troy를 열어 주세요')),
      lostSession
        ? h('p', { class: 'start-lead' }, L('This browser is no longer signed in to Troy. That happens when Troy was restarted. Your data is untouched.',
          '이 브라우저의 Troy 로그인이 풀렸습니다. Troy를 다시 시작하면 그렇게 됩니다. 데이터는 그대로입니다.'))
        : h('p', { class: 'start-lead' }, L('This browser is not signed in to Troy yet. To keep your data to yourself, Troy signs a browser in with the address "troy ui" opens, and that address works only once. Your data is untouched.',
          '이 브라우저는 아직 Troy에 로그인되지 않았습니다. 데이터를 지키기 위해 Troy는 "troy ui"가 여는 주소로 브라우저를 로그인하며, 그 주소는 한 번만 쓸 수 있습니다. 데이터는 그대로입니다.')),
      h('p', { class: 'start-lead' }, L('Run this in a terminal. Troy opens a fresh page that is signed in, and if Troy is already running it opens that same Troy:',
        '터미널에서 이 명령을 실행하면 로그인된 새 화면이 열립니다. Troy가 이미 실행 중이면 그 Troy가 열립니다:')),
      h('button', { class: 'code-chip is-large', type: 'button', title: L('Copy this command', '이 명령 복사'), onClick: () => copy('troy ui', L('Command copied', '명령을 복사했습니다')) },
        h('code', null, 'troy ui'), icon('copy', { size: 14 })),
      h('p', { class: 'start-note' }, lostSession
        ? L('Once this browser is signed in again, this page comes back by itself.', '이 브라우저가 다시 로그인되면 이 화면도 저절로 돌아옵니다.')
        : L('Once this browser is signed in, this page comes back by itself.', '이 브라우저가 로그인되면 이 화면도 저절로 돌아옵니다.'))));
}

function View(route, every) {
  if (VIEWS.includes(route.view)) {
    // No project at all, archived ones included: the first-run screen.
    if (every.data && every.data.length === 0) return FirstRunView();
    if (route.view === 'now') return NowView(route);
    if (route.view === 'records') return RecordsView(route);
    return GraphView(route);
  }
  if (route.view === 'settings') return SettingsView(route);
  if (route.view === 'insights') return InsightsView(route);
  return h('div', { class: 'placeholder', key: 'home' });
}

function Page() {
  if (signedOut) return SignedOut();
  const route = currentRoute();
  const every = query('/api/projects?archived=1');
  const now = query('/api/now');

  // The project on screen is being deleted from here: nothing of it is asked for any more.
  const leaving = VIEWS.includes(route.view) && isLeaving('project', route.project);
  // A project that was deleted, here or by an agent: back to all projects.
  // Judged only on a fresh list: right after a project is created the old list does not have it yet.
  if (VIEWS.includes(route.view) && route.project != null && !leaving && isCurrent(every) && !every.data.some((item) => item.project.id === route.project)) {
    if (goneProject !== route.project) {
      goneProject = route.project;
      queueMicrotask(() => {
        toast(L('That project no longer exists.', '그 프로젝트는 이제 없습니다.'), 'info');
        navigate({ view: 'now', project: null, record: null }, { replace: true });
      });
    }
  }
  // Exactly one project: the home the app picks is that project rather than the list of one.
  if (pickedHome && route.view === 'now' && route.project == null && now.data) {
    pickedHome = false;
    if (now.data.projects.length === 1) {
      const only = now.data.projects[0].project.id;
      queueMicrotask(() => navigate({ view: 'now', project: only, record: null }, { replace: true }));
    }
  }

  // The number in the tab is what is in progress now: work whose session ended does not count.
  const doing = claimedWork(now.data).live.length;
  const place = route.view === 'settings' ? L('Settings', '설정')
    : route.view === 'insights' ? L('Insights', '인사이트')
      : route.project == null ? L('All projects', '모든 프로젝트')
        : every.data?.find((item) => item.project.id === route.project)?.project.name ?? '';
  const title = `${doing > 0 ? `(${doing}) ` : ''}Troy${place ? `: ${place}` : ''}`;
  if (document.title !== title) document.title = title;

  const inspector = leaving ? null : Inspector(route);
  return h('div', { class: cx('app', live.status === 'offline' && 'is-offline') },
    Sidebar(route),
    h('div', { class: 'main' },
      Topbar(route),
      LiveStrip(route),
      live.status === 'offline' && h('div', { class: 'offline-bar', role: 'alert' },
        icon('warning', { size: 14 }),
        h('span', null, L('Troy is not answering, so what you see may be out of date. Run "troy ui" to start it again.',
          'Troy가 응답하지 않아 화면이 최신이 아닐 수 있습니다. "troy ui"를 실행해 다시 시작하세요.'))),
      h('div', { class: cx('workspace', inspector && 'has-inspector') },
        h('main', { class: cx('view', `view-${route.view}`), key: `view-${route.view}-${route.project ?? 'all'}`, tabindex: -1 },
          leaving ? h('div', { class: 'placeholder', key: 'leaving' }) : View(route, every)),
        inspector)));
}

function drawPage() {
  beginDraw();
  patch(pageRoot, Page());
  endDraw();
  restoreScroll();
}

// MARK: Scroll on back and forward
//
// Each history entry remembers how far its view was scrolled (in history.state, so nothing
// is stored anywhere else). Going back or forward scrolls the view there again once it is
// tall enough, which may take a draw or two while its data loads. A new address starts at
// the top, as before.

let pendingScroll = null;
let scrollTimer = 0;

pageRoot.addEventListener('scroll', (event) => {
  const node = event.target;
  if (!(node instanceof Element) || !node.classList.contains('view')) return;
  const hash = globalThis.location.hash;
  clearTimeout(scrollTimer);
  scrollTimer = setTimeout(() => {
    // Only for the entry it was measured on: the address may have changed since.
    if (globalThis.location.hash !== hash) return;
    try {
      globalThis.history.replaceState({ ...(globalThis.history.state ?? {}), scroll: Math.round(node.scrollTop) }, '');
    } catch {
      // A browser that refuses: the view simply starts at the top.
    }
  }, 120);
}, true);

window.addEventListener('popstate', (event) => {
  const y = event.state?.scroll;
  pendingScroll = typeof y === 'number' && y > 0 ? { y, until: Date.now() + 2000 } : null;
});

function restoreScroll() {
  if (!pendingScroll) return;
  const node = pageRoot.querySelector('.view');
  if (!node) return;
  const room = node.scrollHeight - node.clientHeight;
  if (room >= pendingScroll.y || Date.now() > pendingScroll.until) {
    node.scrollTop = Math.min(pendingScroll.y, Math.max(0, room));
    pendingScroll = null;
  }
}

// MARK: Keys

function typing(target) {
  if (!(target instanceof Element)) return false;
  return target.closest('input, textarea, select, [contenteditable="true"]') != null;
}

function onKey(event) {
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'k') {
    event.preventDefault();
    if (signedOut) return;
    if (paletteIsOpen()) closePalette();
    else openPalette();
    return;
  }
  if (signedOut || event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) return;
  if (dialogIsOpen() || menuIsOpen() || paletteIsOpen()) return;
  const route = currentRoute();
  if (event.key === 'Escape') {
    if (typing(event.target)) return;
    if (route.record != null) {
      event.preventDefault();
      closeInspector();
    }
    return;
  }
  if (typing(event.target)) return;
  const scoped = VIEWS.includes(route.view);
  const views = { 1: 'now', 2: 'graph', 3: 'records' };
  if (views[event.key] && scoped) {
    event.preventDefault();
    navigate(viewRoute(route, views[event.key]));
  } else if (event.key === '/') {
    event.preventDefault();
    if (route.view !== 'records') navigate(viewRoute(scoped ? route : { view: 'now', project: null, record: null }, 'records'));
    setTimeout(() => focusRecordsSearch(), 60);
  } else if (event.key === 'n') {
    event.preventDefault();
    newRecord({ projectId: scoped ? route.project : null });
  } else if (event.key === 'e') {
    const record = inspectedRecord();
    if (record) {
      event.preventDefault();
      editRecord(record);
    }
  }
}

// MARK: Start

// Before anything reads the address: the secret the sign-in left in its fragment leaves the
// address and is kept in localStorage, for every tab of this browser (session.js). A page of
// a browser that is not signed in shows how to sign in and asks the server for nothing.
if (!startSession()) signedOut = true;
initLanguage();
initTheme();
setDrawing(drawPage, () => drawLayer(layerRoot, pageRoot));
onLanguageChange(() => drawNow());
onThemeChange(() => invalidate());
onDataChange(() => {
  invalidate();
  invalidateLayer();
});
onSignedOut(() => {
  if (signedOut) return;
  signedOut = true;
  lostSession = true;
  disconnectLive();
  invalidate();
});

// Another tab of this browser signed in: a signed-out page comes back by itself, with its
// data, its route and the event stream.
onSignedIn(() => {
  if (!signedOut) return;
  signedOut = false;
  lostSession = false;
  routeChanged(currentRoute());
  refresh();
  connectLive();
});

function routeChanged(route) {
  if (route.view === 'home') {
    // Where the person was last, or all projects.
    const last = parseRoute(remembered('last', ''));
    pickedHome = last.view === 'home';
    navigate(last.view === 'home' ? { view: 'now', project: null, record: null } : last, { replace: true });
    return;
  }
  if (VIEWS.includes(route.view)) {
    remember('last', formatRoute({ view: route.view, project: route.project, record: null }));
    if (route.project != null && goneProject === route.project) goneProject = null;
  }
  invalidate();
  invalidateLayer();
}

startRouter(routeChanged);

if (!signedOut) connectLive();
window.addEventListener('keydown', onKey);
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && !signedOut) refresh();
});
// Ages on screen grow old by themselves; data is checked again now and then in case an event was missed.
setInterval(() => invalidate(), 30_000);
setInterval(() => {
  if (document.visibilityState === 'visible' && !signedOut) refresh();
}, 5 * 60_000);
