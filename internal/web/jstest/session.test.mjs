// The request layer: how a page gets its secret out of the address, keeps it in localStorage
// for every tab of the browser once the server has accepted it, signs every request in with
// it (Authorization: Bearer), how a 401 signs the page out without destroying the sign-in of
// another tab, and how a sign-in in another tab brings a signed-out page back. The server is
// a stub; no browser is needed.

import test from 'node:test';
import assert from 'node:assert/strict';

/** localStorage as a browser has it: strings by key, shared by every tab of one origin. */
class FakeStorage {
  constructor() { this.items = new Map(); }
  getItem(key) { return this.items.has(key) ? this.items.get(key) : null; }
  setItem(key, value) { this.items.set(key, String(value)); }
  removeItem(key) { this.items.delete(key); }
}

/** Storage that refuses every access, as when site data is blocked or switched off. */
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
/** Well formed, and no server ever issued it: what anyone can put behind #s= in a link. */
const MADE_UP = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA';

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

const { adoptSecret, secret, confirmSecret, forgetSecret, signInHeaders, onSecretStored } = await import('../assets/js/session.js');
const { api, onSignedOut, onSignedIn, isSignedOut, startSession, attachmentName, ApiError } = await import('../assets/js/api.js');

const unauthorized = () => new Response(JSON.stringify({ error: { kind: 'unauthorized', message: 'This page is not signed in. Run "troy ui" to open Troy again.' } }), { status: 401 });

/** Opens the app's page at the sign-in address: the secret is the page's own, not proven yet. */
function signIn(value = SECRET) {
  page.location.hash = `#s=${value}`;
  return startSession(page);
}

/** Signs the app's page in and lets the server accept one request, so the secret is stored. */
async function signedIn(value = SECRET) {
  signIn(value);
  await api.get('/api/meta');
  assert.equal(page.localStorage.getItem('troy.session'), value);
  received = [];
}

test.beforeEach(() => {
  page.localStorage.items.clear();
  for (const value of [SECRET, NEWER, MADE_UP]) forgetSecret(value, page);
  received = [];
  answer = () => new Response('{}', { status: 200 });
  onSignedOut(() => {});
  onSignedIn(() => {});
});

test('the secret leaves the address at once and moves into localStorage when the server has accepted it', () => {
  const scope = fakeWindow(`#s=${SECRET}`);
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'the address no longer shows it');
  assert.deepEqual(scope.replaced, [{ state: { scroll: 0 }, address: '/' }], 'replaced in place, not pushed: history never keeps it');
  assert.equal(secret(scope), SECRET, 'the page signs its own requests in with it');
  assert.equal(scope.localStorage.getItem('troy.session'), null, 'not proven yet: the other tabs do not get it');
  assert.deepEqual(signInHeaders(secret(scope)), { Authorization: `Bearer ${SECRET}` });
  assert.deepEqual(signInHeaders(null), {});

  confirmSecret(NEWER, scope);
  assert.equal(scope.localStorage.getItem('troy.session'), null, 'an answer for another secret proves nothing');
  confirmSecret(SECRET, scope);
  assert.equal(scope.localStorage.getItem('troy.session'), SECRET);
  assert.equal(secret(scope), SECRET);
});

test('every tab of the browser shares the secret: a reload, a new tab, a copied link', () => {
  const storage = new FakeStorage();
  const first = fakeWindow(`#s=${SECRET}`, { storage });
  adoptSecret(first);
  confirmSecret(SECRET, first);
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

test('a sign-in address that says where to open puts that route in the address, and only a route', () => {
  const route = '#/p/3/now?r=42';
  const scope = fakeWindow(`#s=${SECRET}&to=${encodeURIComponent(route)}`);
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, route, 'the router reads the route next');
  assert.deepEqual(scope.replaced, [{ state: { scroll: 0 }, address: `/${route}` }]);

  // What Go's url.QueryEscape writes: a space as +, a + as %2B.
  const settings = fakeWindow(`#s=${SECRET}&to=%23%2Fsettings%2Fclients`);
  assert.equal(adoptSecret(settings), SECRET);
  assert.equal(settings.location.hash, '#/settings/clients');

  for (const to of ['javascript%3Aalert(1)', '%23%2F%3Cb%3E', 'https%3A%2F%2Fexample.com%2F', '%23%2Fp%2F3%20x', '%E0%A4%A', '%23%2F' + 'a'.repeat(300)]) {
    const scope = fakeWindow(`#s=${SECRET}&to=${to}`);
    assert.equal(adoptSecret(scope), null, to);
    assert.equal(scope.location.hash, '', `${to}: neither the secret nor the route stays`);
  }
  for (const rest of ['&go=%23%2Fsettings', '&to=%23%2Fsettings&more', '&']) {
    const scope = fakeWindow(`#s=${SECRET}${rest}`);
    assert.equal(adoptSecret(scope), null, rest);
    assert.equal(scope.location.hash, '', rest);
  }

  const refused = fakeWindow(`#s=${SECRET}&to=${encodeURIComponent(route)}`, { history: false });
  assert.equal(adoptSecret(refused), SECRET);
  assert.equal(refused.location.hash, route, 'location.hash is the fallback when replaceState refuses');
});

test('without working storage the secret is kept in memory for this page, and the address is still cleaned', () => {
  const scope = fakeWindow(`#s=${SECRET}`, { storage: BROKEN, history: false });
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'location.hash is the fallback when replaceState refuses');
  assert.equal(secret(scope), SECRET);
  confirmSecret(SECRET, scope);
  assert.equal(secret(scope), SECRET, 'proven, and storage refused it: memory keeps it');
  assert.equal(forgetSecret(SECRET, scope), null);
  assert.equal(secret(scope), null);

  const missing = fakeWindow(`#s=${SECRET}`);
  Object.defineProperty(missing, 'localStorage', { get() { throw new Error('blocked'); } });
  assert.equal(adoptSecret(missing), SECRET, 'a localStorage that cannot even be reached');
  confirmSecret(SECRET, missing);
  assert.equal(secret(missing), SECRET);
  assert.equal(forgetSecret(SECRET, missing), null);

  // What one page holds in memory is its own: another window knows nothing of it.
  const one = fakeWindow(`#s=${SECRET}`, { storage: BROKEN });
  adoptSecret(one);
  assert.equal(secret(fakeWindow('', { storage: BROKEN })), null);
});

