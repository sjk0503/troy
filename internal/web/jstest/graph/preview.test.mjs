import test from 'node:test';
import assert from 'node:assert/strict';

import { plainPreview } from '../../assets/js/graph/preview.js';

test('task lists read as plain items', () => {
  assert.equal(
    plainPreview('- [x] `webhook_events` table with a unique event id - [ ] insert first, handle only when the insert succeeds'),
    'webhook_events table with a unique event id; insert first, handle only when the insert succeeds',
  );
  assert.equal(plainPreview('* [ ] one * [X] two'), 'one; two');
  assert.equal(plainPreview('The page shows it. - POST /totals returns lines'), 'The page shows it. POST /totals returns lines', 'no separator after a finished sentence');
});

test('list markers, headings and quotes go', () => {
  assert.equal(plainPreview('- first - second'), 'first; second');
  assert.equal(plainPreview('1. first step'), 'first step');
  assert.equal(plainPreview('## Plan Move the tax rule to the server'), 'Plan Move the tax rule to the server', 'where a heading ends is lost on one line');
  assert.equal(plainPreview('Context: ## Plan do it'), 'Context; Plan do it');
  assert.equal(plainPreview('> quoted words'), 'quoted words');
  assert.equal(plainPreview('## 계획 - 세금 계산을 서버로 옮긴다'), '계획; 세금 계산을 서버로 옮긴다');
});

test('code marks, emphasis and links keep their words', () => {
  assert.equal(plainPreview('Use `make test` and **always** run *both* suites'), 'Use make test and always run both suites');
  assert.equal(plainPreview('See [the guide](https://example.com/guide) and ![chart](a.png)'), 'See the guide and chart');
  assert.equal(plainPreview('```go fmt.Println() ```'), 'fmt.Println()');
  assert.equal(plainPreview('__strong__ and _soft_ and ~~old~~'), 'strong and soft and old');
});

test('plain text is left as it is', () => {
  const samples = [
    'The client keeps sending line items; the server recomputes the totals.',
    'Depends on #12 and #140, not on #3',
    'snake_case_name and file_name.go stay intact',
    '2 * 3 = 6 and a*b',
    '결제 웹훅 중복 처리: 이벤트 id로 한 번만 처리한다',
  ];
  for (const s of samples) assert.equal(plainPreview(s), s);
  assert.equal(plainPreview(''), '');
  assert.equal(plainPreview(null), '');
  assert.equal(plainPreview('  spaced \n out  '), 'spaced out');
});
