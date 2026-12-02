// The browser's own secret, which signs this tab in to the server.
//
// The address `troy ui` opens carries a sign-in code that works once. The server trades it
// for a secret of this browser's own and sends the page on to /#s=<secret>: a fragment is
// never sent to any server. Before anything reads the address, `adoptSecret` moves the
// secret into sessionStorage and takes it out of the address, so it is neither kept in
// history nor shown. sessionStorage belongs to this tab: a reload keeps the secret, a new
// tab or window has none and needs a fresh sign-in address (run `troy ui` again).
//
// Every request sends the secret as `Authorization: Bearer <secret>` (api.js). It is never
// a cookie, because a browser sends the cookies of 127.0.0.1 to every server there, whatever
// its port.

const KEY = 'troy.session';
const SHAPE = /^[A-Za-z0-9_-]{16,200}$/;

/** The secret in memory: what sessionStorage holds, or the only copy when it refuses to work. */
let current = null;

function storage(scope) {
  try {
    return scope.sessionStorage ?? null;
  } catch {
    return null;
  }
}

/**
 * Takes a secret out of the address of `scope` (the window), keeps it, and puts the address
 * back without it. Anything else in the fragment after `s=` is dropped with it. Returns the
 * secret this tab now has, or null.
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
      current = given;
      try {
        storage(scope)?.setItem(KEY, given);
      } catch {
        // Kept in memory only: this page works until it is reloaded.
      }
    }
  }
  return secret(scope);
}

/** The secret of this tab, or null when it is not signed in. */
export function secret(scope = globalThis) {
  if (current) return current;
  try {
    const kept = storage(scope)?.getItem(KEY);
    if (kept && SHAPE.test(kept)) current = kept;
  } catch {
    // No storage: no secret.
  }
  return current;
}

/** Forgets the secret: the server no longer knows it (Troy was restarted). */
export function forgetSecret(scope = globalThis) {
  current = null;
  try {
    storage(scope)?.removeItem(KEY);
  } catch {
    // Gone from memory, which is what counts for this page.
  }
}

/** The headers that sign a request in: `Authorization: Bearer <secret>`, or none. */
export function signInHeaders(scope = globalThis) {
  const value = secret(scope);
  return value ? { Authorization: `Bearer ${value}` } : {};
}
