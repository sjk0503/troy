// The mock server is what the app is developed against, so it has to follow the contract in
// docs/HTTP-API.md and the storage rules the screens rely on.

import test from 'node:test';
import assert from 'node:assert/strict';
import { request } from 'node:http';
import { Store, TroyError, bigrams, dice, estimateTokens, span } from '../dev/mock-store.mjs';
import { buildStore, startMock } from '../dev/mock-server.mjs';

const NOW = Date.UTC(2026, 11, 2, 12, 0, 0);

function fails(work, kind, pattern) {
  assert.throws(work, (error) => {
    assert.ok(error instanceof TroyError, `expected a TroyError, got ${error}`);
    assert.equal(error.kind, kind);
    if (pattern) assert.match(error.message, pattern);
    return true;
  });
}

test('the example project gives the overview the README shows', () => {
  const store = buildStore({ lang: 'en' });
  assert.equal(store.projects.length, 1);
  assert.equal(store.records.length, 19);
  const overview = store.overview(1);
  assert.equal(overview.project.name, 'Mango Notes (demo)');
  assert.deepEqual(overview.stats.records, 19);
  assert.deepEqual(overview.kindCounts, { task: 10, decision: 4, note: 3, result: 1, prompt: 1 });
  assert.deepEqual(overview.doing.map((record) => [record.id, record.assignee]), [[6, 'claude-code/a3f'], [10, 'codex/7c1']]);
  assert.deepEqual(overview.ready.map((record) => record.id), [1, 12, 14, 15]);
  assert.deepEqual(overview.blocked.map((item) => [item.record.id, item.waitingOn.map((record) => record.id)]), [[10, [6]], [11, [6]]]);
  assert.deepEqual(overview.collisions.map((item) => [item.kind, item.first.id, item.second.id, item.detail]), [
    ['conflict', 7, 8, 'pick one before the resolver is written'],
    ['pathOverlap', 6, 10, 'App/Sync/ConflictResolver.swift'],
  ]);
  assert.deepEqual(overview.decisions.map((record) => record.id).sort(), [4, 7, 8], 'the replaced decision is not in effect');
  assert.deepEqual(overview.parents[6], [1]);
  assert.deepEqual(overview.parentRecords.map((record) => record.id), [1, 14]);
  assert.equal(store.summary(store.row(3)).isSuperseded, true);
  assert.equal(store.summary(store.row(6)).headline, 'Local-first sync engine');
  // The same data in Korean.
  const korean = buildStore({ lang: 'ko' });
  assert.equal(korean.project(1).name, '망고 노트 (예시)');
  assert.equal(korean.row(6).title, '로컬 우선 동기화 엔진');
});

test('the larger fixture has what the screens need to be tested against', () => {
  const store = buildStore({ large: true });
  const shop = store.projects.find((project) => project.name === 'shop');
  const overview = store.overview(shop.id);
  assert.ok(overview.stats.records >= 150);
  assert.equal(overview.doing.length, 7);
  assert.equal(new Set(overview.doing.map((record) => record.assignee)).size, 7, 'seven different agents');
  // Two claims whose session ended (one of them older than a day), one the server cannot see.
  const holders = overview.doing.map((record) => record.holder);
  assert.equal(holders.filter((holder) => holder === 'ended').length, 2, 'two ended holders');
  assert.equal(holders.filter((holder) => holder === 'unknown').length, 1, 'one claim Troy cannot see');
  assert.equal(overview.doing.filter((record) => record.stale && record.holder !== 'ended').length, 1, 'one stale claim that may still be held');
  assert.equal(overview.ready.length, 15, 'the ready list is capped');
  assert.equal(overview.blocked.length, 10, 'the blocked list is capped');
  assert.ok(overview.collisions.some((item) => item.kind === 'pathOverlap'));
  assert.equal(overview.collisions.filter((item) => item.kind === 'conflict').length, 2);
  assert.ok(overview.blocked.some((item) => item.record.status === 'doing'), 'one task is in progress and waiting');
  const titles = store.records.filter((record) => record.projectId === shop.id).map((record) => record.title);
  assert.ok(titles.filter((title) => /[가-힣]/.test(title)).length >= 40, 'Korean titles');
  assert.ok(titles.filter((title) => !/[가-힣]/.test(title)).length >= 60, 'English titles');
  assert.ok(titles.filter((title) => Array.from(title).length > 60).length >= 60, 'long titles');
  // Record numbers follow age.
  const created = store.records.filter((record) => record.projectId === shop.id).map((record) => record.createdAt);
  assert.deepEqual(created, [...created].sort((a, b) => a - b));
  assert.equal(store.projectList(false).length, 4);
  assert.equal(store.projectList(true).length, 5);
  assert.equal(store.now().doing.length, 10);
});

