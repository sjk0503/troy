import test from 'node:test';
import assert from 'node:assert/strict';
import { parseRoute, formatRoute, sameRoute, viewRoute, withRoute } from '../assets/js/router.js';

test('the empty address is home', () => {
  for (const hash of ['', '#', '#/', '#//', null, undefined]) {
    assert.deepEqual(parseRoute(hash), { view: 'home', project: null, record: null });
  }
  assert.equal(formatRoute({ view: 'home' }), '#/');
  assert.equal(formatRoute(null), '#/');
});

test('scopes and views', () => {
  assert.deepEqual(parseRoute('#/all/now'), { view: 'now', project: null, record: null });
  assert.deepEqual(parseRoute('#/all'), { view: 'now', project: null, record: null });
  assert.deepEqual(parseRoute('#/p/3/now?r=42'), { view: 'now', project: 3, record: 42 });
  assert.deepEqual(parseRoute('#/p/3'), { view: 'now', project: 3, record: null });
  assert.deepEqual(parseRoute('#/p/3/graph'), { view: 'graph', project: 3, record: null, mode: 'flow', focus: null });
  assert.deepEqual(parseRoute('#/p/3/graph?mode=focus&focus=42&r=42'),
    { view: 'graph', project: 3, record: 42, mode: 'focus', focus: 42 });
  assert.deepEqual(parseRoute('#/settings'), { view: 'settings', project: null, record: null, section: null });
  assert.deepEqual(parseRoute('#/settings/clients'), { view: 'settings', project: null, record: null, section: 'clients' });
  assert.deepEqual(parseRoute('#/insights'), { view: 'insights', project: null, record: null, days: 7 });
});

test('the insights period lives in the address: 7, 30 or 90 days', () => {
  assert.equal(parseRoute('#/insights?days=30').days, 30);
  assert.equal(parseRoute('#/insights?days=90').days, 90);
  for (const hash of ['#/insights?days=14', '#/insights?days=abc', '#/insights?days=-7', '#/insights?days=']) {
    assert.equal(parseRoute(hash).days, 7, `${hash} falls back to a week`);
  }
  assert.equal(formatRoute({ view: 'insights', days: 7 }), '#/insights', 'the default is left out');
  assert.equal(formatRoute({ view: 'insights', days: 30 }), '#/insights?days=30');
  assert.equal(formatRoute({ view: 'insights', days: 12 }), '#/insights');
  assert.equal(formatRoute(parseRoute('#/insights?days=90')), '#/insights?days=90');
  assert.ok(!sameRoute(parseRoute('#/insights'), parseRoute('#/insights?days=30')));
});

test('work whose session ended is a state the records filter offers', () => {
  assert.deepEqual([...parseRoute('#/p/3/records?status=ended,doing').states].sort(), ['doing', 'ended']);
  assert.equal(formatRoute(parseRoute('#/p/3/records?status=ended,doing')), '#/p/3/records?status=doing,ended');
});

test('the records filter lives in the address', () => {
  const route = parseRoute('#/p/7/records?q=sync%20engine&kind=task,decision&status=doing,ready&tag=ui&sup=1&sort=created&r=9');
  assert.deepEqual(route, {
    view: 'records', project: 7, record: 9, q: 'sync engine', kinds: ['task', 'decision'],
    states: ['doing', 'ready'], tag: 'ui', superseded: true, sort: 'created',
  });
  assert.deepEqual(parseRoute('#/all/records'), {
    view: 'records', project: null, record: null, q: '', kinds: [], states: [], tag: '', superseded: false, sort: 'updated',
  });
  // Korean search text and tags survive the round trip.
  const korean = { ...parseRoute('#/all/records'), q: '결제 웹훅', tag: '검색' };
  assert.deepEqual(parseRoute(formatRoute(korean)), korean);
});

test('unknown or broken addresses fall back instead of failing', () => {
  assert.equal(parseRoute('#/nowhere').view, 'home');
  assert.equal(parseRoute('#/p/abc/now').view, 'home');
  assert.equal(parseRoute('#/p/0/now').view, 'home');
  assert.equal(parseRoute('#/p/-4/now').view, 'home');
  assert.equal(parseRoute('#/p/3/unknown').view, 'now');
  assert.equal(parseRoute('#/p/3/now?r=abc').record, null);
  assert.equal(parseRoute('#/p/3/now?r=-1').record, null);
  assert.equal(parseRoute('#/p/3/now?r=1e3').record, null);
  assert.equal(parseRoute('#/p/3/graph?mode=sideways').mode, 'flow');
  assert.deepEqual(parseRoute('#/p/3/records?kind=task,bogus,note&status=nope').kinds, ['task', 'note']);
  assert.deepEqual(parseRoute('#/p/3/records?kind=task,bogus,note&status=nope').states, []);
  assert.equal(parseRoute('#/p/3/records?sort=sideways').sort, 'updated');
  assert.equal(parseRoute('#/settings/<script>').section, null);
  assert.equal(parseRoute('#/p/3/now?%E0%A4%A').view, 'now');
  assert.equal(parseRoute('#/%E0%A4%A/x').view, 'home');
});

test('addresses are canonical: defaults are left out and lists are ordered', () => {
  assert.equal(formatRoute({ view: 'now', project: null, record: null }), '#/all/now');
  assert.equal(formatRoute({ view: 'now', project: 3, record: 42 }), '#/p/3/now?r=42');
  assert.equal(formatRoute({ view: 'graph', project: 3, record: null, mode: 'flow', focus: null }), '#/p/3/graph');
  assert.equal(formatRoute({ view: 'graph', project: 3, record: 5, mode: 'focus', focus: 5 }), '#/p/3/graph?mode=focus&focus=5&r=5');
  assert.equal(
    formatRoute({ view: 'records', project: null, record: null, q: '', kinds: ['note', 'task'], states: ['done', 'doing'], tag: '', superseded: false, sort: 'updated' }),
    '#/all/records?kind=task,note&status=doing,done');
  assert.equal(formatRoute({ view: 'settings', section: 'data' }), '#/settings/data');
  assert.equal(formatRoute({ view: 'insights' }), '#/insights');
  for (const hash of ['#/all/now', '#/p/3/now?r=42', '#/p/3/graph?mode=focus&focus=42&r=42',
    '#/p/7/records?q=sync+engine&kind=task,decision&status=doing,ready&tag=ui&sup=1&sort=created&r=9', '#/settings/clients']) {
    assert.equal(formatRoute(parseRoute(hash)), hash, `round trip of ${hash}`);
  }
});

test('comparing and deriving routes', () => {
  assert.ok(sameRoute(parseRoute('#/p/3'), parseRoute('#/p/3/now')));
  assert.ok(!sameRoute(parseRoute('#/p/3/now'), parseRoute('#/p/3/now?r=1')));
  const now = parseRoute('#/p/3/now?r=42');
  assert.equal(formatRoute(viewRoute(now, 'records')), '#/p/3/records?r=42', 'the open record stays open across views');
  assert.equal(formatRoute(viewRoute(now, 'graph')), '#/p/3/graph?r=42');
  assert.equal(formatRoute(viewRoute(now, 'now', 5)), '#/p/5/now', 'another project starts without a selection');
  assert.equal(formatRoute(viewRoute(parseRoute('#/settings'), 'now', null)), '#/all/now');
  assert.equal(formatRoute(withRoute(now, { record: null })), '#/p/3/now');
});
