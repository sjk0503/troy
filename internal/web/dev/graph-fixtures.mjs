// Fixtures for the graph module, in the shapes of docs/HTTP-API.md. Development only.
//
//   demo-en, demo-ko   the demo project (Sources/TroyCore/DemoData.swift), record by record
//   sparse             about 200 records, few links, mostly finished results and notes
//   dense, dense-ko    about 500 records and 800 links: parent tasks, nested parts, long chains
//   huge               2,000 records
//   empty, no-links    for the empty states
//
// Everything is generated from fixed seeds, so the same name always gives the same data.
// `node internal/web/dev/graph-fixtures.mjs --write` rewrites the JSON files in dev/fixtures/
// (the demo and the sparse project; the large ones are only ever generated).

import { makeHeadline, collapseWhitespace } from '../assets/js/graph/headline.js';

/** The moment the fixtures pretend it is: ages on screen are measured from here. */
export const FIXTURE_NOW = Date.UTC(2026, 11, 1, 9, 0, 0);

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// A tiny stand-in for the store: it applies the link rules the real one enforces, so a fixture
// cannot hold data the server would never send.
class Builder {
  constructor(projectId, start, step) {
    this.projectId = projectId;
    this.records = [];
    this.links = [];
    this.clock = start;
    this.step = step;
    this.pairs = new Set();
  }

  add(kind, title, options = {}) {
    const { body = '', tags = [], paths = [], status = 'open', by = 'claude-code/a3f', parent = null, links = [], claimedAgo = null, holder = 'live', projectId = this.projectId } = options;
    this.clock += this.step;
    const id = this.records.length + 1;
    const record = {
      id,
      projectId,
      kind,
      status,
      title,
      headline: makeHeadline(title),
      preview: collapseWhitespace(body).slice(0, 160),
      tags,
      paths,
      source: by,
      assignee: status === 'doing' ? by : null,
      claimedAt: status === 'doing' ? FIXTURE_NOW - (claimedAgo ?? 30 * MINUTE) : null,
      stale: status === 'doing' && (claimedAgo ?? 0) > DAY,
      holder: status === 'doing' ? holder : null,
      isSuperseded: false,
      linkCount: 0,
      createdAt: this.clock,
      updatedAt: status === 'doing' ? FIXTURE_NOW - Math.min(claimedAgo ?? 30 * MINUTE, 20 * MINUTE) : this.clock + 5 * MINUTE,
    };
    this.records.push(record);
    if (parent != null) this.link(id, parent, 'part_of');
    for (const link of links) this.link(id, link.to, link.relation, link.note ?? '');
    return id;
  }

  link(from, to, relation, note = '') {
    if (from === to) return;
    let source = from;
    let target = to;
    if (relation === 'relates_to' || relation === 'conflicts_with') {
      source = Math.min(from, to);
      target = Math.max(from, to);
    }
    const pair = `${relation}:${source}:${target}`;
    if (this.pairs.has(pair) || this.pairs.has(`${relation}:${target}:${source}`)) return;
    this.pairs.add(pair);
    const by = this.records[from - 1].source;
    this.links.push({ id: this.links.length + 1, sourceId: source, targetId: target, relation, note, createdBy: by, createdAt: this.records[from - 1].createdAt });
  }

  finish(name, extra = {}) {
    for (const link of this.links) {
      this.records[link.sourceId - 1].linkCount += 1;
      this.records[link.targetId - 1].linkCount += 1;
      if (link.relation === 'supersedes') this.records[link.targetId - 1].isSuperseded = true;
    }
    return { name, now: FIXTURE_NOW, projects: extra.projects ?? [], records: this.records, links: this.links, truncated: Boolean(extra.truncated) };
  }
}

// ---- The demo project ----------------------------------------------------------------------

