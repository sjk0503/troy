// The Graph view: a host for the graph module (js/graph/, built by its own engineer).
// The host fetches the snapshot, keeps mode, focus and selection in the address, opens the
// inspector on select and remembers the module's preferences. The module owns everything
// inside its container and never fetches anything itself.

import { h } from './dom.js';
import { L, language } from './i18n.js';
import { url } from './api.js';
import { formatAge } from './format.js';
import { query, retry } from './state.js';
import { invalidate } from './render.js';
import { currentRoute, navigate, withRoute } from './router.js';
import { rememberJSON, rememberedJSON } from './storage.js';
import { effectiveTheme } from './theme.js';
import { emptyState, loadError, skeleton } from './components.js';
import { projectName } from './shell.js';

/** 'idle', 'loading', 'ready' or 'failed'. */
let moduleState = 'idle';
let moduleError = null;
let createGraph = null;

/** What the next mount or update should show. */
let wanted = null;

function loadModule() {
  if (moduleState !== 'idle') return;
  moduleState = 'loading';
  import('./graph/index.js').then((module) => {
    if (typeof module.createGraph !== 'function') throw new Error('js/graph/index.js does not export createGraph.');
    createGraph = module.createGraph;
    moduleState = 'ready';
    invalidate();
  }, (error) => {
    moduleError = error;
    moduleState = 'failed';
    invalidate();
  });
}

function setGraphRoute(changes, replace = false) {
  const route = currentRoute();
  if (route.view !== 'graph') return;
  navigate(withRoute(route, changes), { replace });
}

function options() {
  return {
    records: wanted.records,
    links: wanted.links,
    truncated: wanted.truncated,
    mode: wanted.mode,
    focusId: wanted.focusId,
    selectedId: wanted.selectedId,
    prefs: rememberedJSON('graph.prefs', {}) ?? {},
    L,
    formatAge: (millis) => formatAge(millis),
    projectName,
    // A single click selects: the inspector opens beside the graph.
    onSelect: (id) => setGraphRoute({ record: id ?? null }),
    onOpen: (id) => setGraphRoute({ record: id }),
    onFocus: (id) => setGraphRoute({ mode: 'focus', focus: id, record: id }),
    onModeChange: (mode) => {
      const route = currentRoute();
      setGraphRoute({ mode, focus: mode === 'focus' ? (route.focus ?? route.record ?? null) : null });
    },
    onPrefsChange: (prefs) => rememberJSON('graph.prefs', prefs),
  };
}

// The controller lives on its host element, so that when one graph leaves and another enters
// in the same draw (another project whose snapshot is already known), each hook finds its own.

function mount(node) {
  try {
    node._graph = { controller: createGraph(node, options()), told: { ...wanted } };
  } catch (error) {
    moduleError = error;
    moduleState = 'failed';
    invalidate();
  }
}

function update(node) {
  const graph = node._graph;
  if (!graph) return;
  const told = graph.told;
  const changes = {};
  if (wanted.raw !== told.raw) {
    changes.records = wanted.records;
    changes.links = wanted.links;
    changes.truncated = wanted.truncated;
  }
  for (const field of ['mode', 'focusId', 'selectedId']) {
    if (wanted[field] !== told[field]) changes[field] = wanted[field];
  }
  // Another language: every label the module drew came from the old one.
  if (wanted.language !== told.language) {
    changes.L = L;
    changes.formatAge = (millis) => formatAge(millis);
  }
  // Another theme: nothing to tell, but the module reads its colours again on an update.
  if (Object.keys(changes).length > 0 || wanted.theme !== told.theme) {
    try {
      graph.controller.update(changes);
    } catch (error) {
      console.error(error);
    }
  }
  graph.told = { ...wanted };
}

function unmount(node) {
  const graph = node._graph;
  node._graph = null;
  try {
    graph?.controller.destroy();
  } catch (error) {
    console.error(error);
  }
}

export function GraphView(route) {
  loadModule();
  const entry = query(url('/api/graph', { project: route.project }));
  const key = `graph-${route.project ?? 'all'}`;
  if (moduleState === 'failed') {
    return h('div', { class: 'graph-view', key },
      emptyState({
        icon: 'graph',
        title: L('The graph is not available', '그래프를 사용할 수 없습니다'),
        message: L('The graph module did not load. Everything else works; the records and their links are in the Records view and the inspector.',
          '그래프 모듈을 불러오지 못했습니다. 다른 기능은 그대로 쓸 수 있고, 기록과 연결은 기록 화면과 인스펙터에서 볼 수 있습니다.'),
        actions: h('code', { class: 'graph-error' }, String(moduleError?.message ?? moduleError ?? '')),
      }));
  }
  if (entry.data === undefined) {
    return h('div', { class: 'graph-view', key }, entry.error ? loadError(entry.error, () => retry(entry.path)) : skeleton(6));
  }
  if (moduleState !== 'ready') return h('div', { class: 'graph-view', key }, skeleton(6));

  wanted = {
    raw: entry.raw,
    records: entry.data.records,
    links: entry.data.links,
    truncated: entry.data.truncated,
    mode: route.mode === 'focus' && (route.focus ?? route.record) != null ? 'focus' : 'flow',
    focusId: route.mode === 'focus' ? (route.focus ?? route.record ?? null) : null,
    selectedId: route.record ?? null,
    language: language(),
    theme: effectiveTheme(),
  };
  return h('div', { class: 'graph-view', key },
    h('div', { class: 'graph-host', key: 'graph-host', opaque: true, mounted: mount, updated: update, unmounted: unmount }));
}
