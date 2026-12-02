// The short label of a record. The server sends it as `record.headline`; this is the same
// rule, used for the development fixtures and as a fallback when a record arrives without one.
// Pure: no DOM.

/** The widest a headline may be, in display units (a wide character counts 2). */
export const HEADLINE_UNITS = 44;

const CLAUSE_BREAKS = [': ', ' - ', '; ', '. ', ', ', ' ('];
const MIN_HEAD_UNITS = 12;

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
  return String(text ?? '').replace(/\s+/gu, ' ').trim();
}

// A cut must not land right before one of these: the mark would lose its base character.
function clingsToPrevious(codePoint) {
  const c = codePoint;
  return (
    c === 0x200d || // zero-width joiner
    (c >= 0xfe00 && c <= 0xfe0f) || // variation selectors
    (c >= 0xe0100 && c <= 0xe01ef) ||
    /\p{M}/u.test(String.fromCodePoint(c))
  );
}

/**
 * The headline of a title:
 * - whitespace collapsed;
 * - a title of at most 44 units is used as it is;
 * - otherwise it is cut at the first clause break (": ", " - ", "; ", ". ", ", ", " (") that
 *   leaves a head of 12 to 44 units, which stands on its own without an ellipsis;
 * - otherwise at the last space within 43 units (or, when the text has no usable space,
 *   after 43 units), followed by an ellipsis.
 */
export function makeHeadline(title, maxUnits = HEADLINE_UNITS) {
  const text = collapseWhitespace(title);
  if (displayWidth(text) <= maxUnits) return text;

  const chars = Array.from(text);
  const widths = chars.map((ch) => (isWide(ch.codePointAt(0)) ? 2 : 1));

  // First clause break whose head is long enough to mean something and short enough to fit.
  let offset = 0; // index into `text` (UTF-16) of chars[i]
  let units = 0;
  for (let i = 0; i < chars.length && units <= maxUnits; i++) {
    if (units >= MIN_HEAD_UNITS) {
      for (const mark of CLAUSE_BREAKS) {
        if (text.startsWith(mark, offset)) return text.slice(0, offset).trimEnd();
      }
    }
    offset += chars[i].length;
    units += widths[i];
  }

  // Last space that leaves room for the ellipsis.
  const room = maxUnits - 1;
  let lastSpace = -1;
  let hardCut = 0;
  offset = 0;
  units = 0;
  for (let i = 0; i < chars.length; i++) {
    if (units > room) break;
    if (chars[i] === ' ' && units >= MIN_HEAD_UNITS) lastSpace = offset;
    offset += chars[i].length;
    units += widths[i];
    if (units <= room) hardCut = i + 1;
  }
  if (lastSpace > 0) return text.slice(0, lastSpace) + '…';

  // No usable space: cut after `room` units, never right before a mark that clings to its base.
  while (hardCut > 1 && hardCut < chars.length && clingsToPrevious(chars[hardCut].codePointAt(0))) hardCut--;
  while (hardCut > 1 && chars[hardCut - 1].codePointAt(0) === 0x200d) hardCut--;
  return chars.slice(0, hardCut).join('').trimEnd() + '…';
}

/** The headline to show for a record: the server's, or the same rule applied here. */
export function headlineOf(record) {
  const given = record && typeof record.headline === 'string' ? record.headline.trim() : '';
  return given || makeHeadline(record?.title ?? '');
}