test('a made-up secret in an address does not replace the one the other tabs are signed in with', async () => {
  // In storage terms: the page that opened the made-up address uses it alone.
  const storage = new FakeStorage();
  const good = fakeWindow(`#s=${SECRET}`, { storage });
  adoptSecret(good);
  confirmSecret(SECRET, good);
  const lured = fakeWindow(`#s=${MADE_UP}`, { storage });
  assert.equal(adoptSecret(lured), MADE_UP);
  assert.equal(storage.getItem('troy.session'), SECRET, 'the other tabs still read the good secret');
  assert.equal(secret(good), SECRET);
  assert.equal(forgetSecret(MADE_UP, lured), SECRET, 'refused: the page falls back on the stored one');
  assert.equal(storage.getItem('troy.session'), SECRET);

  // In the app: the page that was sent to the made-up address asks again with the stored secret.
  await signedIn(SECRET);
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  signIn(MADE_UP);
  answer = (_path, init) => (init.headers.Authorization === `Bearer ${SECRET}` ? new Response('{"ok":true}', { status: 200 }) : unauthorized());
  assert.deepEqual(await api.get('/api/now'), { ok: true });
  assert.deepEqual(received.map((item) => item.headers.Authorization), [`Bearer ${MADE_UP}`, `Bearer ${SECRET}`]);
  assert.equal(page.localStorage.getItem('troy.session'), SECRET);
  assert.equal(reasons.length, 0);
  assert.equal(isSignedOut(), false);
});

test('a made-up secret in a browser that is not signed in is simply refused', async () => {
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  assert.equal(signIn(MADE_UP), true, 'it looks like a sign-in until the server answers');
  answer = unauthorized;
  await assert.rejects(api.get('/api/now'), (error) => error.kind === 'unauthorized');
  assert.equal(received.length, 1);
  assert.equal(reasons.length, 1);
  assert.equal(secret(page), null);
  assert.equal(page.localStorage.getItem('troy.session'), null);
});

test('only an answer that is not an error proves a secret', async () => {
  signIn(SECRET);
  answer = () => new Response(JSON.stringify({ error: { kind: 'notFound', message: 'No record #9.' } }), { status: 404 });
  await assert.rejects(api.get('/api/records/9'), (error) => error.kind === 'notFound');
  assert.equal(page.localStorage.getItem('troy.session'), null, 'an error says nothing certain about the secret');
  answer = () => new Response('{}', { status: 200 });
  await api.get('/api/now');
  assert.equal(page.localStorage.getItem('troy.session'), SECRET);
  assert.deepEqual(received.map((item) => item.headers.Authorization), [`Bearer ${SECRET}`, `Bearer ${SECRET}`]);
});

test('a proven secret is read from storage for each request, not kept from the start', async () => {
  signIn(SECRET);
  await api.get('/api/now');
  assert.equal(page.localStorage.getItem('troy.session'), SECRET, 'the first answer stored it');
  page.localStorage.setItem('troy.session', NEWER); // another tab signed in
  await api.get('/api/now');
  page.localStorage.removeItem('troy.session'); // another tab was signed out
  await api.get('/api/now');
  assert.deepEqual(received.map((item) => item.headers.Authorization), [`Bearer ${SECRET}`, `Bearer ${NEWER}`, undefined]);
});

test('every request carries the Bearer header, X-Troy, and no cookie', async () => {
  await signedIn();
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
  await signedIn();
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
  await signedIn(SECRET);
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
  await signedIn(SECRET);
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
  confirmSecret(SECRET, scope);
  scope.localStorage.setItem('troy.session', NEWER);
  assert.equal(forgetSecret(SECRET, scope), NEWER);
  assert.equal(scope.localStorage.getItem('troy.session'), NEWER);
  assert.equal(forgetSecret(NEWER, scope), null);
  assert.equal(scope.localStorage.getItem('troy.session'), null);
});

test('a sign-in in another tab brings a signed-out page back', async () => {
  await signedIn(SECRET);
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
