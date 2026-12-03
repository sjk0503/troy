import test from 'node:test';
import assert from 'node:assert/strict';
import { headline, displayWidth, isWide } from '../dev/headline.mjs';

test('display width counts East Asian wide characters as two', () => {
  assert.equal(displayWidth('abc'), 3);
  assert.equal(displayWidth('결제'), 4);
  assert.equal(displayWidth('SQLite 저장소'), 7 + 6);
  assert.equal(displayWidth('ＡＢ'), 4); // fullwidth Latin
  assert.equal(isWide('가'.codePointAt(0)), true);
  assert.equal(isWide('a'.codePointAt(0)), false);
  assert.equal(isWide('é'.codePointAt(0)), false);
});

test('a title within 44 units is its own headline', () => {
  assert.equal(headline('Ship offline mode'), 'Ship offline mode');
  assert.equal(headline('  Ship   offline\n\tmode  '), 'Ship offline mode');
  assert.equal(headline('a'.repeat(44)), 'a'.repeat(44));
  assert.equal(headline('가'.repeat(22)), '가'.repeat(22));
  // Fits, so a clause break in it changes nothing.
  assert.equal(headline('Benchmark: SQLite against one file per note'), 'Benchmark: SQLite against one file per note');
  assert.equal(headline(''), '');
});

test('a longer title is cut at the first clause break that leaves 12 to 44 units', () => {
  assert.equal(
    headline('Benchmark results for the new search index: p95 latency drops from 180 ms to 45 ms'),
    'Benchmark results for the new search index…');
  assert.equal(
    headline('Rewrite the cart total reducer (moves tax and shipping math to the server)'),
    'Rewrite the cart total reducer…');
  assert.equal(
    headline('Decide the cache key, then the eviction policy; measure both under production load'),
    'Decide the cache key…');
  assert.equal(
    headline('Use integer minor units for money. Floats drift when totals are summed across currencies'),
    'Use integer minor units for money…');
  assert.equal(
    headline('Move session storage to Redis - the in-memory map loses every login on deploy'),
    'Move session storage to Redis…');
  assert.equal(
    headline('결제 웹훅 중복 처리: 같은 이벤트가 두 번 오면 주문이 두 개 생기는 문제'),
    '결제 웹훅 중복 처리…');
});

test('a clause break that leaves too short a head is skipped', () => {
  // "Fix" is 3 units, and the comma comes after unit 44: the last space within 43 units decides.
  assert.equal(
    headline('Fix: the cart total drifts from the order total when a coupon is removed, again'),
    'Fix: the cart total drifts from the order…');
  // The second break is usable.
  assert.equal(
    headline('API: rate limit the search endpoint, because the crawler takes it down every night'),
    'API: rate limit the search endpoint…');
});

test('without a clause break the cut is the last space within 43 units', () => {
  const cut = headline('Investigate why the product search latency doubles when facets exceed twenty');
  assert.equal(cut, 'Investigate why the product search latency…');
  assert.ok(displayWidth(cut) <= 44);
  assert.equal(
    headline('결제 승인 후 웹훅이 두 번 도착할 때 주문이 중복 생성되는 문제 수정 (idempotency key 적용)'),
    '결제 승인 후 웹훅이 두 번 도착할 때 주문이…');
});

test('one unbroken run is cut to 43 units', () => {
  assert.equal(headline('x'.repeat(60)), 'x'.repeat(43) + '…');
  assert.equal(headline('가'.repeat(30)), '가'.repeat(21) + '…');
});

test('a combining mark is never separated from its base character', () => {
  const title = 'a'.repeat(42) + 'e\u0301' + 'b'.repeat(10);
  assert.equal(headline(title), 'a'.repeat(42) + '…');
});

test('headlines never exceed 44 units plus the ellipsis', () => {
  const titles = [
    'Checkout: move tax calculation to the server so the cart total cannot drift from the order total',
    '재고 동기화 워커가 창고 시스템 응답 지연 시 같은 SKU를 두 번 차감하는 경합 조건 재현 및 수정',
    'README',
    'A, B, C, D, E, F, G, H, I, J, K, L, M, N, O, P, Q, R, S, T, U, V, W, X, Y, Z and the rest of it',
    '한글과 English가 섞인 아주 긴 제목: mixed scripts should still cut at a sensible place',
  ];
  for (const title of titles) {
    const short = headline(title);
    assert.ok(displayWidth(short.replace(/…$/, '')) <= 44, `${short} is too wide`);
    assert.ok(short.length > 0);
    if (displayWidth(title) > 44) assert.ok(short.endsWith('…'), `${short} should end in an ellipsis`);
  }
});

test('a hard cut keeps a joined emoji whole and never ends in a joiner', () => {
  // Four people joined by zero width joiners: 11 units, drawn as one picture.
  const family = '\u{1F469}‍\u{1F469}‍\u{1F467}‍\u{1F466}';
  assert.equal(headline(family.repeat(12)), family.repeat(3) + '…');
  // A skin tone stays with its hand, a Hangul syllable written as three parts stays together.
  const hand = '\u{1F44D}\u{1F3FD}';
  assert.equal(headline(hand.repeat(30)), hand.repeat(10) + '…');
  const syllable = '각';
  assert.equal(headline(syllable.repeat(30)), syllable.repeat(10) + '…');
});
