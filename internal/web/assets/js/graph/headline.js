// The short label of a record. The server sends it as `record.headline` (internal/web/headline.go);
// this is the same rule, character for character, used for the development fixtures and as a
// fallback when a record arrives without one. Pure: no DOM.

/** The widest a headline may be, in display units, before the ellipsis. */
export const HEADLINE_UNITS = 44;

const MIN_HEAD_UNITS = 12; // a clause break is used only when the head before it says something
const CLAUSE_BREAKS = [': ', ' - ', '; ', '. ', ', ', ' ('];
const ELLIPSIS = '…';

// What Go's strings.Fields splits on, so both sides collapse the same whitespace.
const WHITESPACE = /[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/u;

/** True for East Asian wide and fullwidth characters, which take two columns. */
export function isWide(codePoint) {
  const c = codePoint;
  return (
    (c >= 0x1100 && c <= 0x115f) || // Hangul Jamo
    (c >= 0x2e80 && c <= 0x303e) || // CJK radicals, punctuation
    (c >= 0x3041 && c <= 0x33ff) || // Hiragana, Katakana, compatibility Jamo, enclosed CJK
    (c >= 0x3400 && c <= 0x4dbf) || // CJK extension A
    (c >= 0x4e00 && c <= 0x9fff) || // CJK unified ideographs
    (c >= 0xa000 && c <= 0xa4cf) || // Yi
    (c >= 0xa960 && c <= 0xa97f) || // Hangul Jamo extended A
    (c >= 0xac00 && c <= 0xd7a3) || // Hangul syllables
    (c >= 0xf900 && c <= 0xfaff) || // CJK compatibility ideographs
    (c >= 0xfe30 && c <= 0xfe4f) || // CJK compatibility forms
    (c >= 0xff00 && c <= 0xff60) || // fullwidth forms
    (c >= 0xffe0 && c <= 0xffe6) ||
    (c >= 0x1f300 && c <= 0x1f64f) || // pictographs and emoticons
    (c >= 0x1f900 && c <= 0x1f9ff) ||
    (c >= 0x20000 && c <= 0x3fffd) // CJK extensions B and later
  );
}

/** Display width of a text: wide characters count 2, every other code point 1. */
export function displayWidth(text) {
  let width = 0;
  for (const ch of String(text)) width += isWide(ch.codePointAt(0)) ? 2 : 1;
  return width;
}

/** All runs of whitespace become one space; no space at either end. */
export function collapseWhitespace(text) {
  return String(text ?? '').split(WHITESPACE).filter(Boolean).join(' ');
}

// A code point that is drawn as part of the character before it. A cut never lands in front of one.
function joinsBackward(codePoint) {
  const c = codePoint;
  return (
    c === 0x200d || // zero-width joiner
    (c >= 0xfe00 && c <= 0xfe0f) || // variation selectors
    (c >= 0xe0100 && c <= 0xe01ef) ||
    (c >= 0x1f3fb && c <= 0x1f3ff) || // emoji skin tones
    (c >= 0x1160 && c <= 0x11ff) || // Hangul vowels and final consonants
    (c >= 0xd7b0 && c <= 0xd7ff) ||
    /\p{M}/u.test(String.fromCodePoint(c))
  );
}

// The first `count` characters, backed off so that a combining sequence stays whole.
function prefix(chars, count) {
  let end = Math.min(count, chars.length);
  if (end >= chars.length) return chars.join('');
  while (end > 0 && (joinsBackward(chars[end].codePointAt(0)) || chars[end - 1].codePointAt(0) === 0x200d)) end -= 1;
  return chars.slice(0, end).join('');
}

/**
 * The headline of a title:
 * - whitespace collapsed;
 * - a title of at most 44 units is its own headline;
 * - a longer one is cut at the first clause break (": ", " - ", "; ", ". ", ", ", " (") that
 *   leaves a head of 12 to 44 units; without such a break at the last space within 43 units;
 *   without a space after 43 units. An ellipsis follows the cut.
 */
export function makeHeadline(title) {
  const text = collapseWhitespace(title);
  if (displayWidth(text) <= HEADLINE_UNITS) return text;

  const chars = Array.from(text);
  const widths = chars.map((ch) => (isWide(ch.codePointAt(0)) ? 2 : 1));

  // The first clause break whose head is long enough to mean something and short enough to fit.
  // A space in front of the break is not part of the head.
  let offset = 0; // index into `text` (UTF-16) of chars[i]
  let units = 0;
  for (let i = 0; i < chars.length; i++) {
    if (units > HEADLINE_UNITS + 1) break;
    if (units >= MIN_HEAD_UNITS && CLAUSE_BREAKS.some((mark) => text.startsWith(mark, offset))) {
      const head = text.slice(0, offset).replace(/ +$/, '');
      const headUnits = displayWidth(head);
      if (headUnits >= MIN_HEAD_UNITS && headUnits <= HEADLINE_UNITS) return head + ELLIPSIS;
    }
    offset += chars[i].length;
    units += widths[i];
  }

  // The last space that leaves room for the ellipsis.
  const room = HEADLINE_UNITS - 1;
  let lastSpace = -1;
  let fitting = 0; // how many characters fit in the room
  offset = 0;
  units = 0;
  for (let i = 0; i < chars.length; i++) {
    if (units > room) break;
    if (chars[i] === ' ') lastSpace = offset;
    offset += chars[i].length;
    units += widths[i];
    if (units <= room) fitting += 1;
  }
  if (lastSpace > 0) return text.slice(0, lastSpace) + ELLIPSIS;

  // One unbroken run: cut it after the room, keeping every character whole.
  return prefix(chars, fitting) + ELLIPSIS;
}

/** The headline to show for a record: the server's, or the same rule applied here. */
export function headlineOf(record) {
  const given = record && typeof record.headline === 'string' ? record.headline.trim() : '';
  return given || makeHeadline(record?.title ?? '');
}
