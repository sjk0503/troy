// The cache between the server and the screens: what is fetched, when it is fetched again,
// and when a screen is told to draw. The server is a stub; no browser is needed.

import test from 'node:test';
import assert from 'node:assert/strict';

/** What the stub server answers, by path. A missing path is a 404; a function is called for its answer. */
const answers = new Map();
/** Every path asked for, in order. */
let asked = [];

globalThis.fetch = async (path) => {
  asked.push(path);
  const answer = answers.get(path);
  const value = typeof answer === 'function' ? answer() : answer;
  if (value === undefined) {
    return new Response(JSON.stringify({ error: { kind: 'notFound', message: `No ${path}.` } }), { status: 404 });
  }
  if (value instanceof Error) {
    return new Response(JSON.stringify({ error: { kind: 'database', message: value.message } }), { status: 500 });
  }
  return new Response(JSON.stringify(value), { status: 200 });
};

const { beginDraw, endDraw, isCurrent, onDataChange, peek, prime, query, queryFrom, refresh } = await import('../assets/js/state.js');

let notified = 0;
onDataChange(() => { notified += 1; });

/** Lets every answer that is on its way arrive. */
async function settled() {
  for (let turn = 0; turn < 12; turn += 1) await new Promise((done) => setImmediate(done));
}

/** One drawing of a screen: `work` asks for what it shows. */
function draw(work) {
  beginDraw();
  const result = work();
  endDraw();
  return result;
}

function reset() {
  asked = [];
  notified = 0;
}

test('a path is fetched once, shown when it arrives, and fetched again only after a change', async () => {
  answers.set('/api/a', { value: 1 });
  reset();
  const first = draw(() => query('/api/a'));
  assert.equal(first.data, undefined);
  assert.equal(isCurrent(first), false);
  await settled();
  assert.deepEqual(first.data, { value: 1 });
  assert.equal(isCurrent(first), true);
  assert.equal(notified, 1, 'the screen is told once when the answer arrives');

  draw(() => query('/api/a'));
  await settled();
  assert.deepEqual(asked, ['/api/a'], 'drawing again does not fetch again');

  refresh();
  assert.equal(notified, 2, 'a change asks for a drawing');
  assert.equal(isCurrent(first), false, 'what is known is now stale');
  assert.deepEqual(first.data, { value: 1 }, 'and stays on screen meanwhile');
  draw(() => query('/api/a'));
  await settled();
  assert.deepEqual(asked, ['/api/a', '/api/a']);
  assert.equal(notified, 2, 'the same answer again does not ask for another drawing');

  answers.set('/api/a', { value: 2 });
  refresh();
  draw(() => query('/api/a'));
  await settled();
  assert.deepEqual(first.data, { value: 2 });
  assert.equal(notified, 4, 'one for the change, one for the new answer');
});

test('what is no longer on screen is not fetched again', async () => {
  answers.set('/api/shown', [1]);
  answers.set('/api/left', [2]);
  draw(() => [query('/api/shown'), query('/api/left')]);
  await settled();
  reset();
  refresh();
  draw(() => query('/api/shown'));
  await settled();
  assert.deepEqual(asked, ['/api/shown']);
  assert.deepEqual(peek('/api/left'), [2], 'it is still known, for when the person comes back');
});

test('something that is gone stops showing; any other failure keeps the last good answer', async () => {
  answers.set('/api/record', { title: 'kept' });
  answers.set('/api/list', ['kept']);
  const [record, list] = draw(() => [query('/api/record'), query('/api/list')]);
  await settled();

  answers.delete('/api/record');
  answers.set('/api/list', new Error('The database is locked.'));
  refresh();
  draw(() => [query('/api/record'), query('/api/list')]);
  await settled();
  assert.equal(record.data, undefined);
  assert.equal(record.error.kind, 'notFound');
  assert.deepEqual(list.data, ['kept']);
  assert.equal(list.error.kind, 'database');
  assert.equal(list.error.message, 'The database is locked.');

  answers.set('/api/list', ['kept', 'new']);
  refresh();
  draw(() => query('/api/list'));
  await settled();
  assert.deepEqual(list.data, ['kept', 'new']);
  assert.equal(list.error, null, 'the next good answer clears the failure');
});

test('the reply to a write is shown at once, ahead of the refresh', async () => {
  answers.set('/api/records/7', { record: { id: 7, status: 'open' } });
  const entry = draw(() => query('/api/records/7'));
  await settled();
  reset();
  prime('/api/records/7', { record: { id: 7, status: 'done' } });
  assert.equal(entry.data.record.status, 'done');
  assert.equal(notified, 1);
  assert.deepEqual(asked, []);
  prime('/api/never-asked', { anything: true });
  assert.equal(peek('/api/never-asked'), undefined, 'only what a screen has asked for is kept');
});

test('what a list names is asked for only once the list is fresh', async () => {
  // The projects, and the overview of each: the screen that lists every project.
  answers.set('/api/projects', [{ id: 1 }, { id: 2 }]);
  answers.set('/api/projects/1/overview', { doing: [] });
  answers.set('/api/projects/2/overview', { doing: [] });
  const screen = () => draw(() => {
    const projects = query('/api/projects');
    return (projects.data ?? []).map((project) => queryFrom(projects, `/api/projects/${project.id}/overview`));
  });
  screen();
  await settled();
  let overviews = screen();
  await settled();
  assert.deepEqual(overviews.map((entry) => entry.data), [{ doing: [] }, { doing: [] }]);

  // Project 2 is deleted. The list on screen still names it until its own refresh is in.
  answers.set('/api/projects', [{ id: 1 }]);
  answers.delete('/api/projects/2/overview');
  reset();
  refresh();
  overviews = screen();
  assert.deepEqual(overviews.map((entry) => entry.data), [{ doing: [] }, { doing: [] }], 'what is known stays on screen');
  await settled();
  assert.deepEqual(asked, ['/api/projects'], 'nothing the stale list names is asked for');
  overviews = screen();
  await settled();
  assert.deepEqual(asked, ['/api/projects', '/api/projects/1/overview'], 'the deleted project is never asked for: no 404');
  assert.equal(overviews.length, 1);
});

test('a screen that waited for a list is drawn again even when the list did not change', async () => {
  answers.set('/api/now', { projects: [{ id: 5 }] });
  answers.set('/api/projects/5/overview', { ready: [1] });
  const screen = () => draw(() => {
    const now = query('/api/now');
    return (now.data?.projects ?? []).map((project) => queryFrom(now, `/api/projects/${project.id}/overview`));
  });
  screen();
  await settled();
  screen();
  await settled();

  // Only the overview changes (a link was added): the list is the same as before.
  answers.set('/api/projects/5/overview', { ready: [] });
  reset();
  refresh();
  screen();
  await settled();
  assert.equal(notified, 2, 'one for the change, one because the list is fresh and the overview can be asked for');
  const [overview] = screen();
  await settled();
  assert.deepEqual(overview.data, { ready: [] });
  assert.deepEqual(asked, ['/api/now', '/api/projects/5/overview']);
});
