import test from 'node:test';
import assert from 'node:assert/strict';
import { age, ago, lasting, formatAge, day, timestamp, count, codePoints, homeRelative, baseName, middleEllipsis, agentParts, displayWidth } from '../assets/js/format.js';
import { detectLanguage, endsInConsonant, withParticle, particle, plural, L, setLanguage, language } from '../assets/js/i18n.js';

const NOW = Date.UTC(2026, 11, 2, 12, 0, 0); // 2 December 2026, noon
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

test('ages in English', () => {
  const at = (elapsed) => age(NOW - elapsed, NOW, 'en', 'UTC');
  assert.equal(at(0), 'now');
  assert.equal(at(59_000), 'now');
  assert.equal(at(MINUTE), '1m');
  assert.equal(at(5 * MINUTE + 30_000), '5m');
  assert.equal(at(59 * MINUTE), '59m');
  assert.equal(at(HOUR), '1h');
  assert.equal(at(2 * HOUR + 59 * MINUTE), '2h');
  assert.equal(at(23 * HOUR), '23h');
  assert.equal(at(DAY), '1d');
  assert.equal(at(3 * DAY), '3d');
  assert.equal(at(13 * DAY), '13d');
  assert.equal(at(14 * DAY), '2w');
  assert.equal(at(59 * DAY), '8w');
  assert.equal(at(60 * DAY), 'Oct 3');
  assert.equal(at(400 * DAY), 'Oct 28, 2025');
  // A clock that is a little behind never shows a negative age.
  assert.equal(age(NOW + 5000, NOW, 'en', 'UTC'), 'now');
});

test('ages in Korean', () => {
  const at = (elapsed) => age(NOW - elapsed, NOW, 'ko', 'UTC');
  assert.equal(at(0), '방금');
  assert.equal(at(5 * MINUTE), '5분');
  assert.equal(at(2 * HOUR), '2시간');
  assert.equal(at(3 * DAY), '3일');
  assert.equal(at(21 * DAY), '3주');
  assert.equal(at(60 * DAY), '10월 3일');
  assert.equal(at(400 * DAY), '2025년 10월 28일');
});

test('ages as phrases', () => {
  assert.equal(ago(NOW - 10_000, NOW, 'en', 'UTC'), 'just now');
  assert.equal(ago(NOW - 5 * MINUTE, NOW, 'en', 'UTC'), '5m ago');
  assert.equal(ago(NOW - 3 * DAY, NOW, 'en', 'UTC'), '3d ago');
  assert.equal(ago(NOW - 90 * DAY, NOW, 'en', 'UTC'), 'Sep 3');
  assert.equal(ago(NOW - 10_000, NOW, 'ko', 'UTC'), '방금');
  assert.equal(ago(NOW - 5 * MINUTE, NOW, 'ko', 'UTC'), '5분 전');
  assert.equal(ago(NOW - 2 * HOUR, NOW, 'ko', 'UTC'), '2시간 전');

  assert.equal(lasting(NOW - 20_000, NOW, 'en', 'UTC'), 'just started');
  assert.equal(lasting(NOW - 2 * HOUR, NOW, 'en', 'UTC'), 'for 2h');
  assert.equal(lasting(NOW - 3 * DAY, NOW, 'en', 'UTC'), 'for 3d');
  assert.equal(lasting(NOW - 20_000, NOW, 'ko', 'UTC'), '방금 시작');
  assert.equal(lasting(NOW - 40 * MINUTE, NOW, 'ko', 'UTC'), '40분째');
  assert.equal(lasting(NOW - 3 * DAY, NOW, 'ko', 'UTC'), '3일째');
  assert.equal(lasting(NOW - 90 * DAY, NOW, 'en', 'UTC'), 'since Sep 3');
});

test('the graph gets an age from a moment or from a span', () => {
  assert.equal(formatAge(NOW - 2 * HOUR, NOW, 'en'), '2h', 'a moment in time');
  assert.equal(formatAge(2 * HOUR, NOW, 'en'), '2h', 'a span');
  assert.equal(formatAge(40 * MINUTE, NOW, 'ko'), '40분');
  assert.equal(formatAge(0, NOW, 'en'), 'now');
  assert.equal(formatAge(NaN, NOW, 'en'), '');
  assert.equal(formatAge(undefined, NOW, 'en'), '');
});

