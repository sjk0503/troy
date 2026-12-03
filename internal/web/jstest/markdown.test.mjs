// Port of Tests/TroyMainUITests/MarkdownParserTests.swift, plus rendering checks: a body is
// agent-written text, and nothing in it may ever become markup or a script.

import test from 'node:test';
import assert from 'node:assert/strict';
import { parse, plain, inline, renderMarkdown, safeAddress, maxBlocks, codeChunkLines } from '../assets/js/markdown.js';

function describe(blocks) {
  return blocks.map((block) => {
    switch (block.type) {
      case 'heading': return `h${block.level}:${plain(block.text)}`;
      case 'paragraph': return `p:${plain(block.text)}`;
      case 'listItem': {
        const marker = block.marker.type === 'bullet' ? '•'
          : block.marker.type === 'number' ? `${block.marker.value}.`
            : block.marker.done ? '[x]' : '[ ]';
        return `li${block.depth}:${marker}:${plain(block.text)}`;
      }
      case 'quote': return `quote(${describe(block.blocks).join(' | ')})`;
      case 'code': return `code(${block.language ?? '-'}${block.continued ? '+' : ''}):${block.text}`;
      case 'table': return `table:${JSON.stringify(block.header.map(plain))}:${JSON.stringify(block.rows.map((row) => row.map(plain)))}`;
      default: return 'rule';
    }
  });
}

const blocksOf = (source) => describe(parse(source).blocks);

test('headings', () => {
  assert.deepEqual(
    blocksOf('# One\n## Two\n### Three\n#### Four\n##### Five\n#NoSpace\n## Closed ##'),
    ['h1:One', 'h2:Two', 'h3:Three', 'h4:Four', 'h4:Five', 'p:#NoSpace', 'h2:Closed']);
  assert.deepEqual(blocksOf('# C#'), ['h1:C#']);
  assert.deepEqual(blocksOf('#'), ['h1:']);
});

test('nested lists and numbering', () => {
  assert.deepEqual(
    blocksOf('- a\n  - b\n    - c\n- d\n\n1. x\n2. y\n   - z\n\nbreak\n\n1. 1\n1. 1\n1. 1'),
    ['li0:•:a', 'li1:•:b', 'li2:•:c', 'li0:•:d', 'li0:1.:x', 'li0:2.:y', 'li1:•:z', 'p:break', 'li0:1.:1', 'li0:2.:1', 'li0:3.:1']);
  assert.deepEqual(blocksOf('1) a\n2) b'), ['li0:1.:a', 'li0:2.:b']);
});

test('a list item with a lazy continuation line', () => {
  assert.deepEqual(blocksOf('- first line\n  second line\n- next'), ['li0:•:first line\nsecond line', 'li0:•:next']);
});

test('task items', () => {
  assert.deepEqual(
    blocksOf('- [ ] open\n- [x] done\n* [X] also done\n- [] not a task'),
    ['li0:[ ]:open', 'li0:[x]:done', 'li0:[x]:also done', 'li0:•:[] not a task']);
});

test('fenced code keeps blank lines and leaves Markdown inside alone', () => {
  assert.deepEqual(
    blocksOf('before\n\n```swift\nlet a = 1\n\n# not a heading\n```\nafter'),
    ['p:before', 'code(swift):let a = 1\n\n# not a heading', 'p:after']);
  assert.deepEqual(blocksOf('```\nabc\ndef'), ['code(-):abc\ndef'], 'an unterminated fence runs to the end');
  assert.deepEqual(
    blocksOf('~~~\nx\n~~~\n\n1. step\n   ```sh\n   run it\n   ```\n2. next'),
    ['code(-):x', 'li0:1.:step', 'code(sh):run it', 'li0:2.:next']);
});

test('tables: alignment, ragged rows, escaped pipe', () => {
  const doc = parse('| Name | Qty | Note |\n|:--|:-:|--:|\n| a | 1 | x \\| y |\n| b | 2 |\n| c | 3 | z | extra |\nafter');
  const table = doc.blocks[0];
  assert.equal(table.type, 'table');
  assert.deepEqual(table.header.map(plain), ['Name', 'Qty', 'Note']);
  assert.deepEqual(table.alignments, ['leading', 'center', 'trailing']);
  assert.equal(table.rows.length, 3);
  assert.ok(table.rows.every((row) => row.length === 3), 'rows are normalized');
  assert.equal(plain(table.rows[0][2]), 'x | y');
  assert.equal(plain(table.rows[1][2]), '');
  assert.equal(describe(doc.blocks).at(-1), 'p:after');
  assert.deepEqual(blocksOf('a | b\nc | d'), ['p:a | b\nc | d'], 'pipes without a delimiter row are text');
  assert.deepEqual(blocksOf('| a |\n|---|'), ['table:["a"]:[]']);
});

