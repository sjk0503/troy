// A small Markdown parser and renderer for record bodies.
//
// Record bodies are written by AI agents, so they are untrusted text. The parser turns a body
// into a tree of plain data; the renderer builds DOM nodes from that tree with createElement,
// createTextNode and setAttribute only. Nothing a body contains is ever parsed as HTML, and a
// link becomes clickable only when its address is http, https or mailto.
//
// Supported blocks: headings, paragraphs, bullet / numbered / task lists (nesting by
// indentation), block quotes, fenced code, tables, horizontal rules. Everything else is a
// paragraph of plain text. Inline: bold, italic, code, strikethrough and links.

import { L } from './i18n.js';

/** Blocks rendered at most. A list item or a code chunk counts as one. */
export const maxBlocks = 600;
/** Longest code block kept in one piece, in lines. */
export const codeChunkLines = 250;
/** Longest paragraph kept in one piece; longer ones are split so layout stays quick. */
const paragraphChunk = 3000;
const maxQuoteDepth = 4;

// MARK: Parsing

/**
 * @param {string} source
 * @returns {{ blocks: object[], hiddenBlocks: number }}
 */
export function parse(source) {
  const lines = String(source ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n');
  const blocks = parseBlocks(lines, 0);
  if (blocks.length > maxBlocks) {
    return { blocks: blocks.slice(0, maxBlocks), hiddenBlocks: blocks.length - maxBlocks };
  }
  return { blocks, hiddenBlocks: 0 };
}

/** The text of inline runs without their styles. */
export function plain(runs) {
  let text = '';
  for (const run of runs) text += run.text;
  return text;
}

// Line classification

const EDGE_SPACE = /^[\t\p{Zs}]+|[\t\p{Zs}]+$/gu;

function trimmed(line) {
  return line.replace(EDGE_SPACE, '');
}

function indentWidth(line) {
  let width = 0;
  for (let i = 0; i < line.length; i += 1) {
    const character = line[i];
    if (character === ' ') width += 1;
    else if (character === '\t') width += 4;
    else break;
  }
  return width;
}

function isBlank(line) {
  for (let i = 0; i < line.length; i += 1) {
    if (line[i] !== ' ' && line[i] !== '\t') return false;
  }
  return true;
}

function fence(line) {
  const indent = indentWidth(line);
  const body = trimmed(line);
  const first = body[0];
  if (first !== '`' && first !== '~') return null;
  let length = 0;
  while (body[length] === first) length += 1;
  if (length < 3) return null;
  const info = trimmed(body.slice(length));
  // A backtick fence's info string may not contain a backtick: that is inline code.
  if (first === '`' && info.includes('`')) return null;
  return { character: first, length, info, indent };
}

function closes(line, open) {
  const body = trimmed(line);
  if (body[0] !== open.character) return false;
  let run = 0;
  while (body[run] === open.character) run += 1;
  if (run < open.length) return false;
  for (let i = run; i < body.length; i += 1) {
    if (body[i] !== ' ') return false;
  }
  return true;
}

function heading(line) {
  if (indentWidth(line) >= 4) return null;
  const body = trimmed(line);
  let hashes = 0;
  while (body[hashes] === '#') hashes += 1;
  if (hashes < 1 || hashes > 6) return null;
  const rest = body.slice(hashes);
  if (rest !== '' && rest[0] !== ' ' && rest[0] !== '\t') return null;
  let text = trimmed(rest);
  // Closing sequence: "## Title ##".
  if (text.endsWith('#')) {
    const stripped = text.replace(/^#+|#+$/g, '');
    if (stripped === '') text = '';
    else if (stripped.endsWith(' ')) text = trimmed(stripped);
  }
  return { level: Math.min(hashes, 4), text };
}

function isRule(line) {
  if (indentWidth(line) >= 4) return false;
  const body = line.replace(/[ \t]/g, '');
  if (body.length < 3) return false;
  const first = body[0];
  if (first !== '-' && first !== '*' && first !== '_') return false;
  for (let i = 1; i < body.length; i += 1) {
    if (body[i] !== first) return false;
  }
  return true;
}

function isDigit(character) {
  return character >= '0' && character <= '9';
}

function listLine(line) {
  const indent = indentWidth(line);
  const body = trimmed(line);
  if (body === '') return null;
  const first = body[0];
  let rest;
  let marker;
  if (first === '-' || first === '*' || first === '+') {
    rest = body.slice(1);
    if (rest !== '' && rest[0] !== ' ' && rest[0] !== '\t') return null;
    marker = { type: 'bullet' };
  } else if (isDigit(first)) {
    let digits = 0;
    while (digits < body.length && isDigit(body[digits])) digits += 1;
    if (digits > 9) return null;
    const delimiter = body[digits];
    if (delimiter !== '.' && delimiter !== ')') return null;
    rest = body.slice(digits + 1);
    if (rest !== '' && rest[0] !== ' ' && rest[0] !== '\t') return null;
    marker = { type: 'number', value: parseInt(body.slice(0, digits), 10) };
  } else {
    return null;
  }
  let text = trimmed(rest);
  if (marker.type === 'bullet' && (text.startsWith('[ ]') || text.startsWith('[x]') || text.startsWith('[X]'))) {
    const after = text.slice(3);
    if (after === '' || after[0] === ' ') {
      marker = { type: 'task', done: text[1] !== ' ' };
      text = trimmed(after);
    }
  }
  return { indent, marker, text };
}

function tableCells(line) {
  if (!line.includes('|')) return null;
  let body = trimmed(line);
  if (body.startsWith('|')) body = body.slice(1);
  if (body.endsWith('|') && !body.endsWith('\\|')) body = body.slice(0, -1);
  const cells = [];
  let current = '';
  let escaped = false;
  let inCode = false;
  for (const character of body) {
    if (escaped) {
      current += character;
      escaped = false;
    } else if (character === '\\') {
      current += character;
      escaped = true;
    } else if (character === '`') {
      inCode = !inCode;
      current += character;
    } else if (character === '|' && !inCode) {
      cells.push(trimmed(current));
      current = '';
    } else {
      current += character;
    }
  }
  cells.push(trimmed(current));
  return cells.map((cell) => cell.split('\\|').join('|'));
}

function delimiterRow(line) {
  const cells = tableCells(line);
  if (!cells || cells.length === 0) return null;
  const result = [];
  for (const cell of cells) {
    if (cell === '') return null;
    const core = cell.replace(/^:+|:+$/g, '');
    if (core === '' || !/^-+$/.test(core)) return null;
    const left = cell.startsWith(':');
    const right = cell.endsWith(':');
    result.push(left && right ? 'center' : right ? 'trailing' : 'leading');
  }
  return result;
}

/** True when `lines[index]` starts a block that ends a running paragraph. */
function startsBlock(lines, index) {
  const line = lines[index];
  if (heading(line) || fence(line) || isRule(line) || listLine(line)) return true;
  if (trimmed(line).startsWith('>')) return true;
  if (index + 1 < lines.length && line.includes('|') && delimiterRow(lines[index + 1])) return true;
  return false;
}

/**
 * Every newline in a paragraph is shown as a line break, so a backslash or two spaces at the
 * end of a line (the Markdown hard break) are dropped rather than printed.
 */
function hardBreaks(text) {
  return text
    .split('\n')
    .map((line) => (line.endsWith('\\') ? line.slice(0, -1) : line).replace(/ +$/, ''))
    .join('\n');
}

function dedent(line, width) {
  let index = 0;
  while (index < width && index < line.length && line[index] === ' ') index += 1;
  return line.slice(index);
}

function isLowSurrogate(unit) {
  return unit >= 0xdc00 && unit <= 0xdfff;
}

// Blocks

function parseBlocks(lines, quoteDepth) {
  const blocks = [];
  let index = 0;
  // Nesting state for list items: indentation of each open level and counters for numbered levels.
  let levels = [];
  let counters = [];
  const resetLists = () => {
    levels = [];
    counters = [];
  };

  const appendParagraph = (text) => {
    let rest = text;
    while (rest.length > paragraphChunk) {
      let cut = paragraphChunk;
      if (isLowSurrogate(rest.charCodeAt(cut))) cut -= 1;
      const head = rest.slice(0, cut);
      const space = Math.max(head.lastIndexOf('\n'), head.lastIndexOf(' '));
      if (space > 0) cut = space + 1;
      const piece = rest.slice(0, cut).trim();
      if (piece !== '') blocks.push({ type: 'paragraph', text: inline(piece) });
      rest = rest.slice(cut);
    }
    const tail = rest.trim();
    if (tail !== '') blocks.push({ type: 'paragraph', text: inline(tail) });
  };

  const appendCode = (language, code, indent) => {
    if (code.length === 0) {
      blocks.push({ type: 'code', language, text: '', continued: false, indent });
      return;
    }
    for (let start = 0; start < code.length; start += codeChunkLines) {
      const end = Math.min(start + codeChunkLines, code.length);
      blocks.push({ type: 'code', language, text: code.slice(start, end).join('\n'), continued: start > 0, indent });
    }
  };

  while (index < lines.length) {
    const line = lines[index];

    if (isBlank(line)) {
      index += 1;
      continue;
    }

    // Fenced code, possibly indented inside a list item.
    const open = fence(line);
    if (open) {
      const code = [];
      index += 1;
      while (index < lines.length && !closes(lines[index], open)) {
        code.push(dedent(lines[index], open.indent));
        index += 1;
      }
      if (index < lines.length) index += 1; // the closing fence; an unterminated fence runs to the end
      const language = open.info.split(' ').filter(Boolean)[0] ?? null;
      appendCode(language, code, open.indent > 0 && levels.length > 0 ? open.indent : 0);
      if (open.indent === 0 || levels.length === 0) resetLists();
      continue;
    }

    const title = heading(line);
    if (title) {
      blocks.push({ type: 'heading', level: title.level, text: inline(title.text) });
      resetLists();
      index += 1;
      continue;
    }

    if (isRule(line)) {
      blocks.push({ type: 'rule' });
      resetLists();
      index += 1;
      continue;
    }

    if (trimmed(line).startsWith('>')) {
      const inner = [];
      while (index < lines.length && trimmed(lines[index]).startsWith('>')) {
        let body = trimmed(lines[index]).slice(1);
        if (body[0] === ' ') body = body.slice(1);
        inner.push(body);
        index += 1;
      }
      if (quoteDepth >= maxQuoteDepth) {
        appendParagraph(inner.join('\n'));
      } else {
        blocks.push({ type: 'quote', blocks: parseBlocks(inner, quoteDepth + 1) });
      }
      resetLists();
      continue;
    }

    if (index + 1 < lines.length && line.includes('|')) {
      const alignments = delimiterRow(lines[index + 1]);
      const headerCells = alignments ? tableCells(line) : null;
      if (alignments && headerCells && headerCells.length === alignments.length) {
        const rows = [];
        index += 2;
        while (index < lines.length && !isBlank(lines[index]) && lines[index].includes('|') && !fence(lines[index])) {
          let cells = tableCells(lines[index]) ?? [];
          if (cells.length > alignments.length) cells = cells.slice(0, alignments.length);
          while (cells.length < alignments.length) cells.push('');
          rows.push(cells.map(inline));
          index += 1;
        }
        blocks.push({ type: 'table', header: headerCells.map(inline), alignments, rows });
        resetLists();
        continue;
      }
    }

    const item = listLine(line);
    if (item) {
      // Find this item's depth from its indentation.
      while (levels.length > 0 && levels[levels.length - 1] > item.indent) {
        levels.pop();
        counters.pop();
      }
      if (levels[levels.length - 1] !== item.indent) {
        levels.push(item.indent);
        counters.push(null);
      }
      const depth = levels.length - 1;
      let marker = item.marker;
      if (marker.type === 'number') {
        const next = counters[depth] == null ? marker.value : counters[depth] + 1;
        counters[depth] = next;
        marker = { type: 'number', value: next };
      } else {
        counters[depth] = null;
      }
      let text = item.text;
      index += 1;
      // Continuation lines: indented deeper than the marker, or lazy text that starts no block.
      while (index < lines.length && !isBlank(lines[index])) {
        const next = lines[index];
        if (listLine(next) || fence(next) || heading(next) || isRule(next)) break;
        if (!(indentWidth(next) > item.indent) && startsBlock(lines, index)) break;
        text += '\n' + trimmed(next);
        index += 1;
      }
      blocks.push({ type: 'listItem', depth: Math.min(depth, 6), marker, text: inline(hardBreaks(text)) });
      continue;
    }

    // Paragraph: runs until a blank line or the start of another block.
    resetLists();
    const paragraph = [trimmed(line)];
    index += 1;
    while (index < lines.length && !isBlank(lines[index]) && !startsBlock(lines, index)) {
      paragraph.push(trimmed(lines[index]));
      index += 1;
    }
    appendParagraph(hardBreaks(paragraph.join('\n')));
  }
  return blocks;
}

// MARK: Inline

const PUNCTUATION = '!"#$%&\'()*+,-./:;<=>?@[\\]^_`{|}~';
const SAFE_ADDRESS = /^(?:https?:\/\/|mailto:)[^\s<>]+$/i;

/** The address when a link may leave the app, or null: only web and mail links do. */
export function safeAddress(address) {
  const text = String(address ?? '').trim();
  return SAFE_ADDRESS.test(text) ? text : null;
}

function isSpace(character) {
  return character === undefined || /\s/u.test(character);
}

/**
 * True where an underscore may open or close emphasis: anywhere except next to an ASCII
 * letter or digit, so snake_case stays as it is while "__굵게__와" works.
 */
function isWordBoundary(character) {
  return character === undefined || !/[A-Za-z0-9]/.test(character);
}

/**
 * Bold, italic, inline code, links and strikethrough as a flat list of styled runs.
 * Never fails: syntax that does not close stays plain text.
 *
 * @param {string} text
 * @returns {{ text: string, bold?: boolean, italic?: boolean, code?: boolean, strike?: boolean, href?: string }[]}
 */
export function inline(text) {
  const out = [];
  scan(String(text), {}, out, 0);
  // Join neighbours that ended up with the same style.
  const merged = [];
  for (const run of out) {
    const last = merged[merged.length - 1];
    if (last && sameStyle(last, run)) last.text += run.text;
    else merged.push(run);
  }
  return merged;
}

function sameStyle(a, b) {
  return !!a.bold === !!b.bold && !!a.italic === !!b.italic && !!a.code === !!b.code &&
    !!a.strike === !!b.strike && (a.href ?? null) === (b.href ?? null);
}

function scan(text, style, out, depth) {
  let buffer = '';
  const flush = () => {
    if (buffer !== '') {
      out.push({ ...style, text: buffer });
      buffer = '';
    }
  };
  // A closer that was not found once is not there for a later opener either.
  const missing = new Set();
  let i = 0;

  while (i < text.length) {
    const character = text[i];

    if (character === '\\' && i + 1 < text.length && PUNCTUATION.includes(text[i + 1])) {
      buffer += text[i + 1];
      i += 2;
      continue;
    }

    if (character === '`') {
      let run = 1;
      while (text[i + run] === '`') run += 1;
      const close = missing.has('`' + run) ? -1 : backtickRun(text, i + run, run);
      if (close >= 0) {
        flush();
        let code = text.slice(i + run, close).replace(/\n/g, ' ');
        if (code.length > 2 && code.startsWith(' ') && code.endsWith(' ') && code.trim() !== '') code = code.slice(1, -1);
        out.push({ ...style, code: true, text: code });
        i = close + run;
        continue;
      }
      missing.add('`' + run);
      buffer += text.slice(i, i + run);
      i += run;
      continue;
    }

    if ((character === '[' || (character === '!' && text[i + 1] === '[')) && depth < 6) {
      const start = character === '!' ? i + 1 : i;
      const link = missing.has(']') ? null : linkAt(text, start, missing);
      if (link) {
        flush();
        const href = style.href ?? safeAddress(link.address) ?? undefined;
        const inner = href ? { ...style, href } : style;
        // An image is never loaded: it is shown as its description.
        if (character === '!') out.push({ ...inner, text: link.label });
        else scan(link.label, inner, out, depth + 1);
        i = link.end;
        continue;
      }
    }

    if (character === '<') {
      const match = /^<((?:https?:\/\/|mailto:)[^\s<>]+)>/i.exec(text.slice(i, i + 2100));
      if (match) {
        flush();
        out.push({ ...style, href: style.href ?? match[1], text: match[1].replace(/^mailto:/i, '') });
        i += match[0].length;
        continue;
      }
    }

    if ((character === 'h' || character === 'H') && !style.href && isWordBoundary(text[i - 1])) {
      const match = /^https?:\/\/[^\s<>]+/i.exec(text.slice(i, i + 2100));
      if (match) {
        let address = match[0];
        // Punctuation that ends the sentence is not part of the address.
        while (/[.,;:!?'"]$/.test(address) || (address.endsWith(')') && !address.includes('('))) {
          address = address.slice(0, -1);
        }
        if (address.length > 'https://'.length) {
          flush();
          out.push({ ...style, href: address, text: address });
          i += address.length;
          continue;
        }
      }
    }

    if (character === '*' || character === '_' || character === '~') {
      let run = 1;
      while (text[i + run] === character) run += 1;
      const before = text[i - 1];
      const after = text[i + run];
      const opens = !isSpace(after) && (character !== '_' || isWordBoundary(before));
      let used = false;
      if (opens && depth < 12) {
        // A run opens as a whole or not at all: "__a_" is not half an emphasis.
        const sizes = character === '~' ? (run === 2 ? [2] : []) : run <= 3 ? [run] : [];
        for (const size of sizes) {
          const key = character + size;
          if (missing.has(key)) continue;
          const openEnd = i + run;
          const close = closerAt(text, openEnd, character, size);
          if (close < 0) {
            missing.add(key);
            continue;
          }
          const inner = text.slice(openEnd, close);
          // What is left of a longer run stays in front as plain characters.
          buffer += text.slice(i, i + run - size);
          flush();
          const next = { ...style };
          if (character === '~') next.strike = true;
          else if (size === 3) {
            next.bold = true;
            next.italic = true;
          } else if (size === 2) next.bold = true;
          else next.italic = true;
          scan(inner, next, out, depth + 1);
          i = close + size;
          used = true;
          break;
        }
      }
      if (used) continue;
      buffer += text.slice(i, i + run);
      i += run;
      continue;
    }

    buffer += character;
    i += 1;
  }
  flush();
}

/** Index of the next run of exactly `length` backticks at or after `from`, or -1. */
function backtickRun(text, from, length) {
  let i = from;
  while (i < text.length) {
    if (text[i] !== '`') {
      i += 1;
      continue;
    }
    let run = 1;
    while (text[i + run] === '`') run += 1;
    if (run === length) return i;
    i += run;
  }
  return -1;
}

/**
 * Index where a closing run of `size` delimiter characters starts, or -1.
 * Code spans and escaped characters between are skipped.
 */
function closerAt(text, from, character, size) {
  let i = from;
  while (i < text.length) {
    const current = text[i];
    if (current === '\\') {
      i += 2;
      continue;
    }
    if (current === '`') {
      let run = 1;
      while (text[i + run] === '`') run += 1;
      const close = backtickRun(text, i + run, run);
      i = close >= 0 ? close + run : i + run;
      continue;
    }
    if (current !== character) {
      i += 1;
      continue;
    }
    let run = 1;
    while (text[i + run] === character) run += 1;
    const before = text[i - 1];
    const after = text[i + run];
    const canClose = i > from && !isSpace(before) && (character !== '_' || isWordBoundary(after));
    // A single delimiter is not closed by a doubled one; a longer run closes with its last characters.
    if (canClose && (size === 1 ? run === 1 || run === 3 : run >= size)) return i + run - size;
    i += run;
  }
  return -1;
}

/** `[label](address "title")` starting at the bracket at `start`, or null. */
function linkAt(text, start, missing) {
  let depth = 0;
  let close = -1;
  const limit = Math.min(text.length, start + 2000);
  for (let i = start; i < limit; i += 1) {
    const character = text[i];
    if (character === '\\') {
      i += 1;
    } else if (character === '`') {
      let run = 1;
      while (text[i + run] === '`') run += 1;
      const end = backtickRun(text, i + run, run);
      i = end >= 0 ? end + run - 1 : i + run - 1;
    } else if (character === '[') {
      depth += 1;
    } else if (character === ']') {
      depth -= 1;
      if (depth === 0) {
        close = i;
        break;
      }
    }
  }
  if (close < 0) {
    if (limit === text.length) missing.add(']');
    return null;
  }
  if (text[close + 1] !== '(') return null;
  let i = close + 2;
  while (text[i] === ' ') i += 1;
  let address = '';
  if (text[i] === '<') {
    const end = text.indexOf('>', i);
    if (end < 0) return null;
    address = text.slice(i + 1, end);
    i = end + 1;
  } else {
    let parens = 0;
    const from = i;
    while (i < text.length) {
      const character = text[i];
      if (character === '\\') {
        i += 2;
        continue;
      }
      if (character === ' ' || character === '\n') break;
      if (character === '(') parens += 1;
      if (character === ')') {
        if (parens === 0) break;
        parens -= 1;
      }
      i += 1;
    }
    address = text.slice(from, i);
  }
  while (text[i] === ' ' || text[i] === '\n') i += 1;
  // An optional title in quotes is read past and not shown.
  if (text[i] === '"' || text[i] === "'") {
    const quote = text[i];
    const end = text.indexOf(quote, i + 1);
    if (end < 0) return null;
    i = end + 1;
    while (text[i] === ' ') i += 1;
  }
  if (text[i] !== ')') return null;
  const label = text.slice(start + 1, close);
  if (label === '') return null;
  return { label, address, end: i + 1 };
}

// MARK: Rendering

const BULLETS = ['•', '◦', '▪'];

/**
 * The body as DOM nodes. Uses only createElement, createTextNode, setAttribute and
 * appendChild, so every character of the source ends up in a text node or nowhere.
 *
 * @param {string} source
 * @param {Document} doc
 * @returns {HTMLElement}
 */
export function renderMarkdown(source, doc = globalThis.document) {
  const { blocks, hiddenBlocks } = parse(source);
  const root = element(doc, 'div', 'md');
  appendBlocks(doc, root, blocks);
  if (hiddenBlocks > 0) {
    const note = element(doc, 'p', 'md-more');
    note.appendChild(doc.createTextNode(
      L(`${hiddenBlocks} more blocks are not shown.`, `나머지 ${hiddenBlocks}개 블록은 표시하지 않았습니다.`)));
    root.appendChild(note);
  }
  return root;
}

function element(doc, tag, className) {
  const node = doc.createElement(tag);
  if (className) node.setAttribute('class', className);
  return node;
}

function appendBlocks(doc, parent, blocks) {
  let previous = null;
  for (const block of blocks) {
    const node = blockNode(doc, block);
    // List items sit close together; the gap class lets the stylesheet tell a run from a start.
    if (block.type === 'listItem' && previous?.type === 'listItem') {
      node.setAttribute('class', node.getAttribute('class') + ' md-li-next');
    }
    parent.appendChild(node);
    previous = block;
  }
}

function blockNode(doc, block) {
  switch (block.type) {
    case 'heading': {
      const node = element(doc, 'h' + (block.level + 2), 'md-h md-h' + block.level);
      appendInline(doc, node, block.text);
      return node;
    }
    case 'paragraph': {
      const node = element(doc, 'p', 'md-p');
      appendInline(doc, node, block.text);
      return node;
    }
    case 'listItem': {
      const done = block.marker.type === 'task' && block.marker.done;
      const node = element(doc, 'div', `md-li md-d${block.depth}${done ? ' md-done' : ''}`);
      const marker = element(doc, 'span', 'md-marker');
      if (block.marker.type === 'bullet') {
        marker.appendChild(doc.createTextNode(BULLETS[block.depth % 3]));
        marker.setAttribute('aria-hidden', 'true');
      } else if (block.marker.type === 'number') {
        marker.appendChild(doc.createTextNode(block.marker.value + '.'));
      } else {
        const box = element(doc, 'span', 'md-check' + (done ? ' md-checked' : ''));
        box.setAttribute('role', 'img');
        box.setAttribute('aria-label', done ? L('Done', '완료') : L('Not done', '미완료'));
        marker.appendChild(box);
      }
      node.appendChild(marker);
      const text = element(doc, 'span', 'md-li-text');
      appendInline(doc, text, block.text);
      node.appendChild(text);
      return node;
    }
    case 'quote': {
      const node = element(doc, 'blockquote', 'md-quote');
      appendBlocks(doc, node, block.blocks);
      return node;
    }
    case 'code': {
      const node = element(doc, 'div', `md-code md-in${Math.min(block.indent, 12)}`);
      if (block.language && !block.continued) {
        const label = element(doc, 'span', 'md-lang');
        label.appendChild(doc.createTextNode(block.language));
        node.appendChild(label);
      }
      const pre = element(doc, 'pre', '');
      const code = element(doc, 'code', '');
      code.appendChild(doc.createTextNode(block.text === '' ? ' ' : block.text));
      pre.appendChild(code);
      node.appendChild(pre);
      return node;
    }
    case 'table': {
      const wrap = element(doc, 'div', 'md-table');
      const table = element(doc, 'table', '');
      const head = element(doc, 'thead', '');
      const headRow = element(doc, 'tr', '');
      block.header.forEach((cell, column) => {
        const node = element(doc, 'th', 'md-' + block.alignments[column]);
        appendInline(doc, node, cell);
        headRow.appendChild(node);
      });
      head.appendChild(headRow);
      table.appendChild(head);
      const body = element(doc, 'tbody', '');
      for (const row of block.rows) {
        const rowNode = element(doc, 'tr', '');
        row.forEach((cell, column) => {
          const node = element(doc, 'td', 'md-' + block.alignments[column]);
          appendInline(doc, node, cell);
          rowNode.appendChild(node);
        });
        body.appendChild(rowNode);
      }
      table.appendChild(body);
      wrap.appendChild(table);
      return wrap;
    }
    default:
      return element(doc, 'hr', 'md-rule');
  }
}

function appendInline(doc, parent, runs) {
  for (const run of runs) {
    let target = parent;
    const address = run.href ? safeAddress(run.href) : null;
    if (address) {
      const link = element(doc, 'a', 'md-link');
      link.setAttribute('href', address);
      link.setAttribute('target', '_blank');
      link.setAttribute('rel', 'noopener noreferrer');
      target.appendChild(link);
      target = link;
    }
    for (const [flag, tag] of [['bold', 'strong'], ['italic', 'em'], ['strike', 'del'], ['code', 'code']]) {
      if (run[flag]) {
        const node = element(doc, tag, '');
        target.appendChild(node);
        target = node;
      }
    }
    const lines = run.text.split('\n');
    lines.forEach((line, index) => {
      if (index > 0) target.appendChild(element(doc, 'br', ''));
      if (line !== '') target.appendChild(doc.createTextNode(line));
    });
  }
}