export function demoFixture(language = 'en') {
  const ko = language === 'ko';
  const t = (english, korean) => (ko ? korean : english);
  const b = new Builder(1, FIXTURE_NOW - 9 * DAY, 9 * HOUR);
  const add = (kind, title, body = '', options = {}) => b.add(kind, title, { body, ...options });

  const offline = add('task', t('Ship offline mode', '오프라인 모드 출시'),
    t('Notes must stay editable with no network and sync when it returns.\n\nDone when a note edited on a plane shows up on the laptop after landing, with nothing lost.',
      '네트워크가 없어도 노트를 고칠 수 있고, 연결되면 동기화되어야 한다.\n\n완료 조건: 비행기에서 고친 노트가 착륙 뒤 노트북에 빠짐없이 나타난다.'),
    { tags: ['offline', 'v2'] });

  const benchmark = add('note', t('Benchmark: SQLite against one file per note', '벤치마크: SQLite 대 노트별 파일'),
    t('10,000 notes on an iPhone 13.', 'iPhone 13, 노트 10,000개.'),
    { tags: ['storage', 'benchmark'], by: 'codex/7c1' });

  const jsonFiles = add('decision', t('Store each note as a JSON file', '노트마다 JSON 파일로 저장'),
    t('Simple to inspect and to back up.', '들여다보기 쉽고 백업도 쉽다.'),
    { tags: ['storage'], by: 'app' });

  const sqlite = add('decision', t('Use SQLite with WAL for local storage', '로컬 저장소는 SQLite WAL 사용'),
    t('One file, atomic writes, and full-text search for free. The benchmark settled it: opening the app is 13 times faster.',
      '파일 하나, 원자적 쓰기, 전문 검색까지 덤으로 얻는다. 벤치마크가 결론을 냈다: 앱 열기가 13배 빠르다.'),
    { tags: ['storage'], links: [
      { to: benchmark, relation: 'derived_from' },
      { to: jsonFiles, relation: 'supersedes', note: t('too slow at 10,000 notes', '노트 10,000개에서 너무 느림') },
    ] });

  const pickDatabase = add('task', t('Pick the local database', '로컬 데이터베이스 선정'),
    t('Outcome: SQLite with WAL. See the decision and the benchmark.', '결과: SQLite WAL. 결정과 벤치마크 참고.'),
    { tags: ['storage'], status: 'done', by: 'codex/7c1', parent: offline, links: [{ to: sqlite, relation: 'relates_to' }] });

  const sync = add('task', t('Local-first sync engine', '로컬 우선 동기화 엔진'),
    t('Every device writes to its own database first and exchanges changes later.', '기기마다 자기 데이터베이스에 먼저 쓰고 변경분을 나중에 주고받는다.'),
    { tags: ['sync'], paths: ['App/Sync'], status: 'doing', by: 'claude-code/a3f', claimedAgo: 2 * HOUR + 10 * MINUTE, parent: offline,
      links: [{ to: pickDatabase, relation: 'depends_on' }] });

  const fieldWins = add('decision', t('Last writer wins per field, not per note', '노트 단위가 아니라 필드 단위로 마지막 쓰기 우선'),
    t('Two devices changing different fields of one note must both keep their change.', '두 기기가 한 노트의 서로 다른 필드를 고쳤다면 둘 다 살아남아야 한다.'),
    { tags: ['sync', 'conflicts'] });

  const askUser = add('decision', t('Keep both versions and ask the user', '두 버전을 모두 남기고 사용자에게 묻기'),
    t('Never drop text silently; show a merge sheet.', '글을 말없이 버리지 않는다. 병합 화면을 띄운다.'),
    { tags: ['sync', 'conflicts'], by: 'codex/7c1', links: [
      { to: fieldWins, relation: 'conflicts_with', note: t('pick one before the resolver is written', '충돌 해결기를 쓰기 전에 하나로 정해야 함') },
    ] });

  const observation = add('note', t('People edit the same note on phone and laptop within minutes', '사용자는 몇 분 간격으로 휴대폰과 노트북에서 같은 노트를 고친다'),
    t('From 12 support threads in October. Conflicts are the normal case, not an edge case.', '10월 고객 문의 12건에서 확인. 충돌은 예외가 아니라 일상이다.'),
    { tags: ['research'], by: 'app', links: [{ to: fieldWins, relation: 'relates_to' }] });

  const resolver = add('task', t('Resolve edits made offline on two devices', '두 기기에서 오프라인으로 고친 내용 병합'),
    t('Needs the change log from the sync engine.', '동기화 엔진의 변경 기록이 필요하다.'),
    { tags: ['sync', 'conflicts'], paths: ['App/Sync/ConflictResolver.swift'], status: 'doing', by: 'codex/7c1', claimedAgo: 25 * MINUTE, parent: offline,
      links: [
        { to: sync, relation: 'depends_on' },
        { to: askUser, relation: 'derived_from' },
        { to: observation, relation: 'relates_to' },
      ] });

  add('task', t('Queue writes while offline', '오프라인 중 쓰기 대기열'), '',
    { tags: ['sync'], paths: ['App/Sync/WriteQueue.swift'], parent: offline, links: [{ to: sync, relation: 'depends_on' }] });

  add('task', t('Offline indicator in the toolbar', '툴바에 오프라인 표시'),
    t('A small cloud with a slash; tapping it explains what will sync.', '빗금 친 작은 구름. 누르면 무엇이 동기화될지 알려 준다.'),
    { tags: ['ui'], paths: ['App/Toolbar'], parent: offline });

  add('result', t('Sync protocol draft v1', '동기화 프로토콜 초안 v1'),
    t('PUSH since=<cursor> changes=[…] PULL since=<cursor> -> changes, cursor. Open question: how long does the server keep tombstones?',
      'PUSH since=<cursor> changes=[…] PULL since=<cursor> -> changes, cursor. 남은 질문: 서버는 삭제 표식을 얼마나 오래 보관하는가?'),
    { tags: ['sync'], links: [{ to: sync, relation: 'derived_from' }] });

  const search = add('task', t('Search across all notes', '노트 전체 검색'), '', { tags: ['search'] });

  const fts = add('task', t('Index note bodies with FTS5', 'FTS5로 노트 본문 색인'), '',
    { tags: ['search', 'storage'], paths: ['App/Search'], parent: search, links: [{ to: pickDatabase, relation: 'depends_on' }] });

  add('note', t('The trigram index misses two-character Korean words', 'trigram 색인은 두 글자 한글 낱말을 놓친다'),
    t('결제, 검색 and 토큰 are all two characters. Fall back to LIKE for short terms.', '결제, 검색, 토큰은 모두 두 글자다. 짧은 검색어는 LIKE로 처리한다.'),
    { tags: ['search'], by: 'codex/7c1', links: [{ to: fts, relation: 'relates_to' }] });

  add('prompt', t('Review a sync change for data loss', '동기화 변경의 데이터 손실 점검'),
    t('Read the diff and list every path where a write made on one device can be lost or applied twice.', '변경 내용을 읽고, 한 기기의 쓰기가 사라지거나 두 번 적용될 수 있는 경로를 모두 적어 줘.'),
    { tags: ['review'], by: 'app', links: [{ to: resolver, relation: 'relates_to' }] });

  add('task', t('Sync through iCloud Drive', 'iCloud Drive로 동기화'),
    t('Dropped: no way to merge two edits of the same file.', '중단: 같은 파일을 두 번 고친 것을 합칠 방법이 없다.'),
    { tags: ['sync'], status: 'dropped', by: 'app', links: [{ to: sync, relation: 'relates_to' }] });

  add('task', t('Set up CI', 'CI 구성'),
    t('Outcome: build and tests run on every push.', '결과: 푸시할 때마다 빌드와 테스트가 돈다.'),
    { tags: ['infra'], status: 'done', by: 'codex/7c1' });

  return b.finish(ko ? 'demo-ko' : 'demo-en', { projects: [{ id: 1, name: t('Mango Notes (demo)', '망고 노트 (예시)') }] });
}

