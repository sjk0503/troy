import test from 'node:test';
import assert from 'node:assert/strict';

import { HEADLINE_UNITS, collapseWhitespace, displayWidth, headlineOf, isWide, makeHeadline } from '../../assets/js/graph/headline.js';
import { fixture } from './helpers.mjs';

// The samples are the ones internal/web/headline_test.go pins for the server: the module's
// fallback and the server must give the same headline for the same title.

test('display width counts East Asian wide characters as two', () => {
  assert.equal(displayWidth(''), 0);
  assert.equal(displayWidth('abc'), 3);
  assert.equal(displayWidth('결제'), 4);
  assert.equal(displayWidth('SQLite 저장소'), 7 + 6);
  assert.equal(displayWidth('ＡＢ'), 4, 'fullwidth Latin');
  assert.equal(displayWidth('日本語'), 6);
  assert.equal(displayWidth('e\u0301'), 2, 'a combining mark counts as a character of its own');
  assert.equal(displayWidth('→ ✓ …'), 5);
  assert.ok(isWide('가'.codePointAt(0)) && !isWide('a'.codePointAt(0)) && !isWide('é'.codePointAt(0)) && !isWide('…'.codePointAt(0)));
});

test('whitespace is collapsed before anything else', () => {
  assert.equal(collapseWhitespace('  a \n\t b  '), 'a b');
  assert.equal(makeHeadline('  Ship   offline\n\tmode  '), 'Ship offline mode');
  assert.equal(makeHeadline('Ship offline\u3000mode'), 'Ship offline mode', 'ideographic space');
  assert.equal(makeHeadline('Ship offline\u00a0mode'), 'Ship offline mode', 'no-break space');
  assert.equal(makeHeadline(''), '');
  assert.equal(makeHeadline(' \n\t '), '');
});

test('a title of at most 44 units is its own headline', () => {
  assert.equal(makeHeadline('Ship offline mode'), 'Ship offline mode');
  assert.equal(makeHeadline('a'.repeat(44)), 'a'.repeat(44));
  assert.equal(makeHeadline('가'.repeat(22)), '가'.repeat(22));
  assert.equal(makeHeadline('오프라인 모드 출시'), '오프라인 모드 출시');
  // It fits, so a clause break in it changes nothing.
  assert.equal(makeHeadline('Benchmark: SQLite against one file per note'), 'Benchmark: SQLite against one file per note');
});

test('a longer title is cut at the first clause break that leaves 12 to 44 units', () => {
  const samples = {
    'Benchmark results for the new search index: p95 latency drops from 180 ms to 45 ms': 'Benchmark results for the new search index…',
    'Rewrite the cart total reducer (moves tax and shipping math to the server)': 'Rewrite the cart total reducer…',
    'Decide the cache key, then the eviction policy; measure both under production load': 'Decide the cache key…',
    'Use integer minor units for money. Floats drift when totals are summed across currencies': 'Use integer minor units for money…',
    'Move session storage to Redis - the in-memory map loses every login on deploy': 'Move session storage to Redis…',
    '결제 웹훅 중복 처리: 같은 이벤트가 두 번 오면 주문이 두 개 생기는 문제': '결제 웹훅 중복 처리…',
    '세션 저장소를 Redis로 이전, 배포할 때마다 로그인이 풀리는 문제 해결': '세션 저장소를 Redis로 이전…',
    // A head of exactly 12 units and one of exactly 44.
    ['abcdefghijkl: ' + 'x'.repeat(40)]: 'abcdefghijkl…',
    ['a'.repeat(44) + ': ' + 'x'.repeat(10)]: 'a'.repeat(44) + '…',
    // A space in front of the break is not part of the head.
    'Decide the cache key , then the eviction policy and measure both of them': 'Decide the cache key…',
  };
  for (const [title, want] of Object.entries(samples)) assert.equal(makeHeadline(title), want, title);
});

test('a clause break that leaves too short a head is passed over', () => {
  const samples = {
    // "Fix" is 3 units, and the comma comes after unit 44: the last space within 43 decides.
    'Fix: the cart total drifts from the order total when a coupon is removed, again': 'Fix: the cart total drifts from the order…',
    // The second break is usable.
    'API: rate limit the search endpoint, because the crawler takes it down every night': 'API: rate limit the search endpoint…',
    // 11 units are too few for a clause break, so the last space decides, and that is the one
    // after the colon. 45 units are too many, and there the first space comes too late.
    ['abcdefghijk: ' + 'x'.repeat(40)]: 'abcdefghijk:…',
    ['a'.repeat(45) + ': ' + 'x'.repeat(10)]: 'a'.repeat(43) + '…',
  };
  for (const [title, want] of Object.entries(samples)) assert.equal(makeHeadline(title), want, title);
});