test('dates and numbers', () => {
  assert.equal(day(Date.UTC(2026, 10, 24), NOW, 'en', 'UTC'), 'Nov 24');
  assert.equal(day(Date.UTC(2026, 10, 24), NOW, 'ko', 'UTC'), '11월 24일');
  assert.equal(day(Date.UTC(2025, 0, 5), NOW, 'en', 'UTC'), 'Jan 5, 2025');
  assert.match(timestamp(Date.UTC(2026, 10, 24, 15, 4), 'en', 'UTC'), /^Nov 24, 2026, 3:04\sPM$/);
  assert.match(timestamp(Date.UTC(2026, 10, 24, 15, 4), 'ko', 'UTC'), /^2026\. 11\. 24\. 오후 3:04$/);
  assert.equal(count(12345, 'en'), '12,345');
  assert.equal(count(12345, 'ko'), '12,345');
  assert.equal(codePoints('abc'), 3);
  assert.equal(codePoints('결제 ok'), 5);
  assert.equal(codePoints('a😀b'), 3);
});

test('paths', () => {
  assert.equal(homeRelative('/Users/me/dev/shop'), '~/dev/shop');
  assert.equal(homeRelative('/home/me/dev/shop'), '~/dev/shop');
  assert.equal(homeRelative('C:\\Users\\me\\dev\\shop'), '~\\dev\\shop');
  assert.equal(homeRelative('/Users/me'), '~');
  assert.equal(homeRelative('/Volumes/work/shop'), '/Volumes/work/shop');
  assert.equal(homeRelative('/Usersx/me/dev'), '/Usersx/me/dev');
  assert.equal(homeRelative(''), '');
  assert.equal(baseName('/Users/me/dev/shop'), 'shop');
  assert.equal(baseName('C:\\Users\\me\\dev\\shop\\'), 'shop');
  assert.equal(baseName('App/Sync/ConflictResolver.swift'), 'ConflictResolver.swift');
  assert.equal(middleEllipsis('short.txt', 20), 'short.txt');
  const cut = middleEllipsis('App/Sync/Engine/Conflicts/ConflictResolver.swift', 30);
  assert.equal(Array.from(cut).length, 30);
  assert.ok(cut.startsWith('App/Sync/') && cut.endsWith('Resolver.swift') && cut.includes('…'));
});

test('agent labels', () => {
  assert.deepEqual(agentParts('claude-code/a3f'), { client: 'claude-code', session: 'a3f', isPerson: false });
  assert.deepEqual(agentParts('codex'), { client: 'codex', session: '', isPerson: false });
  assert.deepEqual(agentParts('app'), { client: 'app', session: '', isPerson: true });
  assert.deepEqual(agentParts(null), { client: '', session: '', isPerson: false });
  assert.deepEqual(agentParts('team/sub/x'), { client: 'team', session: 'sub/x', isPerson: false });
});

test('language follows the browser unless one was chosen', () => {
  assert.equal(detectLanguage(['ko-KR', 'en-US']), 'ko');
  assert.equal(detectLanguage(['ko']), 'ko');
  assert.equal(detectLanguage(['en-US', 'ko']), 'en');
  assert.equal(detectLanguage(['ja-JP']), 'en');
  assert.equal(detectLanguage([]), 'en');
  assert.equal(detectLanguage(undefined), 'en');
  setLanguage('ko');
  assert.equal(language(), 'ko');
  assert.equal(L('Records', '기록'), '기록');
  setLanguage('en');
  assert.equal(L('Records', '기록'), 'Records');
  assert.equal(plural(1, 'record'), '1 record');
  assert.equal(plural(3, 'record'), '3 records');
  assert.equal(plural(2, 'entry', 'entries'), '2 entries');
});

test('Korean particles follow the last sound', () => {
  assert.equal(withParticle('기록', '이', '가'), '기록이');
  assert.equal(withParticle('메모', '이', '가'), '메모가');
  assert.equal(withParticle('동기화 엔진', '을', '를'), '동기화 엔진을');
  assert.equal(withParticle('codex/7c1', '이', '가'), 'codex/7c1이', 'digits are read in Korean: 1 is "일"');
  assert.equal(withParticle('#42', '이', '가'), '#42가', '2 is "이"');
  assert.equal(withParticle('Mango', '과', '와'), 'Mango와');
  assert.equal(particle('plan', '은', '는'), '은');
  assert.equal(particle('king', '은', '는'), '은');
  assert.equal(particle('data', '은', '는'), '는');
  assert.equal(endsInConsonant('“결정”'), true, 'trailing punctuation is skipped');
  assert.equal(endsInConsonant(''), false);
});

test('display width counts a wide character as two', () => {
  assert.equal(displayWidth('sync'), 4);
  assert.equal(displayWidth('동기화'), 6);
  assert.equal(displayWidth('재고 sync'), 9);
  assert.equal(displayWidth('ＡＢ'), 4, 'fullwidth forms are wide');
  assert.equal(displayWidth(''), 0);
  assert.equal(displayWidth(null), 0);
});
