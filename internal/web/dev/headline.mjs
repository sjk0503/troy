// The short label made from a record title. The mock server fills `headline` with it; the
// Go server implements the same rule, so screens built against the mock keep their shape.
//
// Rule: collapse whitespace. Measure display width, East Asian wide characters counting 2 and
// every other character 1. A title of at most 44 units is its own headline. A longer one is
// cut at the first clause break that leaves a head of 12 to 44 units, or else at the last
// space within 43 units, and ends in an ellipsis.

export const HEADLINE_UNITS = 44;
const MIN_HEAD_UNITS = 12;
const CLAUSE_BREAKS = [': ', ' - ', '; ', '. ', ', ', ' ('];
const ELLIPSIS = '…';

/** True for code points a terminal or a CJK font draws two cells wide. */
export function isWide(codePoint) {
  return (
    (codePoint >= 0x1100 && codePoint <= 0x115f) || // Hangul Jamo
    (codePoint >= 0x2e80 && codePoint <= 0x303e) || // CJK radicals, punctuation
    (codePoint >= 0x3041 && codePoint <= 0x33ff) || // Kana, compatibility Jamo, enclosed CJK
    (codePoint >= 0x3400 && codePoint <= 0x4dbf) || // CJK extension A
    (codePoint >= 0x4e00 && codePoint <= 0x9fff) || // CJK unified ideographs
    (codePoint >= 0xa000 && codePoint <= 0xa4cf) || // Yi
    (codePoint >= 0xa960 && codePoint <= 0xa97f) || // Hangul Jamo extended A
    (codePoint >= 0xac00 && codePoint <= 0xd7a3) || // Hangul syllables
    (codePoint >= 0xf900 && codePoint <= 0xfaff) || // CJK compatibility ideographs
    (codePoint >= 0xfe30 && codePoint <= 0xfe4f) || // CJK compatibility forms
    (codePoint >= 0xff00 && codePoint <= 0xff60) || // Fullwidth forms
    (codePoint >= 0xffe0 && codePoint <= 0xffe6) ||
    (codePoint >= 0x1f300 && codePoint <= 0x1f64f) || // Pictographs and emoticons
    (codePoint >= 0x1f900 && codePoint <= 0x1f9ff) ||
    (codePoint >= 0x20000 && codePoint <= 0x3fffd) // CJK extensions B and later
  );
}

/** Display width in units: wide characters count 2, all others 1. */
export function displayWidth(text) {
  let width = 0;
  for (const character of text) width += isWide(character.codePointAt(0)) ? 2 : 1;
  return width;
}

const ZERO_WIDTH_JOINER = 0x200d;
const MARK = /^\p{M}$/u;

/** A code point that is drawn as part of the character before it: never cut right in front of it. */
function joinsPrevious(codePoint) {
  return (
    codePoint === ZERO_WIDTH_JOINER ||
    (codePoint >= 0xfe00 && codePoint <= 0xfe0f) || // variation selectors
    (codePoint >= 0xe0100 && codePoint <= 0xe01ef) ||
    (codePoint >= 0x1f3fb && codePoint <= 0x1f3ff) || // emoji skin tones
    (codePoint >= 0x1160 && codePoint <= 0x11ff) || // Hangul vowels and final consonants
    (codePoint >= 0xd7b0 && codePoint <= 0xd7ff) ||
    MARK.test(String.fromCodePoint(codePoint)) // combining marks
  );
}

/** The headline of `title`, at most `units` wide before the ellipsis. */
export function headline(title, units = HEADLINE_UNITS) {
  const text = String(title ?? '').split(/\s+/u).filter(Boolean).join(' ');
  if (displayWidth(text) <= units) return text;

  // Every clause break, in the order they appear in the title.
  const breaks = [];
  for (const mark of CLAUSE_BREAKS) {
    let from = 0;
    for (;;) {
      const at = text.indexOf(mark, from);
      if (at < 0) break;
      breaks.push(at);
      from = at + 1;
    }
  }
  breaks.sort((a, b) => a - b);
  for (const at of breaks) {
    const width = displayWidth(text.slice(0, at));
    if (width > units) break;
    if (width >= MIN_HEAD_UNITS) return text.slice(0, at) + ELLIPSIS;
  }

  // No usable clause break: the last space that leaves room for the ellipsis.
  const room = units - 1;
  let width = 0;
  let index = 0;
  let lastSpace = -1;
  let hardCut = 0;
  for (const character of text) {
    if (width > room) break;
    if (character === ' ') lastSpace = index;
    const step = isWide(character.codePointAt(0)) ? 2 : 1;
    if (width + step <= room) hardCut = index + character.length;
    width += step;
    index += character.length;
  }
  if (lastSpace > 0) return text.slice(0, lastSpace) + ELLIPSIS;

  // One unbroken run. Cut it, backing off so that a combining mark keeps its base character
  // and a joined emoji stays whole: never right before a joining code point, nor right after
  // a zero width joiner.
  let cut = hardCut;
  while (cut > 0 && cut < text.length) {
    // The code point in front of the cut: a low surrogate there means it takes two units.
    const lower = text.charCodeAt(cut - 1);
    const size = cut > 1 && lower >= 0xdc00 && lower <= 0xdfff ? 2 : 1;
    const before = text.codePointAt(cut - size);
    if (!joinsPrevious(text.codePointAt(cut)) && before !== ZERO_WIDTH_JOINER) break;
    cut -= size;
  }
  return text.slice(0, cut) + ELLIPSIS;
}
