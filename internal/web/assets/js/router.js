// Hash routes. Every place in the app has an address, so back and forward work and a record
// can be linked:
//
//   #/all/now                       every project: what is going on
//   #/p/3/now?r=42                  project 3, record 42 open in the inspector
//   #/p/3/graph?mode=focus&focus=42 the graph around record 42
//   #/p/3/records?q=sync&kind=task,decision&status=doing,ready&tag=ui&sup=1&sort=created
//   #/settings/clients              settings, scrolled to a section
//   #/insights?days=30              what Troy costs and whether it is used, over 7, 30 or 90 days
//
// parseRoute and formatRoute are pure; the rest talks to the browser.

export const VIEWS = ['now', 'graph', 'records'];
export const KINDS = ['task', 'decision', 'note', 'result', 'prompt'];
/**
 * What a record's state looks like in lists: the four statuses, with open tasks told apart,
 * and work whose session has ended told apart from work in progress now.
 */
export const STATES = ['doing', 'ended', 'ready', 'blocked', 'open', 'done', 'dropped'];
/** The periods the Insights page offers, in days. */
export const PERIODS = [7, 30, 90];

function positiveInt(text) {
  if (text == null || !/^[0-9]{1,15}$/.test(String(text))) return null;
  const value = Number(text);
  return value > 0 ? value : null;
}

function chosen(text, allowed) {
  if (!text) return [];
  const seen = new Set(String(text).split(',').map((item) => item.trim()));
  return allowed.filter((item) => seen.has(item));
}

function decode(part) {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
}

/**
 * @typedef {object} Route
 * @property {'home'|'now'|'graph'|'records'|'settings'|'insights'} view
 * @property {number|null} project     null means every project
 * @property {number|null} record      the record open in the inspector
 * @property {'flow'|'focus'} [mode]   graph only
 * @property {number|null} [focus]     graph only
 * @property {string} [q]              records only, as are the next five
 * @property {string[]} [kinds]
 * @property {string[]} [states]
 * @property {string} [tag]
 * @property {boolean} [superseded]
 * @property {'updated'|'created'} [sort]
 * @property {string|null} [section]   settings only
 * @property {number} [days]           insights only: 7, 30 or 90
 */

/** @returns {Route} */
export function parseRoute(hash) {
  let text = String(hash ?? '');
  if (text.startsWith('#')) text = text.slice(1);
  const mark = text.indexOf('?');
  const path = mark < 0 ? text : text.slice(0, mark);
  const query = new URLSearchParams(mark < 0 ? '' : text.slice(mark + 1));
  const parts = path.split('/').filter(Boolean).map(decode);
  const home = { view: 'home', project: null, record: null };
  if (parts.length === 0) return home;

  if (parts[0] === 'settings') {
    const section = parts[1] && /^[a-z-]{1,24}$/.test(parts[1]) ? parts[1] : null;
    return { view: 'settings', project: null, record: null, section };
  }
  if (parts[0] === 'insights') {
    const days = Number(query.get('days'));
    return { view: 'insights', project: null, record: null, days: PERIODS.includes(days) ? days : PERIODS[0] };
  }

  let project = null;
  let rest;
  if (parts[0] === 'all') {
    rest = parts.slice(1);
  } else if (parts[0] === 'p' && positiveInt(parts[1])) {
    project = positiveInt(parts[1]);
    rest = parts.slice(2);
  } else {
    return home;
  }
  const view = VIEWS.includes(rest[0]) ? rest[0] : 'now';
  const route = { view, project, record: positiveInt(query.get('r')) };
  if (view === 'graph') {
    route.mode = query.get('mode') === 'focus' ? 'focus' : 'flow';
    route.focus = positiveInt(query.get('focus'));
  }
  if (view === 'records') {
    route.q = (query.get('q') ?? '').slice(0, 300);
    route.kinds = chosen(query.get('kind'), KINDS);
    route.states = chosen(query.get('status'), STATES);
    route.tag = (query.get('tag') ?? '').slice(0, 60);
    route.superseded = query.get('sup') === '1';
    route.sort = query.get('sort') === 'created' ? 'created' : 'updated';
  }
  return route;
}

/** The address of a route. Defaults are left out, so equal places have equal addresses. */
export function formatRoute(route) {
  if (!route || route.view === 'home') return '#/';
  if (route.view === 'settings') return route.section ? `#/settings/${route.section}` : '#/settings';
  if (route.view === 'insights') return route.days && route.days !== PERIODS[0] && PERIODS.includes(route.days) ? `#/insights?days=${route.days}` : '#/insights';
  const scope = route.project ? `p/${route.project}` : 'all';
  const query = new URLSearchParams();
  if (route.view === 'graph') {
    if (route.mode === 'focus') query.set('mode', 'focus');
    if (route.focus) query.set('focus', String(route.focus));
  }
  if (route.view === 'records') {
    if (route.q) query.set('q', route.q);
    if (route.kinds?.length) query.set('kind', KINDS.filter((kind) => route.kinds.includes(kind)).join(','));
    if (route.states?.length) query.set('status', STATES.filter((state) => route.states.includes(state)).join(','));
    if (route.tag) query.set('tag', route.tag);
    if (route.superseded) query.set('sup', '1');
    if (route.sort === 'created') query.set('sort', 'created');
  }
  if (route.record) query.set('r', String(route.record));
  // Commas read better unescaped, and a hash may hold them.
  const text = query.toString().replace(/%2C/g, ',');
  return `#/${scope}/${route.view}${text ? '?' + text : ''}`;
}

/** True when two routes are the same place. */
export function sameRoute(a, b) {
  return formatRoute(a) === formatRoute(b);
}

/** The same scope and view with other details: `withRoute(route, { record: 42 })`. */
export function withRoute(route, changes) {
  return { ...route, ...changes };
}

/** A route in the same scope (or another project) showing another view. */
export function viewRoute(route, view, project = route?.project ?? null) {
  const next = { view, project, record: null };
  // The open record stays open across views of its own scope.
  if (route && VIEWS.includes(route.view) && route.project === project) next.record = route.record ?? null;
  if (view === 'graph') {
    next.mode = 'flow';
    next.focus = null;
  }
  return parseRoute(formatRoute(next));
}

// MARK: Browser

let current = { view: 'home', project: null, record: null };
let onChange = () => {};

/** The route the address bar shows now. */
export function currentRoute() {
  return current;
}

/** Starts listening. `listener(route, previous)` runs for every change, and once now. */
export function startRouter(listener) {
  onChange = listener;
  globalThis.addEventListener('hashchange', read);
  read();
}

function read() {
  const previous = current;
  current = parseRoute(globalThis.location.hash);
  onChange(current, previous);
}

/**
 * Goes to a route. With `replace` the current history entry is rewritten instead of adding
 * one: for typing in a filter, or moving a selection with the arrow keys.
 */
export function navigate(route, { replace = false } = {}) {
  const hash = typeof route === 'string' ? route : formatRoute(route);
  if (hash === globalThis.location.hash) {
    // Same address: still tell the listener, so a canonical form is applied.
    read();
    return;
  }
  // pushState does not fire hashchange, so the route is read here and is current at once.
  if (replace) globalThis.history.replaceState(null, '', hash);
  else globalThis.history.pushState(null, '', hash);
  read();
}
