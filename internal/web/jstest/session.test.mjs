// The request layer: how a page gets its secret out of the address, keeps it in localStorage
// for every tab of the browser, signs every request in with it (Authorization: Bearer), how a
// 401 signs the page out without destroying a newer sign-in of another tab, and how a sign-in
// in another tab brings a signed-out page back. The server is a stub; no browser is needed.

import test from 'node:test';
import assert from 'node:assert/strict';

/** localStorage as a browser has it: strings by key, shared by every tab of one origin. */
class FakeStorage {
  constructor() { this.items = new Map(); }
  getItem(key) { return this.items.has(key) ? this.items.get(key) : null; }
  setItem(key, value) { this.items.set(key, String(value)); }
  removeItem(key) { this.items.delete(key); }
}

/** Storage that refuses every access, as in a private window or with blocked site data. */
const BROKEN = {
  getItem() { throw new Error('denied'); },
  setItem() { throw new Error('denied'); },
  removeItem() { throw new Error('denied'); },
};

/** A window: an address, its history, a localStorage and its `storage` listeners. */
function fakeWindow(hash, { storage = new FakeStorage(), history = true } = {}) {
  const listeners = [];
  const scope = {
    location: { pathname: '/', search: '', hash },
    localStorage: storage,
    replaced: [],
    addEventListener(type, listener) { if (type === 'storage') listeners.push(listener); },
    removeEventListener(type, listener) { const at = listeners.indexOf(listener); if (at >= 0) listeners.splice(at, 1); },
    /** What a browser does in this window when another tab changes the storage. */
    storageEvent(key, newValue) { for (const listener of [...listeners]) listener({ key, newValue, storageArea: storage }); },
  };
  scope.history = {
    state: { scroll: 0 },
    replaceState(state, _title, address) {
      if (!history) throw new Error('refused');
      scope.replaced.push({ state, address });
      const mark = address.indexOf('#');
      scope.location.hash = mark < 0 ? '' : address.slice(mark);
    },
  };
  return scope;
}

const SECRET = 'a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90';
const NEWER = 'f0e1d2c3b4a5968778695a4b3c2d1e0ff0e1d2c3b4a5968778695a4b3c2d1e0f';

// The app's own window, for api.js, which uses the global scope.
const page = fakeWindow('');
globalThis.localStorage = page.localStorage;
globalThis.addEventListener = page.addEventListener;
globalThis.removeEventListener = page.removeEventListener;

/** Every request the stub server received: path and headers. */
let received = [];
/** What the stub server answers next: a function of the request. */
let answer = () => new Response('{}', { status: 200 });
globalThis.fetch = async (path, init = {}) => {
  received.push({ path, init, headers: { ...init.headers } });
  return answer(path, init);
};

const { adoptSecret, secret, forgetSecret, signInHeaders, onSecretStored } = await import('../assets/js/session.js');
const { api, onSignedOut, onSignedIn, isSignedOut, startSession, attachmentName, ApiError } = await import('../assets/js/api.js');

const unauthorized = () => new Response(JSON.stringify({ error: { kind: 'unauthorized', message: 'This page is not signed in. Run "troy ui" to open Troy again.' } }), { status: 401 });

/** Signs the app's page in with `value`, as the sign-in address does. */
function signIn(value = SECRET) {
  page.location.hash = `#s=${value}`;
  return startSession(page);
}

test.beforeEach(() => {
  page.localStorage.items.clear();
  forgetSecret(SECRET, page);
  forgetSecret(NEWER, page);
  received = [];
  answer = () => new Response('{}', { status: 200 });
  onSignedOut(() => {});
  onSignedIn(() => {});
});

test('the secret moves from the fragment into localStorage and leaves the address', () => {
  const scope = fakeWindow(`#s=${SECRET}`);
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'the address no longer shows it');
  assert.deepEqual(scope.replaced, [{ state: { scroll: 0 }, address: '/' }], 'replaced in place, not pushed: history never keeps it');
  assert.equal(scope.localStorage.getItem('troy.session'), SECRET);
  assert.equal(secret(scope), SECRET);
  assert.deepEqual(signInHeaders(secret(scope)), { Authorization: `Bearer ${SECRET}` });
  assert.deepEqual(signInHeaders(null), {});
});

test('every tab of the browser shares the secret: a reload, a new tab, a copied link', () => {
  const storage = new FakeStorage();
  adoptSecret(fakeWindow(`#s=${SECRET}`, { storage }));
  const other = fakeWindow('#/p/3/now/r/12', { storage });
  assert.equal(adoptSecret(other), SECRET);
  assert.equal(other.location.hash, '#/p/3/now/r/12', 'an ordinary address is left alone');
  assert.deepEqual(other.replaced, []);

  const elsewhere = fakeWindow('#/all/now');
  assert.equal(adoptSecret(elsewhere), null, 'another origin has storage of its own, without the secret');
});