test('quotes hold blocks', () => {
  assert.deepEqual(blocksOf('> quoted\n> - item\n>\n> more'), ['quote(p:quoted | li0:•:item | p:more)']);
  const deep = blocksOf('> > > > > > deep');
  assert.ok(deep.length > 0 && deep.join('').includes('deep'), 'a deep quote keeps its text');
});

test('rules and hard breaks', () => {
  assert.deepEqual(blocksOf('a  \nb\\\nc\n\n---\n\n* * *'), ['p:a\nb\nc', 'rule', 'rule']);
  assert.deepEqual(blocksOf('---\n---'), ['rule', 'rule']);
});

test('inline styles', () => {
  const text = parse('**bold** *italic* `code` ~~gone~~ [site](https://example.com)').blocks[0].text;
  assert.equal(plain(text), 'bold italic code gone site');
  assert.ok(text.some((run) => run.bold && run.text === 'bold'), 'bold run');
  assert.ok(text.some((run) => run.italic && run.text === 'italic'), 'italic run');
  assert.ok(text.some((run) => run.code && run.text === 'code'), 'code run');
  assert.ok(text.some((run) => run.strike && run.text === 'gone'), 'strikethrough run');
  assert.ok(text.some((run) => run.href === 'https://example.com' && run.text === 'site'), 'link run');
});

test('inline edge cases stay readable', () => {
  assert.equal(plain(inline('snake_case_name and 2 * 3 * 4')), 'snake_case_name and 2 * 3 * 4');
  assert.equal(plain(inline('an unclosed **bold and `code')), 'an unclosed **bold and `code');
  assert.equal(plain(inline('\\*not italic\\*')), '*not italic*');
  assert.deepEqual(inline('***both***'), [{ text: 'both', bold: true, italic: true }]);
  assert.deepEqual(inline('*a **b** c*').map((run) => [run.text, !!run.bold, !!run.italic]),
    [['a ', false, true], ['b', true, true], [' c', false, true]]);
  assert.deepEqual(inline('__굵게__와 _기울임_'), [
    { text: '굵게', bold: true }, { text: '와 ' }, { text: '기울임', italic: true }]);
  // Code keeps what looks like other syntax.
  assert.deepEqual(inline('`a **b** [c](d)`'), [{ text: 'a **b** [c](d)', code: true }]);
  // A bare address becomes a link without its closing punctuation.
  assert.deepEqual(inline('see https://example.com/a?b=1.'), [
    { text: 'see ' }, { text: 'https://example.com/a?b=1', href: 'https://example.com/a?b=1' }, { text: '.' }]);
  assert.deepEqual(inline('<https://example.com>'), [{ text: 'https://example.com', href: 'https://example.com' }]);
  // An image is never loaded: only its description is shown.
  assert.equal(plain(inline('![diagram](https://example.com/a.png)')), 'diagram');
});

test('Korean and English mixed', () => {
  const blocks = blocksOf('# 동기화 설계 Sync design\n\n한국어와 English를 **섞어** 쓴 문장입니다. `토큰` 두 글자.\n\n- 항목 one\n- [x] 완료 two\n\n| 이름 | name |\n|---|---|\n| 결제 | payment |');
  assert.equal(blocks.length, 5);
  assert.equal(blocks[0], 'h1:동기화 설계 Sync design');
  assert.ok(blocks.includes('p:한국어와 English를 섞어 쓴 문장입니다. 토큰 두 글자.'));
  assert.ok(blocks.includes('li0:[x]:완료 two'));
});