// ---- Generated projects --------------------------------------------------------------------

const AGENTS = ['claude-code/a3f', 'codex/7c1', 'claude-code/9f2', 'codex/e04'];

const WORDS = {
  en: {
    epics: ['Checkout redesign', 'Search service', 'Billing migration', 'Mobile offline mode', 'Sign-in hardening', 'Analytics pipeline', 'Design system', 'Release 4.0', 'Import and export', 'Notifications', 'Admin console', 'Public API v2'],
    streams: ['API', 'Data model', 'Web client', 'Mobile client', 'Background jobs', 'Observability', 'Rollout', 'Test suite', 'Documentation', 'Performance'],
    verbs: ['Design', 'Implement', 'Wire up', 'Test', 'Review', 'Migrate', 'Document', 'Benchmark', 'Refactor', 'Harden', 'Prototype', 'Ship'],
    objects: ['the cart endpoint', 'retry with backoff', 'the settings screen', 'token refresh', 'the event schema', 'rate limiting', 'the cache layer', 'error reporting', 'the upload queue', 'pagination', 'feature flags', 'the audit log', 'webhooks', 'the empty states', 'keyboard shortcuts', 'the nightly job', 'schema migrations', 'access checks', 'the export format', 'dark mode tokens'],
    decision: ['Use', 'Keep', 'Drop', 'Prefer', 'Adopt', 'Standardize on'],
    choices: ['server-side rendering for the first paint', 'one queue per tenant', 'optimistic updates in the client', 'UUIDv7 for public ids', 'a single source of truth for prices', 'feature flags over long-lived branches', 'structured logs everywhere', 'soft deletes with a 30 day window', 'idempotency keys on every write', 'cursor pagination, not offsets'],
    note: ['Measured', 'Found', 'Observed', 'Checked', 'Compared'],
    findings: ['p95 latency doubles above 200 concurrent users', 'the old client still sends the legacy header', 'two thirds of failures are timeouts, not errors', 'cold start takes 4 seconds on low-end phones', 'the index is rebuilt on every deploy', 'most support tickets mention the export button', 'retries arrive in bursts of five', 'the flaky test fails only on Mondays, because of the cron job'],
    result: ['Report', 'Summary', 'Draft', 'Outcome', 'Patch'],
    resultOf: ['load test of the new endpoint', 'the migration dry run', 'accessibility review', 'the rollout checklist', 'error budget for October', 'the API changelog', 'the query plan comparison'],
    prompt: ['Review a change for data loss', 'Write release notes from merged work', 'Summarize an incident for the team', 'Check a migration for locks'],
    lane: 'part',
  },
  ko: {
    epics: ['결제 화면 개편', '검색 서비스', '청구 시스템 이전', '모바일 오프라인 모드', '로그인 보안 강화', '분석 파이프라인', '디자인 시스템', '4.0 출시', '가져오기와 내보내기', '알림', '관리자 콘솔', '공개 API v2'],
    streams: ['API', '데이터 모델', '웹 클라이언트', '모바일 클라이언트', '백그라운드 작업', '모니터링', '배포', '테스트', '문서', '성능'],
    verbs: ['설계', '구현', '연결', '테스트', '검토', '이전', '문서화', '벤치마크', '리팩터링', '보강', '프로토타입', '출시'],
    objects: ['장바구니 엔드포인트', '간격을 늘리는 재시도', '설정 화면', '토큰 갱신', '이벤트 스키마', '요청 한도', '캐시 계층', '오류 보고', '업로드 대기열', '페이지 나누기', '기능 플래그', '감사 로그', '웹훅', '빈 화면 안내', '키보드 단축키', '야간 작업', '스키마 마이그레이션', '권한 검사', '내보내기 형식', '다크 모드 토큰'],
    decision: ['채택:', '유지:', '폐기:', '우선:', '도입:', '표준:'],
    choices: ['첫 화면은 서버에서 렌더링', '테넌트마다 대기열 하나', '클라이언트의 낙관적 업데이트', '공개 ID는 UUIDv7', '가격은 한 곳에서만 관리', '긴 브랜치 대신 기능 플래그', '모든 로그를 구조화', '30일 보관하는 소프트 삭제', '모든 쓰기에 멱등 키', '오프셋 대신 커서 페이지'],
    note: ['측정:', '발견:', '관찰:', '확인:', '비교:'],
    findings: ['동시 사용자 200명을 넘으면 p95 지연이 두 배가 된다', '옛 클라이언트가 아직 예전 헤더를 보낸다', '실패의 3분의 2는 오류가 아니라 시간 초과다', '저사양 휴대폰에서 첫 실행에 4초가 걸린다', '배포할 때마다 색인을 다시 만든다', '고객 문의 대부분이 내보내기 버튼을 언급한다', '재시도는 다섯 번씩 몰려서 온다', '불안정한 테스트는 월요일에만 실패한다, 크론 작업 때문이다'],
    result: ['보고서:', '요약:', '초안:', '결과:', '패치:'],
    resultOf: ['새 엔드포인트 부하 테스트', '마이그레이션 예행연습', '접근성 검토', '배포 점검표', '10월 오류 예산', 'API 변경 내역', '쿼리 계획 비교'],
    prompt: ['변경의 데이터 손실 점검', '병합된 작업으로 릴리스 노트 쓰기', '장애를 팀에 요약', '마이그레이션의 잠금 점검'],
    lane: '부분',
  },
};