test('a fragment that is not a secret is still taken out of the address, and kept nowhere', () => {
  for (const hash of ['#s=', '#s=short', '#s=has spaces in it at all', `#s=${SECRET}&more`, `#s=${SECRET}"`]) {
    const scope = fakeWindow(hash);
    assert.equal(adoptSecret(scope), null, hash);
    assert.equal(scope.location.hash, '', hash);
    assert.equal(scope.localStorage.getItem('troy.session'), null, hash);
  }
});

test('without working storage the secret is kept in memory for this page, and the address is still cleaned', () => {
  const scope = fakeWindow(`#s=${SECRET}`, { storage: BROKEN, history: false });
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'location.hash is the fallback when replaceState refuses');
  assert.equal(secret(scope), SECRET);
  assert.equal(forgetSecret(SECRET, scope), null);
  assert.equal(secret(scope), null);

  const missing = fakeWindow(`#s=${SECRET}`);
  Object.defineProperty(missing, 'localStorage', { get() { throw new Error('blocked'); } });
  assert.equal(adoptSecret(missing), SECRET, 'a localStorage that cannot even be reached');
  assert.equal(forgetSecret(SECRET, missing), null);
});

test('the secret is read from storage for each request, not kept from the start', async () => {
  signIn(SECRET);
  await api.get('/api/now');
  page.localStorage.setItem('troy.session', NEWER); // another tab signed in
  await api.get('/api/now');
  page.localStorage.removeItem('troy.session'); // another tab was signed out
  await api.get('/api/now');
  assert.deepEqual(received.map((item) => item.headers.Authorization), [`Bearer ${SECRET}`, `Bearer ${NEWER}`, undefined]);
});

test('every request carries the Bearer header, X-Troy, and no cookie', async () => {
  signIn();
  await api.get('/api/now');
  await api.post('/api/projects', { name: 'Shop' });
  await api.patch('/api/records/3', { title: 'x' });
  await api.delete('/api/links/4');
  assert.deepEqual(received.map((item) => [item.init.method, item.path]),
    [['GET', '/api/now'], ['POST', '/api/projects'], ['PATCH', '/api/records/3'], ['DELETE', '/api/links/4']]);
  for (const { init, headers } of received) {
    assert.equal(headers.Authorization, `Bearer ${SECRET}`);
    assert.equal(headers['X-Troy'], '1');
    assert.equal(init.credentials, 'omit', 'cookies are neither sent nor needed');
    assert.equal(init.cache, 'no-store');
  }
});

test('a page without a secret sends no Authorization header', async () => {
  await api.get('/api/meta');
  assert.equal(received[0].headers.Authorization, undefined);
});

test('a 401 for the stored secret removes it and signs the page out, once', async () => {
  assert.equal(signIn(), true);
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  answer = unauthorized;
  await assert.rejects(api.get('/api/now'), (error) => error instanceof ApiError && error.kind === 'unauthorized' && error.status === 401);
  await assert.rejects(api.get('/api/projects'), (error) => error.kind === 'unauthorized');
  assert.equal(received.length, 2, 'no retry: there is no newer secret');
  assert.equal(reasons.length, 1, 'signed out once');
  assert.equal(isSignedOut(), true);
  assert.equal(secret(page), null);
  assert.equal(page.localStorage.getItem('troy.session'), null, 'every tab and a reload show the sign-in page too');
});

test('a 401 for an old secret keeps a newer stored one and retries once with it', async () => {
  signIn(SECRET);
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  answer = (_path, init) => {
    if (init.headers.Authorization === `Bearer ${SECRET}`) {
      // Troy was restarted, and another tab signed in while this request was on its way.
      page.localStorage.setItem('troy.session', NEWER);
      return unauthorized();
    }
    return new Response('{"ok":true}', { status: 200 });
  };
  assert.deepEqual(await api.post('/api/records', { title: 'x' }), { ok: true });
  assert.deepEqual(received.map((item) => [item.init.method, item.headers.Authorization, item.init.body]),
    [['POST', `Bearer ${SECRET}`, '{"title":"x"}'], ['POST', `Bearer ${NEWER}`, '{"title":"x"}']]);
  assert.equal(page.localStorage.getItem('troy.session'), NEWER, 'the newer sign-in is not destroyed');
  assert.equal(reasons.length, 0);
  assert.equal(isSignedOut(), false);
});

test('the retry with a newer secret happens once: a second 401 removes that one and signs out', async () => {
  signIn(SECRET);
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  answer = (_path, init) => {
    if (init.headers.Authorization === `Bearer ${SECRET}`) page.localStorage.setItem('troy.session', NEWER);
    return unauthorized();
  };
  await assert.rejects(api.get('/api/now'), (error) => error.kind === 'unauthorized');
  assert.equal(received.length, 2);
  assert.equal(page.localStorage.getItem('troy.session'), null);
  assert.equal(reasons.length, 1);
});

