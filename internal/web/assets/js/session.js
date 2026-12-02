// The browser's own secret, which signs this browser in to the server.
//
// The address `troy ui` opens carries a sign-in code that works once. The server trades it
// for a secret of this browser's own and sends the page on to /#s=<secret>: a fragment is
// never sent to any server. Before anything reads the address, `adoptSecret` takes the
// secret out of the address, so it is neither kept in history nor shown, and keeps it in
// localStorage. localStorage belongs to the origin, port included: every tab and window of
// this browser at this server's address is signed in with it (a link opened in a new tab, a
// copied link, a bookmark), and pages of any other port or site cannot read it. The server
// keeps its secrets in memory only, so a secret left behind by an earlier run is harmless:
// the first request made with it is answered 401.
//
// No page keeps a private copy that could go stale: the secret is read from storage for each
// request. Only when storage does not work (a private window, blocked site data) is the
// secret kept in memory, for this page alone.
//
// Every request sends the secret as `Authorization: Bearer <secret>` (api.js). It is never
// a cookie, because a browser sends the cookies of 127.0.0.1 to every server there, whatever
// its port.

const KEY = 'troy.session';
const SHAPE = /^[A-Za-z0-9_-]{16,200}$/;

/** The secret of this page when storage would not keep it; null whenever storage works. */
let fallback = null;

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
 * Takes a secret out of the address of `scope` (the window), keeps it, and puts the address
 * back without it. Anything else in the fragment after `s=` is dropped with it. Returns the
 * secret this page now signs in with, or null.
 */
export function adoptSecret(scope = globalThis) {
  const location = scope.location;
  const hash = typeof location?.hash === 'string' ? location.hash : '';
  if (hash.startsWith('#s=')) {
    const given = hash.slice(3);
    // Out of the address first, whatever happens next: the secret must not stay in history.
    try {
      scope.history.replaceState(scope.history.state ?? null, '', `${location.pathname}${location.search}`);
    } catch {
      try {
        location.hash = '';
      } catch {
        // Nothing more can be done about the address.
      }
    }
    if (SHAPE.test(given)) {
      let kept = false;
      try {
        const area = storage(scope);
        if (area) {
          area.setItem(KEY, given);
          kept = area.getItem(KEY) === given;
        }
      } catch {
        kept = false;
      }
      // Kept in memory only when storage refused it: this page works until it is reloaded.
      fallback = kept ? null : given;
    }
  }
  return secret(scope);
}

/**
 * The secret this browser is signed in with, read from storage now, or null when it is not
 * signed in. The copy in memory counts only when storage holds none (it refused to keep it).
 */
export function secret(scope = globalThis) {
  const now = stored(scope);
  if (now.usable && now.value) return now.value;
  return fallback;
}

/**
 * The server answered 401 to a request made with `used`: forget that secret. Storage loses
 * it only if it still holds that very secret, so a newer sign-in made in another tab
 * meanwhile is kept. Returns the secret now in effect (that newer one), or null.
 */
export function forgetSecret(used, scope = globalThis) {
  if (used != null && fallback === used) fallback = null;
  if (used != null) {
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