/**
 * A project with parent tasks, nested parts and dependency chains, plus the notes, decisions
 * and results that pile up around them.
 */
function generateProject({ name, seed, language = 'en', epics, streamsPerEpic, tasksPerStream, knowledge, unlinked, projectId = 2 }) {
  const rand = mulberry32(seed);
  const pick = (list) => list[Math.floor(rand() * list.length)];
  const chance = (p) => rand() < p;
  const between = (lo, hi) => lo + Math.floor(rand() * (hi - lo + 1));
  const words = WORDS[language];
  const ko = language === 'ko';
  const b = new Builder(projectId, FIXTURE_NOW - 60 * DAY, Math.floor((58 * DAY) / (epics * streamsPerEpic[1] * tasksPerStream[1] + knowledge + unlinked + 50)));
  const taskTitle = () => (ko ? `${pick(words.objects)} ${pick(words.verbs)}` : `${pick(words.verbs)} ${pick(words.objects)}`);
  const folder = (i, j) => `src/${['cart', 'search', 'billing', 'sync', 'auth', 'analytics', 'ui', 'release', 'io', 'notify', 'admin', 'api'][i % 12]}/${['api', 'model', 'web', 'mobile', 'jobs', 'metrics', 'rollout', 'tests', 'docs', 'perf'][j % 10]}`;

  const doneTasks = [];
  const openTasks = [];
  const doingTasks = [];
  const allTasks = [];
  const decisions = [];
  const perEpic = []; // what each epic holds, so that notes and decisions stay near the work they are about
  let agentTurn = 0;
  let staleLeft = 1;
  let previousEpic = null;

  for (let e = 0; e < epics; e++) {
    const epicState = e === epics - 1 ? 'finished' : e % 5 === 3 ? 'notStarted' : 'running';
    const epicTitle = words.epics[e % words.epics.length] + (e >= words.epics.length ? ` ${Math.floor(e / words.epics.length) + 1}` : '');
    const epic = b.add('task', epicTitle, { status: epicState === 'finished' ? 'done' : 'open', by: 'app', tags: ['epic'] });
    // An epic sometimes waits on the one before it.
    if (previousEpic != null && chance(0.2)) b.link(epic, previousEpic, 'depends_on');
    previousEpic = epic;
    const mine = { all: [], live: [], done: [] };
    perEpic.push(mine);
    const file = (id, status) => {
      allTasks.push(id);
      mine.all.push(id);
      (status === 'done' ? mine.done : mine.live).push(id);
      (status === 'done' ? doneTasks : status === 'doing' ? doingTasks : openTasks).push(id);
    };
    const streams = between(streamsPerEpic[0], streamsPerEpic[1]);
    let previousStreamTail = null;

    for (let s = 0; s < streams; s++) {
      const streamName = `${words.streams[(e * 3 + s) % words.streams.length]}`;
      const streamTitle = ko ? `${epicTitle}: ${streamName}` : `${streamName} for ${epicTitle.toLowerCase()}`;
      const count = between(tasksPerStream[0], tasksPerStream[1]);
      // How far this stream has got: everything before the frontier is done.
      let frontier = epicState === 'finished' ? count : epicState === 'notStarted' ? 0 : between(0, count);
      const streamDone = frontier >= count;
      const stream = b.add('task', streamTitle, { status: streamDone ? 'done' : 'open', by: 'app', parent: epic });
      const chain = [];
      for (let i = 0; i < count; i++) {
        let status = i < frontier ? 'done' : 'open';
        let by = AGENTS[(e + s + i) % AGENTS.length];
        let claimedAgo = null;
        if (i === frontier && epicState === 'running' && chance(0.34)) {
          status = 'doing';
          by = AGENTS[agentTurn++ % AGENTS.length];
          claimedAgo = between(6, 300) * MINUTE;
          if (staleLeft > 0 && agentTurn > 3) {
            claimedAgo = 3 * DAY + 2 * HOUR;
            staleLeft -= 1;
          }
        }
        const links = [];
        if (chain.length) {
          // Mostly a chain; sometimes a branch from an earlier step, sometimes a second prerequisite.
          const prev = chance(0.8) ? chain[chain.length - 1] : pick(chain);
          links.push({ to: prev, relation: 'depends_on' });
          if (chain.length > 2 && chance(0.18)) links.push({ to: chain[chain.length - 3], relation: 'depends_on' });
        } else if (previousStreamTail != null && chance(0.3)) {
          links.push({ to: previousStreamTail, relation: 'depends_on' });
        }
        // Now and then a step waits on something in another stream, rarely in another epic.
        if (mine.all.length > 6 && chance(0.05)) links.push({ to: pick(mine.all), relation: 'depends_on' });
        else if (allTasks.length > 40 && chance(0.015)) links.push({ to: pick(allTasks), relation: 'depends_on' });
        const title = chance(0.12) ? `${taskTitle()}${ko ? ', 그리고 ' : ', then '}${taskTitle().toLowerCase()}` : taskTitle();
        const id = b.add('task', title, { status, by, claimedAgo, parent: stream, links, paths: chance(0.5) ? [folder(e, s)] : [] });
        chain.push(id);
        file(id, status);
        // A step that is itself made of a few smaller steps.
        if (chance(0.09)) {
          const parts = between(2, 3);
          for (let k = 0; k < parts; k++) {
            const partStatus = status === 'done' ? 'done' : status === 'doing' && k === 0 ? 'done' : 'open';
            const part = b.add('task', `${taskTitle()} (${words.lane} ${k + 1})`, { status: partStatus, by, parent: id });
            file(part, partStatus);
          }
        }
      }
      previousStreamTail = chain[chain.length - 1] ?? previousStreamTail;
    }
    // A few tasks directly under the epic.
    const direct = between(1, 3);
    for (let i = 0; i < direct; i++) {
      const status = epicState === 'finished' ? 'done' : chance(0.3) ? 'done' : 'open';
      const id = b.add('task', taskTitle(), { status, by: AGENTS[(e + i) % AGENTS.length], parent: epic, links: chance(0.4) && mine.all.length ? [{ to: pick(mine.all), relation: 'depends_on' }] : [] });
      file(id, status);
    }
  }

  // Knowledge around the work. A note or a decision is about one epic, mostly about what is open there.
  const notes = [];
  const withLive = perEpic.filter((epic) => epic.live.length);
  for (let i = 0; i < knowledge; i++) {
    const home = chance(0.75) && withLive.length ? pick(withLive) : pick(perEpic);
    const near = () => (chance(0.6) && home.live.length ? pick(home.live) : pick(home.all));
    const roll = rand();
    if (roll < 0.32) {
      const id = b.add('note', `${pick(words.note)} ${pick(words.findings)}`, { by: pick(AGENTS), links: [{ to: near(), relation: 'relates_to' }] });
      notes.push({ id, home });
      if (chance(0.2)) b.link(id, near(), 'relates_to');
      if (chance(0.04)) b.link(id, pick(allTasks), 'relates_to');
    } else if (roll < 0.6) {
      const links = [];
      const sameTopic = notes.filter((note) => note.home === home);
      if (sameTopic.length && chance(0.6)) links.push({ to: pick(sameTopic).id, relation: 'derived_from' });
      const rivals = decisions.filter((decision) => decision.home === home);
      if (rivals.length > 1 && chance(0.2)) {
        // The newer decision replaces one that still stood.
        const old = pick(rivals);
        links.push({ to: old.id, relation: 'supersedes', note: ko ? '측정 결과와 맞지 않음' : 'did not hold up in measurement' });
        decisions.splice(decisions.indexOf(old), 1);
      }
      const id = b.add('decision', `${pick(words.decision)} ${pick(words.choices)}`, { by: chance(0.3) ? 'app' : pick(AGENTS), links });
      decisions.push({ id, home });
      // Work that follows from the decision, or merely touches it.
      const follower = near();
      if (chance(0.5)) b.link(follower, id, 'derived_from');
      else b.link(id, follower, 'relates_to');
    } else if (roll < 0.94) {
      const from = home.done.length ? pick(home.done) : pick(home.all);
      const id = b.add('result', `${pick(words.result)} ${pick(words.resultOf)}`, { status: chance(0.75) ? 'done' : 'open', by: pick(AGENTS), links: [{ to: from, relation: 'derived_from' }] });
      if (chance(0.2)) b.link(id, near(), 'relates_to');
    } else {
      b.add('prompt', pick(words.prompt), { by: 'app', links: [{ to: near(), relation: 'relates_to' }] });
    }
  }

  // Things that collide: decisions that contradict each other, and agents on each other's work.
  let clashes = 0;
  for (let i = 0; i + 1 < decisions.length && clashes < 3; i++) {
    if (decisions[i].home !== decisions[i + 1].home) continue;
    b.link(decisions[i].id, decisions[i + 1].id, 'conflicts_with', ko ? '둘 중 하나로 정해야 함' : 'pick one of the two');
    clashes += 1;
    i += 4;
  }
  if (doingTasks.length >= 2) {
    b.link(doingTasks[0], doingTasks[1], 'conflicts_with', ko ? '같은 모듈을 다시 짜는 중' : 'both restructure the same module');
    const a = b.records[doingTasks[0] - 1];
    const c = b.records[doingTasks[doingTasks.length - 1] - 1];
    a.paths = ['src/shared/session'];
    c.paths = ['src/shared/session/store.ts'];
  }

  // Who is behind each claim. The first and the last claim collide, so someone is at both;
  // the stale one was claimed where Troy cannot see; the others take turns: one whose session
  // ended, one nobody can check, one live. No random numbers are drawn here, so everything
  // else stays as it was.
  const holders = ['ended', 'unknown', 'live'];
  doingTasks.forEach((id, i) => {
    const r = b.records[id - 1];
    if (i === 0 || i === doingTasks.length - 1) r.holder = 'live';
    else if (r.stale) r.holder = 'unknown';
    else r.holder = holders[(i - 1) % holders.length];
  });

  // Records nobody linked.
  for (let i = 0; i < unlinked; i++) {
    const roll = rand();
    if (roll < 0.45) b.add('result', `${pick(words.result)} ${pick(words.resultOf)}`, { status: 'done', by: pick(AGENTS) });
    else if (roll < 0.85) b.add('note', `${pick(words.note)} ${pick(words.findings)}`, { by: pick(AGENTS) });
    else if (roll < 0.95) b.add('decision', `${pick(words.decision)} ${pick(words.choices)}`, { by: 'app' });
    else b.add('task', taskTitle(), { status: chance(0.5) ? 'open' : 'done', by: pick(AGENTS) });
  }

  return b.finish(name, { projects: [{ id: projectId, name: ko ? '아틀라스 (연습용)' : 'Atlas (fixture)' }] });
}

