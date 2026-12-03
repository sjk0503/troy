// The preview on the centre card of the focus view. `record.preview` is the start of the body on
// one line, so Markdown written over several lines arrives as one run of text: "- [x] a - [ ] b".
// This turns it into plain words. Pure: no DOM, and no import from outside js/graph.

import { collapseWhitespace } from './headline.js';

const SEPARATOR = '; ';

/** The preview as plain text: list and task markers, headings, quotes, code marks, emphasis and link syntax removed. */
export function plainPreview(text) {
  let s = collapseWhitespace(text);
  if (!s) return '';
  // Images and links keep their words: ![alt](url) and [text](url) become alt and text.
  s = s.replace(/!\[([^\]]*)\]\([^)\s]*\)/g, '$1');
  s = s.replace(/\[([^\]]+)\]\([^)\s]*\)/g, '$1');
  // Code fences and inline code marks; the code itself stays.
  s = s.replace(/(^|\s)(`{3,}|~{3,})[\w+-]*(?=\s|$)/g, '$1');
  s = s.replace(/`+/g, '');
  // A task item or a list item that started a line: at the start it goes, inside it becomes a separator.
  s = s.replace(/(^|\s)[-*+]\s+\[[ xX]\](?=\s|$)/g, '$1\u0000');
  s = s.replace(/^\s*(?:[-*+]|\d{1,3}[.)])\s+/, '\u0000');
  s = s.replace(/\s-\s+(?=\S)/g, ' \u0000');
  // Headings and quotes: "## Plan" and "> note". "#12" is a record reference and stays.
  s = s.replace(/(^|\s)#{1,6}\s+/g, '$1\u0000');
  s = s.replace(/(^|\s)>\s+/g, '$1');
  // Emphasis: **bold**, __bold__, *it*, _it_, ~~gone~~. snake_case names keep their underscores.
  s = s.replace(/(\*\*|__)(?=\S)(.+?)(?<=\S)\1/g, '$2');
  s = s.replace(/~~(?=\S)(.+?)(?<=\S)~~/g, '$1');
  s = s.replace(/(^|[^\w*])\*(?=\S)([^*]+?)(?<=\S)\*(?![\w*])/g, '$1$2');
  s = s.replace(/(^|[^\w])_(?=\S)([^_]+?)(?<=\S)_(?!\w)/g, '$1$2');
  // Markers become one separator between items, none at either end.
  const parts = s.split('\u0000').map((part) => collapseWhitespace(part).replace(/[;,:]\s*$/, '')).filter(Boolean);
  // After a finished sentence the next item needs no separator of its own.
  return parts.reduce((out, part) => (out ? out + (/[.!?。！？]$/u.test(out) ? ' ' : SEPARATOR) + part : part), '');
}