test('unknown syntax and hostile input never crash or lose text', () => {
  const odd = ['|', '| a |', '```', '~~~~', '#', '-', '>', '1.', '- [', '***', '<div>x</div>', '[ref]: http://x',
    '![img](a.png)', '\t\t- tab', '\u0000', '---\n---', '| a |\n|---|', '> > > > > > deep', '- ', '1) a\n2) b',
    '[', '[[[[', '[a](', '[a](b', '`', '``a`', '*', '**', '_', '~~', '<', '<<>>', '\\', '[a]()', '![', '](', ')('];
  for (const text of odd) {
    const doc = parse(text);
    assert.equal(doc.hiddenBlocks, 0, `hidden blocks for ${JSON.stringify(text)}`);
  }
  assert.deepEqual(blocksOf('<div>x</div>'), ['p:<div>x</div>'], 'html falls back to text');
  assert.equal(parse('').blocks.length, 0);
  assert.equal(parse('\n\n   \n').blocks.length, 0);
  assert.deepEqual(blocksOf('a\r\nb\r\n\r\nc'), ['p:a\nb', 'p:c'], 'CRLF');
  assert.equal(parse(null).blocks.length, 0);
});

test('very long input is capped and split, quickly', () => {
  let big = '';
  let number = 0;
  while (big.length < 100_000) {
    number += 1;
    big += `## Section ${number}\n\nParagraph with **bold** and \`code\` and a [link](https://example.com/${number}).\n\n- one\n- [ ] two\n  - nested\n\n`;
  }
  let started = Date.now();
  const bigDocument = parse(big);
  assert.equal(bigDocument.blocks.length, maxBlocks, 'a big document is capped');
  assert.ok(bigDocument.hiddenBlocks > 0, 'and says how much is hidden');
  assert.ok(Date.now() - started < 3000, 'big document parse is quick');

  const oneLine = 'word '.repeat(20_000); // 100,000 characters, no newline
  started = Date.now();
  const longDocument = parse(oneLine);
  assert.ok(longDocument.blocks.length > 1, 'a 100,000 character line is split');
  const kept = longDocument.blocks.reduce((total, block) => total + (block.type === 'paragraph' ? plain(block.text).length : 0), 0);
  assert.ok(kept > 99_000, `split paragraphs keep their text: ${kept}`);
  assert.ok(Date.now() - started < 3000, 'long line parse is quick');

  const lines = Array.from({ length: 30_000 }, (_, index) => `line ${index + 1}`);
  const codeDocument = parse('```\n' + lines.join('\n') + '\n```');
  assert.equal(codeDocument.blocks.length + codeDocument.hiddenBlocks, 30_000 / codeChunkLines, 'long code is chunked');

  // Brackets, stars and backticks that never close must not make the scan quadratic.
  for (const hostile of ['['.repeat(50_000), '*a '.repeat(30_000), '`'.repeat(49_999) + ' x', '[a]'.repeat(30_000), '_a '.repeat(30_000)]) {
    started = Date.now();
    parse(hostile);
    assert.ok(Date.now() - started < 3000, `hostile input of ${hostile.length} characters parses quickly`);
  }
});

// MARK: Rendering

/** A stand-in for the DOM that records everything the renderer does. Any HTML sink throws. */
function fakeDocument() {
  const created = [];
  class FakeElement {
    constructor(tag) {
      this.tag = tag;
      this.attributes = {};
      this.children = [];
    }
    setAttribute(name, value) { this.attributes[name] = String(value); }
    getAttribute(name) { return this.attributes[name] ?? null; }
    appendChild(node) { this.children.push(node); return node; }
    set innerHTML(_) { throw new Error('innerHTML must never be used'); }
    set outerHTML(_) { throw new Error('outerHTML must never be used'); }
    insertAdjacentHTML() { throw new Error('insertAdjacentHTML must never be used'); }
  }
  return {
    created,
    createElement(tag) {
      const node = new FakeElement(tag);
      created.push(node);
      return node;
    },
    createTextNode(text) { return { text: String(text) }; },
  };
}

function textOf(node) {
  if ('text' in node) return node.text;
  if (node.tag === 'br') return '\n';
  return node.children.map(textOf).join('');
}

const ALLOWED_TAGS = new Set(['div', 'p', 'h3', 'h4', 'h5', 'h6', 'span', 'strong', 'em', 'del', 'code', 'pre', 'a', 'br',
  'blockquote', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'hr']);
const ALLOWED_ATTRIBUTES = new Set(['class', 'href', 'target', 'rel', 'role', 'aria-label', 'aria-hidden']);