test('forgetSecret removes only the secret it is given', () => {
  const scope = fakeWindow(`#s=${SECRET}`);
  adoptSecret(scope);
  scope.localStorage.setItem('troy.session', NEWER);
  assert.equal(forgetSecret(SECRET, scope), NEWER);
  assert.equal(scope.localStorage.getItem('troy.session'), NEWER);
  assert.equal(forgetSecret(NEWER, scope), null);
  assert.equal(scope.localStorage.getItem('troy.session'), null);
});

test('a sign-in in another tab brings a signed-out page back', async () => {
  signIn(SECRET);
  let back = 0;
  onSignedIn(() => { back += 1; });
  answer = unauthorized;
  await assert.rejects(api.get('/api/now'));
  assert.equal(isSignedOut(), true);

  // Removed or garbage values and other keys bring nothing back.
  page.storageEvent('troy.session', null);
  page.storageEvent('troy.session', 'short');
  page.storageEvent('troy.lang', 'ko');
  assert.equal(back, 0);

  // Another tab opens a fresh sign-in address: the browser writes the secret and tells this page.
  page.localStorage.setItem('troy.session', NEWER);
  page.storageEvent('troy.session', NEWER);
  assert.equal(back, 1);
  assert.equal(isSignedOut(), false);
  answer = () => new Response('{}', { status: 200 });
  received = [];
  await api.get('/api/now');
  assert.equal(received[0].headers.Authorization, `Bearer ${NEWER}`);

  // A sign-in while the page is signed in changes nothing on screen.
  page.storageEvent('troy.session', SECRET);
  assert.equal(back, 1);
});

test('a page that starts without a secret comes back when another tab signs in', () => {
  page.location.hash = '#/all/now';
  assert.equal(startSession(page), false);
  assert.equal(isSignedOut(), true);
  let back = 0;
  onSignedIn(() => { back += 1; });
  page.localStorage.setItem('troy.session', SECRET);
  page.storageEvent('troy.session', SECRET);
  assert.equal(back, 1);
  assert.equal(isSignedOut(), false);
});

test('onSecretStored ignores another storage area and can stop listening', () => {
  const scope = fakeWindow('');
  const seen = [];
  let handler = null;
  const add = scope.addEventListener;
  scope.addEventListener = (type, listener) => { handler = listener; add(type, listener); };
  const stop = onSecretStored((value) => seen.push(value), scope);
  handler({ key: 'troy.session', newValue: NEWER, storageArea: new FakeStorage() }); // sessionStorage, say
  scope.storageEvent('troy.session', SECRET);
  stop();
  scope.storageEvent('troy.session', NEWER);
  assert.deepEqual(seen, [SECRET]);
});

test('a server that does not answer is a network error; other failures keep their kind', async () => {
  answer = () => { throw new TypeError('Failed to fetch'); };
  await assert.rejects(api.get('/api/now'), (error) => error.kind === 'network' && /troy ui/.test(error.message));
  answer = () => new Response(JSON.stringify({ error: { kind: 'conflict', message: 'Changed meanwhile.' } }), { status: 409 });
  await assert.rejects(api.post('/api/records', {}), (error) => error.kind === 'conflict' && error.message === 'Changed meanwhile.');
  answer = () => new Response('not json', { status: 500 });
  await assert.rejects(api.get('/api/now'), (error) => error.kind === 'database' && error.status === 500);
});

test('a download is fetched with the header and keeps the name the server sends', async () => {
  signIn();
  answer = () => new Response('backup bytes', {
    status: 200,
    headers: { 'Content-Type': 'application/octet-stream', 'Content-Disposition': 'attachment; filename="Troy 2026-09-01.db"; filename*=UTF-8\'\'Troy%202026-09-01.db' },
  });
  const file = await api.file('/api/backup');
  assert.equal(received[0].headers.Authorization, `Bearer ${SECRET}`);
  assert.equal(file.name, 'Troy 2026-09-01.db');
  assert.equal(await file.blob.text(), 'backup bytes');

  answer = () => new Response('# Shop', { status: 200, headers: { 'Content-Disposition': `attachment; filename="___.md"; filename*=UTF-8''${encodeURIComponent('망고.md')}` } });
  assert.equal((await api.file('/api/projects/1/export')).name, '망고.md');
  assert.equal(attachmentName('attachment; filename="a \\"b\\".md"'), 'a "b".md');
  assert.equal(attachmentName(null), '');
});

test('the event stream is opened with the header and asks for text/event-stream', async () => {
  signIn();
  const controller = new AbortController();
  await api.stream('/api/events', { signal: controller.signal });
  assert.equal(received[0].headers.Authorization, `Bearer ${SECRET}`);
  assert.equal(received[0].headers.Accept, 'text/event-stream');
  assert.equal(received[0].init.signal, controller.signal);
});
