// The request layer: how a tab gets its secret out of the address, keeps it, and signs every
// request in with it (Authorization: Bearer), and how a 401 signs the page out. The server is
// a stub; no browser is needed.

import test from 'node:test';
import assert from 'node:assert/strict';

/** sessionStorage as a browser has it: strings by key, for this tab only. */
class FakeStorage {
  constructor() { this.items = new Map(); }
  getItem(key) { return this.items.has(key) ? this.items.get(key) : null; }
  setItem(key, value) { this.items.set(key, String(value)); }
  removeItem(key) { this.items.delete(key); }
}

/** A window: an address, its history and a sessionStorage. */
function fakeWindow(hash, { storage = new FakeStorage(), history = true } = {}) {
  const scope = {
    location: { pathname: '/', search: '', hash },
    sessionStorage: storage,
    replaced: [],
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

// The app's own window, for api.js.
const page = fakeWindow('');
globalThis.sessionStorage = page.sessionStorage;

/** Every request the stub server received: path and headers. */
let received = [];
/** What the stub server answers next: a function of the request. */
let answer = () => new Response('{}', { status: 200 });
globalThis.fetch = async (path, init = {}) => {
  received.push({ path, init, headers: { ...init.headers } });
  return answer(path, init);
};

const { adoptSecret, secret, forgetSecret, signInHeaders } = await import('../assets/js/session.js');
const { api, onSignedOut, attachmentName, ApiError } = await import('../assets/js/api.js');

test.beforeEach(() => {
  forgetSecret(page);
  received = [];
  answer = () => new Response('{}', { status: 200 });
});

test('the secret moves from the fragment into sessionStorage and leaves the address', () => {
  const scope = fakeWindow(`#s=${SECRET}`);
  scope.location.search = '';
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'the address no longer shows it');
  assert.deepEqual(scope.replaced, [{ state: { scroll: 0 }, address: '/' }], 'replaced in place, not pushed: history never keeps it');
  assert.equal(scope.sessionStorage.getItem('troy.session'), SECRET);
  assert.deepEqual(signInHeaders(scope), { Authorization: `Bearer ${SECRET}` });
  forgetSecret(scope);
});

test('a reload finds the secret in sessionStorage; a new tab has none', () => {
  const storage = new FakeStorage();
  adoptSecret(fakeWindow(`#s=${SECRET}`, { storage }));
  forgetSecret(fakeWindow('')); // the memory of the old page, not its storage
  storage.setItem('troy.session', SECRET);
  const reloaded = fakeWindow('#/p/3/now', { storage });
  assert.equal(adoptSecret(reloaded), SECRET);
  assert.equal(reloaded.location.hash, '#/p/3/now', 'an ordinary address is left alone');
  assert.deepEqual(reloaded.replaced, []);
  forgetSecret(reloaded);

  const newTab = fakeWindow('#/all/now');
  assert.equal(adoptSecret(newTab), null);
  assert.deepEqual(signInHeaders(newTab), {});
});

test('a fragment that is not a secret is still taken out of the address, and kept nowhere', () => {
  for (const hash of ['#s=', '#s=short', '#s=has spaces in it at all', `#s=${SECRET}&more`, `#s=${SECRET}"`]) {
    const scope = fakeWindow(hash);
    assert.equal(adoptSecret(scope), null, hash);
    assert.equal(scope.location.hash, '', hash);
    assert.equal(scope.sessionStorage.getItem('troy.session'), null, hash);
  }
});

test('without working storage the secret is kept in memory, and the address is still cleaned', () => {
  const broken = {
    getItem() { throw new Error('denied'); },
    setItem() { throw new Error('denied'); },
    removeItem() { throw new Error('denied'); },
  };
  const scope = fakeWindow(`#s=${SECRET}`, { storage: broken, history: false });
  assert.equal(adoptSecret(scope), SECRET);
  assert.equal(scope.location.hash, '', 'location.hash is the fallback when replaceState refuses');
  assert.equal(secret(scope), SECRET);
  forgetSecret(scope);
  assert.equal(secret(scope), null);
});

test('every request carries the Bearer header, X-Troy, and no cookie', async () => {
  adoptSecret(Object.assign(page, { location: { pathname: '/', search: '', hash: `#s=${SECRET}` } }));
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

test('a tab without a secret sends no Authorization header', async () => {
  await api.get('/api/meta');
  assert.equal(received[0].headers.Authorization, undefined);
});

test('a 401 forgets the secret and signs the page out, once per answer', async () => {
  adoptSecret(Object.assign(page, { location: { pathname: '/', search: '', hash: `#s=${SECRET}` } }));
  const reasons = [];
  onSignedOut((error) => reasons.push(error));
  answer = () => new Response(JSON.stringify({ error: { kind: 'unauthorized', message: 'This page is not signed in. Run "troy ui" to open Troy again.' } }), { status: 401 });
  await assert.rejects(api.get('/api/now'), (error) => error instanceof ApiError && error.kind === 'unauthorized' && error.status === 401);
  assert.equal(reasons.length, 1);
  assert.equal(secret(page), null);
  assert.equal(page.sessionStorage.getItem('troy.session'), null, 'a reload shows the sign-in page too');
  onSignedOut(() => {});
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
  adoptSecret(Object.assign(page, { location: { pathname: '/', search: '', hash: `#s=${SECRET}` } }));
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
  adoptSecret(Object.assign(page, { location: { pathname: '/', search: '', hash: `#s=${SECRET}` } }));
  const controller = new AbortController();
  await api.stream('/api/events', { signal: controller.signal });
  assert.equal(received[0].headers.Authorization, `Bearer ${SECRET}`);
  assert.equal(received[0].headers.Accept, 'text/event-stream');
  assert.equal(received[0].init.signal, controller.signal);
});