export function denseFixture(language = 'en') {
  return generateProject({
    name: language === 'ko' ? 'dense-ko' : 'dense',
    seed: 20261201,
    language,
    epics: 8,
    streamsPerEpic: [3, 5],
    tasksPerStream: [5, 9],
    knowledge: 170,
    unlinked: 34,
  });
}

export function hugeFixture() {
  const fixture = generateProject({
    name: 'huge',
    seed: 7,
    language: 'en',
    epics: 34,
    streamsPerEpic: [4, 6],
    tasksPerStream: [5, 9],
    knowledge: 470,
    unlinked: 120,
  });
  // The server sends at most 2,000 records, newest first, and says when it cut the list.
  if (fixture.records.length > 2000) {
    const keep = new Set(fixture.records.slice(-2000).map((record) => record.id));
    fixture.records = fixture.records.filter((record) => keep.has(record.id));
    fixture.links = fixture.links.filter((link) => keep.has(link.sourceId) && keep.has(link.targetId));
    fixture.truncated = true;
  }
  return fixture;
}

/** About 200 records, few links: what a project looks like when agents save but rarely link. */
export function sparseFixture() {
  const rand = mulberry32(99);
  const pick = (list) => list[Math.floor(rand() * list.length)];
  const chance = (p) => rand() < p;
  const words = WORDS.en;
  const b = new Builder(3, FIXTURE_NOW - 45 * DAY, 5 * HOUR);
  const taskTitle = () => `${pick(words.verbs)} ${pick(words.objects)}`;

  const cleanup = b.add('task', 'Clean up the importer', { by: 'app' });
  const parse = b.add('task', 'Parse quoted fields in CSV files', { status: 'done', by: 'codex/7c1', parent: cleanup });
  const stream = b.add('task', 'Stream large files instead of loading them', { status: 'doing', by: 'claude-code/a3f', claimedAgo: 50 * MINUTE, holder: 'unknown', parent: cleanup, links: [{ to: parse, relation: 'depends_on' }], paths: ['importer/stream.go'] });
  b.add('task', 'Report the line number of a bad row', { by: 'codex/7c1', parent: cleanup, links: [{ to: stream, relation: 'depends_on' }] });
  b.add('task', 'Progress bar for imports', { by: 'app', parent: cleanup });

  const done = [parse];
  const loose = [];
  for (let i = 0; i < 195; i++) {
    const roll = rand();
    if (roll < 0.42) {
      const links = done.length && chance(0.1) ? [{ to: pick(done), relation: 'derived_from' }] : [];
      b.add('result', `${pick(words.result)}: ${pick(words.resultOf)}`, { status: chance(0.9) ? 'done' : 'open', by: pick(AGENTS), links });
    } else if (roll < 0.74) {
      const id = b.add('note', `${pick(words.note)}: ${pick(words.findings)}`, { by: pick(AGENTS), links: loose.length && chance(0.06) ? [{ to: pick(loose), relation: 'relates_to' }] : [] });
      loose.push(id);
    } else if (roll < 0.84) {
      const links = loose.length && chance(0.3) ? [{ to: pick(loose), relation: 'derived_from' }] : [];
      const id = b.add('decision', `${pick(words.decision)} ${pick(words.choices)}`, { by: 'app', links });
      loose.push(id);
    } else if (roll < 0.97) {
      const status = chance(0.7) ? 'done' : 'open';
      const id = b.add('task', taskTitle(), { status, by: pick(AGENTS), links: done.length && chance(0.12) ? [{ to: pick(done), relation: 'depends_on' }] : [] });
      if (status === 'done') done.push(id);
    } else {
      b.add('prompt', pick(words.prompt), { by: 'app' });
    }
  }
  return b.finish('sparse', { projects: [{ id: 3, name: 'Importer (fixture)' }] });
}