test('claims, takeover and history', () => {
  const store = new Store({ clock: () => NOW });
  const project = store.createProject({ name: 'Demo', paths: ['/Users/me/dev/demo'] });
  const task = store.at(NOW - span('3d'), () => store.create({ projectId: project.id, kind: 'task', title: 'Write the importer' }, 'claude-code/a3f')).record;
  assert.equal(task.rev, 1);

  store.at(NOW - span('2d'), () => store.update(task.id, { status: 'doing' }, 'codex/7c1'));
  const summary = store.summary(store.row(task.id));
  assert.equal(summary.assignee, 'codex/7c1');
  assert.equal(summary.stale, true, 'claimed more than 24 hours ago');

  fails(() => store.update(task.id, { status: 'done' }, 'claude-code/a3f'), 'conflict', /is in progress by codex\/7c1, claimed 2d ago/);
  // The app takes over: the person's decision.
  const taken = store.update(task.id, { status: 'doing' }, 'app', { takeover: true });
  assert.equal(taken.record.assignee, 'app');
  assert.equal(taken.record.stale, false);

  fails(() => store.update(task.id, { title: 'x', expectedRev: 1 }, 'app'), 'conflict', /changed since you read it \(it is at revision 3, you expected 1\)/);
  const same = store.update(task.id, { title: 'Write the importer' }, 'app');
  assert.equal(same.changed, false);
  assert.equal(same.record.rev, 3);

  store.update(task.id, { status: 'done', append: 'Outcome: importer reads 10k rows a second.' }, 'app');
  const row = store.row(task.id);
  assert.equal(row.body, 'Outcome: importer reads 10k rows a second.');
  assert.equal(store.summary(row).assignee, null, 'a finished record has no holder');
  const versions = store.versionsOf(task.id);
  assert.deepEqual(versions.map((version) => [version.rev, version.actor]), [[3, 'app'], [2, 'app'], [1, 'codex/7c1']]);
  assert.deepEqual([versions[0].status, versions[0].body, versions[0].assignee], ['doing', '', 'app']);
  assert.deepEqual([versions[1].status, versions[1].assignee], [undefined, 'codex/7c1'], 'a takeover records only the previous holder');
  assert.deepEqual([versions[2].status, versions[2].assignee], ['open', undefined]);
  fails(() => store.update(task.id, { body: 'a', append: 'b' }, 'app'), 'invalid', /either body .* or append/);
  fails(() => store.update(999, { title: 'x' }, 'app'), 'notFound', /No record #999/);
});

test('input rules', () => {
  const store = new Store({ clock: () => NOW });
  const project = store.createProject({ name: 'Rules' });
  fails(() => store.createProject({ name: 'rules' }), 'conflict', /already exists \(#1\)/);
  fails(() => store.createProject({ name: '  ' }), 'invalid', /must not be empty/);
  fails(() => store.createProject({ name: 'Other', paths: ['dev/app'] }), 'invalid', /not an absolute path/);
  assert.deepEqual(store.createProject({ name: 'Paths', paths: ['/Users/me/dev/app/', '~/dev/./x/../y', 'C:\\Users\\me\\dev\\shop\\'] }).paths,
    ['/Users/me/dev/app', '/Users/me/dev/y', 'C:\\Users\\me\\dev\\shop']);
  fails(() => store.createProject({ name: 'Taken', paths: ['/Users/me/dev/app'] }), 'conflict', /already linked to project #2 Paths/);

  fails(() => store.create({ projectId: project.id, kind: 'task', title: '' }), 'invalid', /Title must not be empty/);
  fails(() => store.create({ projectId: project.id, kind: 'task', title: 'x'.repeat(241) }), 'invalid', /Title is 241 characters long; the limit is 240/);
  fails(() => store.create({ projectId: project.id, kind: 'story', title: 'x' }), 'invalid', /not a kind/);
  fails(() => store.create({ projectId: 99, kind: 'task', title: 'x' }), 'notFound', /No project #99/);
  const made = store.create({
    projectId: project.id, kind: 'task', title: '  Tidy   up  ', tags: [' ui ', 'UI', '', 'api'],
    paths: ['./web//cart/', 'web/cart', 'src/**/*.ts', '*.md'], status: 'doing',
  }).record;
  assert.equal(made.title, 'Tidy   up');
  assert.equal(made.headline, 'Tidy up');
  assert.deepEqual(made.tags, ['ui', 'api']);
  assert.deepEqual(made.paths, ['web/cart', 'src']);
  assert.equal(made.assignee, 'app');
  // Saving the same thing again within ten minutes stores nothing new.
  const again = store.create({ projectId: project.id, kind: 'task', title: 'Tidy   up', tags: ['ui', 'api'], paths: ['web/cart', 'src'], status: 'doing' });
  assert.equal(again.deduplicated, true);
  assert.equal(again.record.id, made.id);
  fails(() => store.create({ projectId: project.id, kind: 'note', title: 'Tagged', tags: ['a"b'] }), 'invalid', /quote, a backslash/);
});

test('links: symmetric order, duplicates, cycles', () => {
  const store = new Store({ clock: () => NOW });
  const project = store.createProject({ name: 'Links' });
  const [a, b, c] = ['A', 'B', 'C'].map((title) => store.create({ projectId: project.id, kind: 'task', title }).record.id);
  const related = store.link({ from: c, to: a, relation: 'relates_to' });
  assert.deepEqual([related.sourceId, related.targetId], [a, c], 'a symmetric link is stored with the smaller id first');
  assert.equal(store.link({ from: a, to: c, relation: 'relates_to', note: 'same topic' }).id, related.id, 'the same link again only updates its note');
  assert.equal(store.links.length, 1);
  assert.equal(store.links[0].note, 'same topic');

  store.link({ from: b, to: a, relation: 'depends_on' });
  store.link({ from: c, to: b, relation: 'depends_on' });
  fails(() => store.link({ from: a, to: c, relation: 'depends_on' }), 'conflict',
    /Linking #1 depends on #3 would close a cycle: #3 depends on #2 depends on #1 depends on #3/);
  fails(() => store.link({ from: a, to: a, relation: 'part_of' }), 'invalid', /cannot be linked to itself/);
  fails(() => store.link({ from: a, to: 99, relation: 'part_of' }), 'notFound', /No record #99/);
  fails(() => store.link({ from: a, to: b, relation: 'blocks' }), 'invalid', /not a relation/);

  const detail = store.detail(b);
  assert.deepEqual(detail.links.map((item) => [item.phrase, item.other.id, item.isOutgoing]), [['depends on', a, true], ['blocks', c, false]]);
  assert.deepEqual(detail.advisories.map((item) => [item.kind, item.other.id]), [['unfinishedDependency', a]]);
  assert.equal(detail.project.name, 'Links');
  // A parent given at creation is a part_of link, and a bad link stores nothing.
  const child = store.create({ projectId: project.id, kind: 'task', title: 'Child', parent: a, links: [{ to: b, relation: 'relates_to', note: 'see also' }] });
  assert.deepEqual(child.links.map((link) => link.relation), ['part_of', 'relates_to']);
  const before = store.records.length;
  fails(() => store.create({ projectId: project.id, kind: 'task', title: 'Orphan', links: [{ to: 99, relation: 'relates_to' }] }), 'notFound');
  assert.equal(store.records.length, before);
  store.unlink(related.id);
  fails(() => store.unlink(related.id), 'notFound', /No link/);
  store.deleteRecord(a);
  assert.ok(store.links.every((link) => link.sourceId !== a && link.targetId !== a), 'deleting a record removes its links');
});

test('search, similar records and tags', () => {
  const store = buildStore({ lang: 'en' });
  assert.deepEqual(store.search({ text: 'sync engine' }).map((hit) => hit.record.id).slice(0, 2), [6, 10]);
  assert.deepEqual(store.search({ text: 'SQLITE wal' }).map((hit) => hit.record.id), [4, 2, 5], 'more title matches first, any case');
  assert.equal(store.search({ text: 'tombstones' })[0].snippet.includes('tombstones'), true);
  assert.deepEqual(store.search({ text: 'offline', kinds: ['decision'] }), []);
  assert.deepEqual(store.search({ text: 'benchmark', projectId: 1, tag: 'storage' }).map((hit) => hit.record.id), [2, 5, 4]);
  fails(() => store.search({ text: '   ' }), 'invalid', /Search text is empty/);
  const korean = buildStore({ lang: 'ko' });
  assert.deepEqual(korean.search({ text: '결제' }).map((hit) => hit.record.id), [16], 'a two character Korean word is found');

  const similar = store.similar({ title: 'Local first sync engine', projectId: 1 });
  assert.equal(similar[0].record.id, 6);
  assert.ok(similar[0].score >= 0.85, 'probably the same item');
  assert.deepEqual(store.similar({ title: 'Completely unrelated zebra', projectId: 1 }), []);
  assert.equal(dice(bigrams('sync engine'), bigrams('Sync Engine!')), 1);
  assert.equal(dice(bigrams('a'), bigrams('b')), 0);

  assert.deepEqual(store.tags(1).slice(0, 3), [{ tag: 'sync', count: 7 }, { tag: 'storage', count: 5 }, { tag: 'conflicts', count: 3 }]);
  assert.equal(store.list({ projectId: 1, includeSuperseded: false }).length, 18);
  assert.equal(store.list({ projectId: 1, kinds: ['decision'], statuses: ['open'] }).length, 4);
  assert.deepEqual(store.list({ projectId: 1, tag: 'UI' }).map((record) => record.id), [12]);
});

test('the session brief is the text agents get', () => {
  const store = buildStore({ lang: 'en' });
  const brief = store.brief(1);
  assert.match(brief.text, /^Project #1 "Mango Notes \(demo\)" \u2014 \/Users\/me\/dev\/mango\n19 records \u00b7 5 open tasks \u00b7 2 in progress \u00b7 last activity 40m ago/);
  assert.match(brief.text, /IN PROGRESS\n#6 Local-first sync engine \u2014 claude-code\/a3f, 2h \u00b7 part of #1 \u00b7 paths: App\/Sync\n#10 /);
  assert.match(brief.text, /BLOCKED\n#10 .* \u2014 waits on #6\n#11 Queue writes while offline \u2014 waits on #6/);
  assert.match(brief.text, /WATCH OUT\n#7 conflicts with #8: pick one before the resolver is written\n#6 and #10 are both in progress and touch App\/Sync\/ConflictResolver.swift/);
  assert.match(brief.text, /troy_read \{"ids":\[\u2026\]\}\.$/);
  assert.equal(brief.chars, Array.from(brief.text).length);
  assert.equal(brief.tokens, estimateTokens(brief.text));
  assert.ok(brief.tokens > 200 && brief.tokens < 600);
  const atStart = store.brief(1, true);
  assert.match(atStart.text, /^Troy project state at session start/);
  assert.ok(atStart.tokens > brief.tokens);
  assert.equal(estimateTokens('abcdefgh'), 2);
  assert.equal(estimateTokens('가나다'), 2, 'Korean costs more per character');
});

// MARK: Over HTTP

test('the mock answers as docs/HTTP-API.md says', async (t) => {
  const mock = await startMock({ port: 0, lang: 'en' });
  t.after(() => mock.close());
  const base = mock.url.replace(/\/$/, '');
  const get = async (path, init) => {
    const response = await fetch(base + path, init);
    const text = await response.text();
    return { status: response.status, headers: response.headers, body: text === '' ? null : (response.headers.get('content-type') ?? '').includes('json') ? JSON.parse(text) : text };
  };
  const write = (method, path, body) => get(path, { method, headers: { 'X-Troy': '1', 'Content-Type': 'application/json' }, body: body == null ? undefined : JSON.stringify(body) });

  const index = await get('/');
  assert.equal(index.status, 200);
  assert.match(index.headers.get('content-type'), /text\/html/);
  assert.equal((await get('/css/tokens.css')).status, 200);
  assert.equal((await get('/../mock-server.mjs')).status, 404);

  const meta = await get('/api/meta');
  assert.deepEqual(Object.keys(meta.body).sort(), ['dataVersion', 'dbPath', 'ftsAvailable', 'os', 'usageLogPath', 'version']);
  const now = await get('/api/now');
  assert.deepEqual(now.body.doing.map((item) => [item.record.id, item.projectName]), [[6, 'Mango Notes (demo)'], [10, 'Mango Notes (demo)']]);
  assert.equal(now.body.projects.length, 1);
  assert.deepEqual(Object.keys(now.body.doing[0].record).sort(), ['assignee', 'claimedAt', 'createdAt', 'headline', 'holder', 'id', 'isSuperseded', 'kind',
    'linkCount', 'paths', 'preview', 'projectId', 'source', 'stale', 'status', 'tags', 'title', 'updatedAt']);

  // Errors have one shape, and a status per kind.
  const missing = await get('/api/records/999');
  assert.equal(missing.status, 404);
  assert.deepEqual(missing.body, { error: { kind: 'notFound', message: 'No record #999.' } });
  assert.equal((await get('/api/records?kind=story')).status, 400);
  assert.equal((await get('/api/nothing')).body.error.kind, 'notFound');

  // Writes need the header; a foreign origin or host is refused.
  const bare = await get('/api/records/6', { method: 'PATCH', body: JSON.stringify({ status: 'done' }), headers: { 'Content-Type': 'application/json' } });
  assert.equal(bare.status, 403);
  assert.equal(bare.body.error.kind, 'forbidden');
  const foreign = await get('/api/records/6', { method: 'PATCH', body: '{}', headers: { 'X-Troy': '1', Origin: 'http://evil.example' } });
  assert.equal(foreign.status, 403);

  // The change event follows a write.
  const events = await fetch(base + '/api/events');
  assert.match(events.headers.get('content-type'), /text\/event-stream/);
  const reader = events.body.getReader();
  const readUntil = async (pattern) => {
    let text = '';
    const deadline = Date.now() + 4000;
    while (Date.now() < deadline) {
      const { value, done } = await reader.read();
      if (done) break;
      text += new TextDecoder().decode(value);
      if (pattern.test(text)) return text;
    }
    throw new Error(`no event matching ${pattern} in: ${text}`);
  };
  await readUntil(/connected/);
  const patched = await write('PATCH', '/api/records/12', { status: 'doing' });
  assert.equal(patched.status, 200);
  assert.deepEqual([patched.body.changed, patched.body.record.assignee, patched.body.record.status, patched.body.movedFrom], [true, 'app', 'doing', null]);
  const frame = await readUntil(/event: change\ndata: \{"dataVersion":\d+\}\n\n/);
  assert.ok(Number(/"dataVersion":(\d+)/.exec(frame)[1]) > now.body.dataVersion);
  await reader.cancel();

  // The app's status change takes over an agent's claim.
  const taken = await write('PATCH', '/api/records/10', { status: 'open' });
  assert.deepEqual([taken.status, taken.body.record.status, taken.body.record.assignee], [200, 'open', null]);
  const stale = await write('PATCH', '/api/records/10', { title: 'New title', expectedRev: 1 });
  assert.equal(stale.status, 409);
  assert.equal(stale.body.error.kind, 'conflict');

  const created = await write('POST', '/api/records', { projectId: 1, kind: 'note', title: 'Local first sync engines', parent: 1 });
  assert.equal(created.status, 200);
  assert.deepEqual(Object.keys(created.body).sort(), ['advisories', 'deduplicated', 'links', 'record', 'similar']);
  assert.equal(created.body.similar[0].record.id, 6);
  const link = await write('POST', '/api/links', { from: created.body.record.id, to: 6, relation: 'derived_from', note: 'follow-up' });
  assert.equal(link.body.relation, 'derived_from');
  assert.equal((await write('DELETE', `/api/links/${link.body.id}`)).status, 204);
  assert.equal((await write('DELETE', `/api/records/${created.body.record.id}`)).status, 204);

  const overview = await get('/api/projects/1/overview');
  assert.deepEqual(Object.keys(overview.body).sort(), ['blocked', 'collisions', 'decisions', 'doing', 'kindCounts', 'parentRecords', 'parents',
    'project', 'ready', 'recent', 'stats']);
  const detail = await get('/api/records/6');
  assert.deepEqual(Object.keys(detail.body).sort(), ['advisories', 'links', 'project', 'record']);
  assert.ok(detail.body.record.body.includes('change log table'));
  assert.equal((await get('/api/records/6/versions')).body.length, 3);
  assert.equal((await get('/api/records?project=1&limit=5')).body.length, 5);
  assert.equal((await get('/api/records?project=1&superseded=1&limit=1000')).body.length, 19);
  assert.equal((await get('/api/search?q=sync&project=1&limit=3')).body.length, 3);
  assert.equal((await get('/api/similar?title=Sync%20protocol%20draft&project=1')).body[0].record.id, 13);
  assert.ok((await get('/api/tags?project=1')).body.length > 5);
  const graph = await get('/api/graph?project=1');
  assert.deepEqual([graph.body.records.length, graph.body.links.length, graph.body.truncated], [19, 21, false]);
  const brief = await get('/api/projects/1/brief?sessionStart=1');
  assert.deepEqual(Object.keys(brief.body).sort(), ['chars', 'text', 'tokens']);
  const exported = await get('/api/projects/1/export');
  assert.match(exported.headers.get('content-disposition'), /attachment; filename="Mango Notes \(demo\)\.md"/);
  assert.match(exported.body, /^# Troy export/);
  assert.match((await get('/api/backup')).headers.get('content-disposition'), /attachment; filename="Troy \d{4}-\d{2}-\d{2}\.db"/);
  const usage = (await get('/api/stats?days=7')).body;
  assert.deepEqual([usage.exists, usage.days], [true, 7]);

  const clients = await get('/api/clients');
  assert.deepEqual(Object.keys(clients.body[0]).sort(), ['connected', 'hasHooks', 'hook', 'id', 'installed', 'manual', 'name']);
  const connected = await write('POST', '/api/clients/codex/connect');
  assert.match(connected.body.message, /^Codex: registered the server "troy"\. Added the session-start hook to ~\/\.codex\/hooks\.json\. Codex runs it only after you have reviewed and trusted it/);
  assert.equal((await write('POST', '/api/clients/gemini/connect')).status, 400);
  assert.deepEqual(Object.keys((await get('/api/guide')).body).sort(), ['allowRule', 'hook', 'instructions']);

  const project = await write('POST', '/api/projects', { name: 'Shop', paths: ['/Users/me/dev/shop'] });
  assert.equal(project.body.status, 'active');
  assert.equal((await write('PATCH', `/api/projects/${project.body.id}`, { status: 'archived' })).body.status, 'archived');
  assert.equal((await get('/api/projects')).body.length, 1);
  assert.equal((await get('/api/projects?archived=1')).body.length, 2);
  assert.equal((await write('DELETE', `/api/projects/${project.body.id}`)).status, 204);
  assert.equal((await write('POST', '/api/demo', { language: 'ko' })).body.project.name, '망고 노트 (예시)');
});

test('with --auth the mock signs in as the real server does: a one-time code, the fragment, the Bearer header', async (t) => {
  const mock = await startMock({ port: 0, auth: true, token: 'first-code-0123456789' });
  t.after(() => mock.close());
  const base = mock.url.split('/?')[0];
  assert.equal(mock.url, `${base}/?t=first-code-0123456789`);
  const refused = await fetch(base + '/api/now');
  assert.equal(refused.status, 401);
  assert.equal((await refused.json()).error.kind, 'unauthorized');
  const script = await fetch(base + '/js/main.js');
  assert.equal(script.status, 200, 'static files hold no data and need no sign-in');
  // The app's files come with the policy the Go server sends, so what it forbids fails here too.
  assert.match(script.headers.get('content-security-policy'), /default-src 'self'; script-src 'self';/);
  assert.equal((await fetch(base + '/dev/headline.mjs')).headers.get('content-security-policy'), null, 'the development folder is not the app');

  // The code is traded at / for a secret of the browser's own, in the fragment; no cookie.
  assert.equal((await fetch(mock.url, { method: 'HEAD', redirect: 'manual' })).headers.get('location'), '/', 'HEAD does not use the code up');
  const signIn = await fetch(mock.url, { redirect: 'manual' });
  assert.equal(signIn.status, 302);
  assert.equal(signIn.headers.get('set-cookie'), null);
  const secret = /^\/#s=([0-9a-f]{64})$/.exec(signIn.headers.get('location'))?.[1];
  assert.ok(secret, `redirected to ${signIn.headers.get('location')}`);
  const again = await fetch(mock.url, { redirect: 'manual' });
  assert.equal(again.headers.get('location'), '/', 'the code works once');

  const allowed = await fetch(base + '/api/now', { headers: { Authorization: `Bearer ${secret}` } });
  assert.equal(allowed.status, 200);
  const asCookie = await fetch(base + '/api/now', { headers: { Cookie: `troy_session=${secret}` } });
  assert.equal(asCookie.status, 401, 'a cookie signs nothing in');
  const events = await fetch(base + '/api/events', { headers: { Authorization: `Bearer ${secret}` } });
  assert.equal(events.status, 200);
  await events.body.cancel();
  assert.equal((await fetch(base + '/api/events')).status, 401);

  // A fresh code for the command line only, with the secret of the run.
  const forbidden = await fetch(base + '/api/sign-in-code', { method: 'POST', headers: { Authorization: `Bearer ${secret}`, 'X-Troy': '1' } });
  assert.equal(forbidden.status, 403);
  const issued = await fetch(base + '/api/sign-in-code', { method: 'POST', headers: { Authorization: `Bearer ${mock.runToken}`, 'X-Troy': '1' } });
  const { code } = await issued.json();
  const second = await fetch(`${base}/?t=${code}`, { redirect: 'manual' });
  assert.match(second.headers.get('location'), /^\/#s=[0-9a-f]{64}$/);
  assert.notEqual(second.headers.get('location'), signIn.headers.get('location'));

  // fetch does not let a caller set Host, so this request is made by hand.
  const wrongHost = await new Promise((resolve, reject) => {
    const port = Number(new URL(base).port);
    request({ host: '127.0.0.1', port, path: '/api/now', headers: { Authorization: `Bearer ${secret}`, Host: 'evil.example' } }, (response) => {
      response.resume();
      resolve(response.statusCode);
    }).on('error', reject).end();
  });
  assert.equal(wrongHost, 403, 'another Host header is a rebinding attempt');

  // A restart signs every page out.
  await fetch(base + '/__dev/sign-out', { method: 'POST' });
  assert.equal((await fetch(base + '/api/now', { headers: { Authorization: `Bearer ${secret}` } })).status, 401);
});

// MARK: Holders and usage

test('holder: live, ended, unknown, and nothing from an older server', () => {
  const store = new Store({ clock: () => NOW });
  const project = store.createProject({ name: 'Demo' });
  const a = store.create({ projectId: project.id, kind: 'task', title: 'Write the importer', status: 'doing' }, 'claude-code/a3f').record;
  const b = store.create({ projectId: project.id, kind: 'task', title: 'Draw the settings page' }, 'app').record;
  store.update(b.id, { status: 'doing' }, 'app');
  const c = store.create({ projectId: project.id, kind: 'note', title: 'A note' }, 'codex/7c1').record;
  assert.equal(store.summary(store.row(a.id)).holder, 'live');
  assert.equal(store.summary(store.row(b.id)).holder, 'unknown', 'the app has no session Troy can watch');
  assert.equal(store.summary(store.row(c.id)).holder, null, 'only a record in progress has a holder');
  store.endSession('claude-code/a3f');
  assert.equal(store.summary(store.row(a.id)).holder, 'ended');
  assert.equal(store.summary(store.row(a.id)).status, 'doing', 'the claim stays; only nobody is behind it');
  // The same label claiming again is a session that runs.
  store.update(a.id, { status: 'doing' }, 'claude-code/a3f');
  assert.equal(store.summary(store.row(a.id)).holder, 'live');
  store.update(a.id, { status: 'done' }, 'claude-code/a3f');
  assert.equal(store.summary(store.row(a.id)).holder, null);
  const old = buildStore({ oldServer: true });
  assert.ok(!('holder' in old.summary(old.records.find((row) => row.status === 'doing'))), 'an older server sends no holder');
});

test('the usage numbers follow the shape of docs/HTTP-API.md', async () => {
  const { mockStats } = await import('../dev/mock-stats.mjs');
  const store = buildStore({ large: true });
  const week = mockStats({ days: 7, now: NOW, store });
  for (const key of ['exists', 'log', 'days', 'since', 'until', 'rows', 'tokens_note', 'surface', 'sessions', 'tools', 'protocol_errors', 'tokens',
    'use', 'coordination', 'memory', 'projects', 'growth', 'daily']) {
    assert.ok(key in week, `has ${key}`);
  }
  assert.equal(week.exists, true);
  assert.deepEqual(Object.keys(week.surface).sort(), ['all_tools', 'always_loaded', 'instructions']);
  assert.deepEqual(Object.keys(week.use).sort(), ['followed_up', 'reused', 'saved', 'shown']);
  assert.ok(week.use.followed_up <= week.use.shown && week.use.reused <= week.use.saved);
  assert.ok(week.sessions.hook_silent <= week.sessions.hook_runs);
  assert.equal(Object.values(week.sessions.hook_by_source).reduce((a, b) => a + b, 0), week.sessions.hook_runs);
  assert.equal(week.tokens.total, week.tokens.instructions_and_tools + week.tokens.hook + week.tokens.tool_results + week.tokens.tool_arguments);
  assert.equal(week.tools.reduce((sum, tool) => sum + tool.calls, 0), week.daily.reduce((sum, item) => sum + item.tool_calls, 0));
  // The same day gives the same numbers, whatever the period asked for.
  const month = mockStats({ days: 30, now: NOW, store });
  const calls = (daily) => daily.map((item) => [item.date, item.server_starts, item.tool_calls]);
  assert.deepEqual(calls(month.daily.slice(-week.daily.length)), calls(week.daily));
  assert.deepEqual(mockStats({ days: 7, now: NOW, store }), week, 'nothing depends on chance');
  // An older log, no log, and a log with nothing in the period.
  const old = mockStats({ days: 7, now: NOW, store, mode: 'old' });
  assert.ok(!('surface' in old) && !('use' in old) && !('hook_silent' in old.sessions) && !('hook_by_source' in old.sessions));
  assert.deepEqual(Object.keys(mockStats({ mode: 'none', log: '/home/me/.local/share/troy/troy-usage.db' })).sort(), ['days', 'exists', 'log']);
  const quiet = mockStats({ days: 7, now: NOW, store, mode: 'quiet' });
  assert.equal(quiet.rows, 0);
  assert.equal(quiet.tools.length, 0);
});

test('GET /api/stats takes days from 1 to 90', async (t) => {
  const mock = await startMock({ port: 0, lang: 'en' });
  t.after(() => mock.close());
  const base = mock.url.replace(/\/$/, '');
  const stats = await (await fetch(`${base}/api/stats?days=30`)).json();
  assert.equal(stats.days, 30);
  assert.equal(stats.exists, true);
  assert.equal((await fetch(`${base}/api/stats?days=91`)).status, 400);
  assert.equal((await fetch(`${base}/api/stats?days=0`)).status, 400);
  const none = await startMock({ port: 0, empty: true });
  t.after(() => none.close());
  assert.equal((await (await fetch(`${none.url.replace(/\/$/, '')}/api/stats`)).json()).exists, false, 'an empty database has no usage log');
});
