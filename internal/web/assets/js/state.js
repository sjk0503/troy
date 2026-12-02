// What is loaded, and keeping it fresh.
//
// A screen asks for data with `query(path)` while it draws and gets back whatever is known
// at that moment: the data, or nothing yet, or an error. When the server says the database
// changed (the `change` event of /api/events), everything the last drawing used is fetched
// again in the background and the screen is drawn again only if an answer differs. What is
// on screen stays there until the new data has arrived, so nothing flickers, and because
// the page is patched in place, scroll position, selection and half-typed input stay too.

import { api } from './api.js';

/**
 * @typedef {object} Entry
 * @property {string} path
 * @property {any} data          undefined until the first answer
 * @property {Error|null} error  the last failure, cleared by the next success
 * @property {boolean} loading
 * @property {boolean} [heldBack]  a screen waits for this list before asking for what it names
 */

const entries = new Map();
const listeners = new Set();
const liveListeners = new Set();

/** Grows whenever the data may have changed. An entry loaded in an older epoch is refetched. */
let epoch = 0;
let asked = new Set();
let active = new Set();
let clock = 0;

/** The event stream: 'connecting', 'live', 'reconnecting' or 'offline', and the last data version seen. */
export const live = { status: 'connecting', dataVersion: null };

function notify() {
  for (const listener of listeners) listener();
}

function setLive(status) {
  if (live.status === status) return;
  live.status = status;
  for (const listener of liveListeners) listener(status);
  notify();
}

/** Runs `listener` whenever data a screen may show has changed. */
export function onDataChange(listener) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function onLiveChange(listener) {
  liveListeners.add(listener);
  return () => liveListeners.delete(listener);
}

function load(entry) {
  const startedIn = epoch;
  entry.loading = true;
  api.get(entry.path).then((data) => {
    const raw = JSON.stringify(data);
    const changed = raw !== entry.raw || entry.error != null || entry.data === undefined;
    entry.data = data;
    entry.raw = raw;
    entry.error = null;
    if (entry.path === '/api/now' && data && typeof data.dataVersion === 'number') live.dataVersion = data.dataVersion;
    return changed;
  }, (error) => {
    // Something that no longer exists must not keep showing; anything else keeps the last
    // good answer on screen while the failure is reported.
    if (error.kind === 'notFound') {
      entry.data = undefined;
      entry.raw = '';
    }
    entry.error = error;
    return true;
  }).then((changed) => {
    entry.loading = false;
    entry.loadedIn = startedIn;
    // The data moved on while this was in flight: go again, if anyone still looks at it.
    if (entry.loadedIn !== epoch && active.has(entry.path)) load(entry);
    // A screen that waited for this list draws again now, changed or not (see queryFrom).
    const waitedFor = entry.heldBack === true && !entry.loading;
    if (waitedFor) entry.heldBack = false;
    if (changed || waitedFor) notify();
  });
}

/**
 * The entry for a GET path, starting or refreshing its load as needed. Call it while
 * drawing; the entry's `data` is undefined until the first answer.
 * @returns {Entry}
 */
export function query(path) {
  let entry = entries.get(path);
  if (!entry) {
    entry = { path, data: undefined, raw: '', error: null, loading: false, loadedIn: -1, usedAt: 0 };
    entries.set(path, entry);
  }
  entry.usedAt = ++clock;
  asked.add(path);
  if (!entry.loading && entry.loadedIn !== epoch) load(entry);
  return entry;
}

/** True when an entry's data is as new as anything known: not a stale answer awaiting its refresh. */
export function isCurrent(entry) {
  return entry.data !== undefined && !entry.loading && entry.loadedIn === epoch;
}

/**
 * Like `query`, for a path that is only known because the list in `from` (another entry)
 * names it: the overview of each project in the list of projects. While that list waits for
 * its own refresh, what it names may be gone, so nothing is asked for; what is already known
 * is shown, and the screen is drawn again as soon as the list is fresh.
 * @returns {Entry}
 */
export function queryFrom(from, path) {
  if (isCurrent(from)) return query(path);
  from.heldBack = true;
  const known = entries.get(path);
  if (!known) return { path, data: undefined, raw: '', error: null, loading: false, loadedIn: -1, usedAt: 0 };
  known.usedAt = ++clock;
  asked.add(path);
  return known;
}

/** The data of a path if it is already here, without asking for it. */
export function peek(path) {
  return entries.get(path)?.data;
}

/** Call before a screen draws, and `endDraw` after: what it asked for is what stays fresh. */
export function beginDraw() {
  asked = new Set();
}

export function endDraw() {
  active = asked;
  // Forget what has not been looked at for a while.
  if (entries.size > 60) {
    const old = [...entries.values()].filter((entry) => !active.has(entry.path) && !entry.loading).sort((a, b) => a.usedAt - b.usedAt);
    for (const entry of old.slice(0, entries.size - 40)) entries.delete(entry.path);
  }
}

/**
 * The data may have changed. Everything known is now stale; the next drawing asks for what
 * it shows and gets it fetched again. What is no longer on screen is not fetched.
 */
export function refresh() {
  epoch += 1;
  notify();
}

/** Puts a known answer in place at once (the reply to a write), ahead of the refresh. */
export function prime(path, data) {
  const entry = entries.get(path);
  if (!entry) return;
  entry.data = data;
  entry.raw = JSON.stringify(data);
  entry.error = null;
  notify();
}

/** Tries a failed load again. */
export function retry(path) {
  const entry = entries.get(path);
  if (entry && !entry.loading) load(entry);
}

// MARK: The event stream

let source = null;
let retryTimer = null;
let wasDown = false;

function closeSource() {
  if (source) {
    source.close();
    source = null;
  }
}

async function probe() {
  // The stream gives no reason for a failure. Asking a plain question tells a signed-out
  // page (401, handled by the API layer) from a server that is gone.
  try {
    await api.get('/api/meta');
    return true;
  } catch {
    return false;
  }
}

function reconnectLater() {
  if (retryTimer) return;
  retryTimer = setTimeout(async () => {
    retryTimer = null;
    if (await probe()) connectLive();
    else {
      setLive('offline');
      reconnectLater();
    }
  }, 3000);
}

/** Starts listening for changes. Reconnects by itself; `live.status` says how it is going. */
export function connectLive() {
  closeSource();
  if (typeof EventSource === 'undefined') {
    setLive('offline');
    return;
  }
  source = new EventSource('/api/events');
  source.addEventListener('open', () => {
    setLive('live');
    // Changes made while the stream was down were missed.
    if (wasDown) refresh();
    wasDown = false;
  });
  source.addEventListener('change', (event) => {
    let version = null;
    try {
      version = JSON.parse(event.data).dataVersion;
    } catch {
      version = null;
    }
    if (version != null && version === live.dataVersion) return;
    live.dataVersion = version;
    refresh();
  });
  source.addEventListener('error', () => {
    wasDown = true;
    if (source && source.readyState === EventSource.CLOSED) {
      closeSource();
      setLive('reconnecting');
      reconnectLater();
    } else {
      setLive('reconnecting');
      // The browser retries by itself; find out meanwhile whether the page was signed out.
      probe().then((answering) => {
        if (!answering && live.status === 'reconnecting') setLive('offline');
      });
    }
  });
}

/** Stops listening, for a page that has been signed out. */
export function disconnectLive() {
  closeSource();
  if (retryTimer) clearTimeout(retryTimer);
  retryTimer = null;
}
