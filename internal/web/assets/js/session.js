// The browser's own secret, which signs this browser in to the server.
//
// The address `troy ui` opens carries a sign-in code that works once. The server trades it
// for a secret of this browser's own and sends the page on to /#s=<secret>: a fragment is
// never sent to any server. Before anything reads the address, `adoptSecret` takes the
// secret out of the address, so it is neither kept in history nor shown. An address that
// says where the app opens (the menu of `troy app` opens a record so) comes back as
// /#s=<secret>&to=<route>, and the route is what the address then shows.
//
// The page that took it uses it for its own requests. Once the server has accepted one of
// them, `confirmSecret` keeps the secret in localStorage. localStorage belongs to the origin,
// port included: every tab and window of this browser at this server's address is signed in
// with it (a link opened in a new tab, a copied link), and pages of any other port or site
// cannot read it. Anyone can write a link that ends in #s= and something made up, so a secret
// that no answer has proven never reaches the storage the other tabs sign in with.
//
// That lasts as long as the server runs. The next run has a free port of its own unless
// --port names one, and secrets of its own in any case: the server keeps them in memory
// only, so a secret left behind by an earlier run is harmless, and the first request made
// with it is answered 401.
//
// A proven secret is read from storage for each request, so no page holds a copy that could
// go stale. Only when storage does not work (site data is blocked or switched off) is it
// kept in memory, for this page alone. A private window has storage of its own and signs in
// on its own.
//
// Every request sends the secret as `Authorization: Bearer <secret>` (api.js). It is never
// a cookie, because a browser sends the cookies of 127.0.0.1 to every server there, whatever
// its port.

const KEY = 'troy.session';
const SHAPE = /^[A-Za-z0-9_-]{16,200}$/;

/**
 * What one page (a window) holds in memory:
 * - `pending`: a secret taken from the address that no answer has proven yet.
 * - `fallback`: a proven secret that storage would not keep; null whenever storage works.
 */
const pages = new WeakMap();

function own(scope) {
  let page = pages.get(scope);
  if (!page) {
    page = { pending: null, fallback: null };
    pages.set(scope, page);
  }
  return page;
}

function storage(scope) {
  try {
    return scope.localStorage ?? null;
  } catch {
    return null;
  }
}

/** What storage holds: `{ usable: true, value }` (value null when none), or `{ usable: false }`. */
function stored(scope) {
  try {
    const area = storage(scope);
    if (!area) return { usable: false };
    const value = area.getItem(KEY);
    return { usable: true, value: typeof value === 'string' && SHAPE.test(value) ? value : null };
  } catch {
    return { usable: false };
  }
}

/**
 * Where the app may open after a sign-in: a route of router.js, as the server checks it too
 * (validRoute in server.go).
 */
const ROUTE = /^#\/[A-Za-z0-9/?=&,._+%-]{0,298}$/;

/**
 * Splits what follows `#s=` in a sign-in address: the secret, and the route the server
 * passed on (`&to=<route, escaped>`) when the address said where the app opens. Anything else
 * is not what the server sends, and gives nothing.
 */
function parseSignIn(text) {
  const cut = text.indexOf('&');
  const given = cut < 0 ? text : text.slice(0, cut);
  if (!SHAPE.test(given)) return null;
  if (cut < 0) return { given, route: '' };
  const rest = text.slice(cut + 1);
  if (!rest.startsWith('to=') || rest.includes('&', 3)) return null;
  let route;
  try {
    route = decodeURIComponent(rest.slice(3).replaceAll('+', ' '));
  } catch {
    return null;
  }
  return ROUTE.test(route) ? { given, route } : null;
}

/**
 * Takes a secret out of the address of `scope` (the window) and puts the address back
 * without it, at the route that came with it (`#s=<secret>&to=<route>`) or at the start.
 * Anything else in the fragment after `s=` is dropped with it. The secret is this page's own
 * until an answer proves it (confirmSecret); storage is not touched here.
 * Returns the secret this page now signs in with, or null.
 */
export function adoptSecret(scope = globalThis) {
  const location = scope.location;
  const hash = typeof location?.hash === 'string' ? location.hash : '';
  if (hash.startsWith('#s=')) {
    const found = parseSignIn(hash.slice(3));
    const route = found?.route ?? '';
    // Out of the address first, whatever happens next: the secret must not stay in history.
    try {
      scope.history.replaceState(scope.history.state ?? null, '', `${location.pathname}${location.search}${route}`);
    } catch {
      try {
        location.hash = route;
      } catch {
        // Nothing more can be done about the address.
      }
    }
    if (found) own(scope).pending = found.given;
  }
  return secret(scope);
}

/**
 * The secret this page signs in with now, or null when it is not signed in: the one it took
 * from the address and has not proven yet, else what storage holds at this moment. The copy
 * in memory counts only when storage holds none (it refused to keep it).
 */
export function secret(scope = globalThis) {
  const page = own(scope);
  if (page.pending) return page.pending;
  const now = stored(scope);
  if (now.usable && now.value) return now.value;
  return page.fallback;
}

/**
 * The server accepted a request made with `used`. If that is the secret this page took from
 * its address, it is proven: storage gets it, and with it every other tab of the browser.
 */
export function confirmSecret(used, scope = globalThis) {
  const page = own(scope);
  if (used == null || used !== page.pending) return;
  page.pending = null;
  let kept = false;
  try {
    const area = storage(scope);
    if (area) {
      area.setItem(KEY, used);
      kept = area.getItem(KEY) === used;
    }
  } catch {
    kept = false;
  }
  // Kept in memory only when storage refused it: this page works until it is reloaded.
  page.fallback = kept ? null : used;
}

/**
 * The server answered 401 to a request made with `used`: forget that secret. One this page
 * took from its address and never proved was in no storage, so the other tabs keep theirs.
 * Storage loses a secret only if it still holds that very one, so a newer sign-in made in
 * another tab meanwhile is kept. Returns the secret now in effect, or null.
 */
export function forgetSecret(used, scope = globalThis) {
  if (used != null) {
    const page = own(scope);
    if (page.pending === used) page.pending = null;
    if (page.fallback === used) page.fallback = null;
    try {
      const area = storage(scope);
      if (area && area.getItem(KEY) === used) area.removeItem(KEY);
    } catch {
      // Storage does not work: there was nothing in it to forget.
    }
  }
  return secret(scope);
}

/** The headers that sign a request in with `value`: `Authorization: Bearer <value>`, or none. */
export function signInHeaders(value) {
  return value ? { Authorization: `Bearer ${value}` } : {};
}

/**
 * Runs `listener(secret)` whenever another page of this browser signs in: a new secret
 * appears in storage. A secret removed from storage needs nothing here; this page finds out
 * with its own next request. Returns a function that stops listening.
 */
export function onSecretStored(listener, scope = globalThis) {
  if (typeof scope.addEventListener !== 'function') return () => {};
  const handle = (event) => {
    if (event.key !== KEY) return;
    if (event.storageArea && event.storageArea !== storage(scope)) return;
    const value = typeof event.newValue === 'string' && SHAPE.test(event.newValue) ? event.newValue : null;
    if (value) listener(value);
  };
  scope.addEventListener('storage', handle);
  return () => scope.removeEventListener?.('storage', handle);
}