test('script and event handler payloads in a body stay inert text', () => {
  const payloads = [
    '<script>alert(1)</script>',
    '<img src=x onerror=alert(2)>',
    '<a href="javascript:alert(3)" onclick="alert(4)">click</a>',
    '"><svg onload=alert(5)>',
    '<iframe srcdoc="<script>alert(6)</script>"></iframe>',
    '<style>body{display:none}</style>',
    '</div></div><script src=//example.com/x.js></script>',
  ];
  const links = [
    '[click](javascript:alert(7))',
    '[click](JaVaScRiPt:alert(8))',
    '[click](data:text/html,<script>alert(9)</script>)',
    '[click](vbscript:msgbox(10))',
    '![x](javascript:alert(11))',
    '<javascript:alert(12)>',
    '[click]( javascript:alert(13) )',
    '[click](file:///etc/passwd)',
    '[click](//example.com/no-scheme)',
  ];
  const source = [
    ...payloads,
    '',
    '# Heading <script>alert(14)</script>',
    '- item <img src=x onerror=alert(15)>',
    '> quote <svg/onload=alert(16)>',
    '| cell <script>alert(17)</script> | b |\n|---|---|\n| <b onmouseover=alert(18)>x</b> | y |',
    '```html\n<script>alert(19)</script>\n```',
    '`<script>alert(20)</script>`',
    ...links,
    '',
    'A safe [link](https://example.com/?q=a&b=c#frag), an odd [one](https://example.com/?q=<script>) and mail <mailto:me@example.com>.',
  ].join('\n\n');

  const doc = fakeDocument();
  const root = renderMarkdown(source, doc);

  for (const node of doc.created) {
    assert.ok(ALLOWED_TAGS.has(node.tag), `unexpected element <${node.tag}>`);
    for (const [name, value] of Object.entries(node.attributes)) {
      assert.ok(ALLOWED_ATTRIBUTES.has(name), `unexpected attribute ${name}="${value}" on <${node.tag}>`);
      assert.ok(!/^on/i.test(name), `event handler attribute ${name}`);
    }
    if (node.tag === 'a') {
      assert.match(node.attributes.href, /^(https?:\/\/|mailto:)/i, `link address ${node.attributes.href}`);
      assert.equal(node.attributes.target, '_blank');
      assert.equal(node.attributes.rel, 'noopener noreferrer');
    } else {
      assert.equal(node.attributes.href, undefined, `href on <${node.tag}>`);
    }
  }

  // The markup is still there to read, character for character, as text.
  const text = textOf(root);
  for (const payload of payloads) assert.ok(text.includes(payload), `payload kept as text: ${payload}`);
  assert.ok(text.includes('<script>alert(19)</script>'), 'code block text');
  assert.ok(text.includes('<script>alert(20)</script>'), 'inline code text');
  assert.ok(text.includes('<b onmouseover=alert(18)>x</b>'), 'table cell text');

  // Exactly two links are clickable: the web address and the mail address.
  const anchors = doc.created.filter((node) => node.tag === 'a').map((node) => node.attributes.href);
  assert.deepEqual(anchors, ['https://example.com/?q=a&b=c#frag', 'mailto:me@example.com']);
});

test('only web and mail addresses are safe', () => {
  assert.equal(safeAddress('https://example.com'), 'https://example.com');
  assert.equal(safeAddress('  HTTP://example.com/a  '), 'HTTP://example.com/a');
  assert.equal(safeAddress('mailto:me@example.com'), 'mailto:me@example.com');
  for (const bad of ['javascript:alert(1)', ' javascript:alert(1)', 'java\tscript:alert(1)', 'data:text/html,x', 'vbscript:x',
    'file:///etc/passwd', '//example.com', '/relative', 'example.com', '', null, undefined, 'https://exa mple.com', 'blob:x',
    '\u0001javascript:alert(1)', 'https:example.com', 'mailto:']) {
    assert.equal(safeAddress(bad), null, `not safe: ${JSON.stringify(bad)}`);
  }
});

test('rendered structure', () => {
  const doc = fakeDocument();
  const root = renderMarkdown('## Title\n\ntext with **bold**\nsecond line\n\n- [x] done\n- [ ] open\n  1. nested\n\n```js\ncode\n```\n\n---', doc);
  const tags = root.children.map((node) => node.tag);
  assert.deepEqual(tags, ['h4', 'p', 'div', 'div', 'div', 'div', 'hr']);
  assert.equal(root.attributes.class, 'md');
  assert.equal(textOf(root.children[1]), 'text with bold\nsecond line');
  assert.match(root.children[2].attributes.class, /md-li md-d0 md-done/);
  assert.match(root.children[3].attributes.class, /md-li md-d0 md-li-next/);
  assert.match(root.children[4].attributes.class, /md-d1/);
  assert.equal(textOf(root.children[5]), 'jscode');
});