/** A project in which nothing is linked yet. */
export function noLinksFixture() {
  const b = new Builder(4, FIXTURE_NOW - 3 * DAY, 4 * HOUR);
  b.add('task', 'Sketch the onboarding flow', { by: 'app' });
  b.add('task', 'Choose a charting approach', { status: 'doing', by: 'claude-code/a3f', claimedAgo: 14 * MINUTE });
  b.add('note', 'Found: half of new users skip the tour', { by: 'codex/7c1' });
  b.add('decision', 'Keep the tour to three steps', { by: 'app' });
  b.add('result', 'Draft: copy for the welcome screen', { status: 'done', by: 'codex/7c1' });
  b.add('note', 'Checked: the old tour never ran on tablets', { by: 'codex/7c1' });
  return b.finish('no-links', { projects: [{ id: 4, name: 'Onboarding (fixture)' }] });
}

export function emptyFixture() {
  return { name: 'empty', now: FIXTURE_NOW, projects: [], records: [], links: [], truncated: false };
}

export const FIXTURES = {
  'demo-en': () => demoFixture('en'),
  'demo-ko': () => demoFixture('ko'),
  sparse: sparseFixture,
  dense: () => denseFixture('en'),
  'dense-ko': () => denseFixture('ko'),
  huge: hugeFixture,
  'no-links': noLinksFixture,
  empty: emptyFixture,
};