test('without a clause break the title is cut at the last space within 43 units', () => {
  const samples = {
    'Investigate why the product search latency doubles when facets exceed twenty': 'Investigate why the product search latency…',
    '결제 승인 후 웹훅이 두 번 도착할 때 주문이 중복 생성되는 문제 수정 (idempotency key 적용)': '결제 승인 후 웹훅이 두 번 도착할 때 주문이…',
    'People edit the same note on phone and laptop within minutes': 'People edit the same note on phone and…',
    '사용자는 몇 분 간격으로 휴대폰과 노트북에서 같은 노트를 고친다': '사용자는 몇 분 간격으로 휴대폰과 노트북에서…',
    '노트 단위가 아니라 필드 단위로 마지막 쓰기 우선': '노트 단위가 아니라 필드 단위로 마지막 쓰기…',
    // The space right after unit 43 still counts: the head is 43 units and the ellipsis the 44th.
    ['a'.repeat(43) + ' ' + 'b'.repeat(10)]: 'a'.repeat(43) + '…',
    // One unit later it does not.
    ['a'.repeat(44) + ' ' + 'b'.repeat(10)]: 'a'.repeat(43) + '…',
  };
  for (const [title, want] of Object.entries(samples)) {
    assert.equal(makeHeadline(title), want, title);
    assert.ok(displayWidth(makeHeadline(title)) <= HEADLINE_UNITS);
  }
});

test('one unbroken run is cut to 43 units', () => {
  assert.equal(makeHeadline('x'.repeat(60)), 'x'.repeat(43) + '…');
  assert.equal(makeHeadline('가'.repeat(30)), '가'.repeat(21) + '…');
  // A wide character that would straddle unit 43 is left out whole.
  assert.equal(makeHeadline('a' + '가'.repeat(30)), 'a' + '가'.repeat(21) + '…');
});

test('a cut never lands inside a combining sequence', () => {
  // e + combining acute: the cut would fall between the two.
  assert.equal(makeHeadline('a'.repeat(42) + 'e\u0301' + 'b'.repeat(10)), 'a'.repeat(42) + '…');
  // A heart drawn as an emoji: the symbol and a variation selector.
  assert.equal(makeHeadline('a'.repeat(42) + '\u2764\ufe0f' + 'b'.repeat(10)), 'a'.repeat(42) + '…');
  // Two people joined by a zero-width joiner: not cut after the joiner either.
  assert.equal(makeHeadline('a'.repeat(39) + '\u{1F469}\u200d\u{1F4BB}' + 'b'.repeat(10)), 'a'.repeat(39) + '…');
  // Hangul written as separate letters (a lead, a vowel, a final): the syllable stays whole.
  assert.equal(makeHeadline('a'.repeat(41) + '\u1112\u1161\u11ab' + 'b'.repeat(10)), 'a'.repeat(41) + '…');
});

test('a headline is the start of its title, at most 44 units before the ellipsis', () => {
  const titles = [
    'Checkout: move tax calculation to the server so the cart total cannot drift from the order total',
    '재고 동기화 워커가 창고 시스템 응답 지연 시 같은 SKU를 두 번 차감하는 경합 조건 재현 및 수정',
    'README',
    'A, B, C, D, E, F, G, H, I, J, K, L, M, N, O, P, Q, R, S, T, U, V, W, X, Y, Z and the rest of it',
    '한글과 English가 섞인 아주 긴 제목: mixed scripts should still cut at a sensible place',
    '긴제목'.repeat(80),
    'word '.repeat(48),
    'https://example.com/a/very/long/path/that/has/no/spaces/at/all/and/keeps/going',
  ];
  for (const name of ['demo-en', 'demo-ko', 'dense', 'dense-ko', 'sparse']) for (const r of fixture(name).records) titles.push(r.title);
  for (const title of titles) {
    const full = collapseWhitespace(title);
    const short = makeHeadline(title);
    assert.ok(short.length > 0, title);
    const head = short.endsWith('…') && short !== full ? short.slice(0, -1) : short;
    assert.ok(displayWidth(head) <= HEADLINE_UNITS, `${JSON.stringify(short)}: the head is ${displayWidth(head)} units`);
    assert.ok(full.startsWith(head), `${JSON.stringify(short)} is not the start of the title`);
    assert.ok(!head.endsWith(' '), 'no space in front of the ellipsis');
    if (displayWidth(full) > HEADLINE_UNITS) assert.ok(short.endsWith('…'), `${JSON.stringify(short)} should end in an ellipsis`);
    else assert.equal(short, full);
  }
});

test('the headline of a record is the one the server sent, or the same rule when it sent none', () => {
  assert.equal(headlineOf({ headline: 'Short label', title: 'A much longer title than the label' }), 'Short label');
  assert.equal(headlineOf({ title: 'Ship offline mode' }), 'Ship offline mode');
  assert.equal(headlineOf({ headline: '   ', title: 'People edit the same note on phone and laptop within minutes' }), 'People edit the same note on phone and…');
});

test('every fixture record carries the headline this rule gives', () => {
  for (const name of ['demo-en', 'demo-ko', 'sparse', 'dense', 'dense-ko']) {
    for (const r of fixture(name).records) assert.equal(r.headline, makeHeadline(r.title), `${name} #${r.id}`);
  }
});