/**
 * The fixtures that are also kept as JSON files, for tools that cannot run this module.
 * The large ones are left out on purpose: they are a few hundred kilobytes and this module
 * makes them in milliseconds.
 */
export const WRITTEN = ['demo-en', 'demo-ko', 'sparse'];

/** A fixture as the text of its JSON file: one record and one link per line, so changes read well. */
export function fixtureJson(fixture) {
  const lines = (list) => (list.length ? `[\n${list.map((item) => `  ${JSON.stringify(item)}`).join(',\n')}\n ]` : '[]');
  return [
    '{',
    ` "name": ${JSON.stringify(fixture.name)},`,
    ` "now": ${fixture.now},`,
    ` "projects": ${JSON.stringify(fixture.projects)},`,
    ` "truncated": ${fixture.truncated},`,
    ` "records": ${lines(fixture.records)},`,
    ` "links": ${lines(fixture.links)}`,
    '}',
    '',
  ].join('\n');
}

export function fixtureByName(name) {
  const make = FIXTURES[name] ?? FIXTURES['demo-en'];
  return make();
}

// `node graph-fixtures.mjs --write`
if (typeof process !== 'undefined' && process.argv && process.argv[1] && import.meta.url.endsWith('/graph-fixtures.mjs') && process.argv.includes('--write')) {
  const { writeFileSync, mkdirSync } = await import('node:fs');
  const { fileURLToPath } = await import('node:url');
  const { dirname, join } = await import('node:path');
  const folder = join(dirname(fileURLToPath(import.meta.url)), 'fixtures');
  mkdirSync(folder, { recursive: true });
  for (const name of WRITTEN) {
    const file = join(folder, `graph-${name}.json`);
    writeFileSync(file, fixtureJson(fixtureByName(name)));
    console.log(`wrote ${file}`);
  }
}
