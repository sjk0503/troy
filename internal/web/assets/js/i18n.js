// Two interface languages, written at the call site: L("English", "한국어").
// The language follows the browser unless the person chose one; the choice is remembered.

import { remember, remembered } from './storage.js';

const KEY = 'lang';
const listeners = new Set();

/** What the person chose: 'system', 'en' or 'ko'. */
let preference = 'system';
/** The language in use: 'en' or 'ko'. */
let active = 'en';

/** The interface language for a list of preferred languages, most preferred first. */
export function detectLanguage(preferred) {
  const first = Array.isArray(preferred) ? preferred[0] : preferred;
  return String(first ?? '').toLowerCase().startsWith('ko') ? 'ko' : 'en';
}

function browserLanguages() {
  const nav = globalThis.navigator;
  if (!nav) return [];
  return nav.languages && nav.languages.length > 0 ? Array.from(nav.languages) : [nav.language];
}

function apply() {
  active = preference === 'system' ? detectLanguage(browserLanguages()) : preference;
  const root = globalThis.document?.documentElement;
  if (root) root.lang = active;
}

/** Reads the remembered choice. Call once at start. */
export function initLanguage() {
  const stored = remembered(KEY, 'system');
  preference = stored === 'en' || stored === 'ko' ? stored : 'system';
  apply();
}

/** A user-facing string in the current language. */
export function L(english, korean) {
  return active === 'ko' ? korean : english;
}

/** 'en' or 'ko'. */
export function language() {
  return active;
}

/** 'system', 'en' or 'ko'. */
export function languagePreference() {
  return preference;
}

/** Switches the language and tells every listener, so the screens are drawn again. */
export function setLanguage(next) {
  preference = next === 'en' || next === 'ko' ? next : 'system';
  remember(KEY, preference === 'system' ? null : preference);
  apply();
  for (const listener of listeners) listener(active);
}

export function onLanguageChange(listener) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** English nouns with a count: plural(2, "record") is "2 records". */
export function plural(count, one, many = one + 's') {
  return `${count} ${count === 1 ? one : many}`;
}

// Korean particles change with the sound the word before them ends in. Titles and names are
// arbitrary text, so the choice is made at run time instead of writing "이(가)".

/** `word` with the right particle attached: withParticle("기록", "이", "가") is "기록이". */
export function withParticle(word, afterConsonant, afterVowel) {
  return word + particle(word, afterConsonant, afterVowel);
}

/** The particle alone. */
export function particle(word, afterConsonant, afterVowel) {
  return endsInConsonant(word) ? afterConsonant : afterVowel;
}

/**
 * Whether the last pronounced character ends in a consonant sound. Trailing punctuation is
 * skipped; digits are read in Korean; for Latin words only the endings that are consonants
 * in Korean transliteration count (l, m, n, ng).
 */
export function endsInConsonant(word) {
  const points = Array.from(String(word)).map((character) => character.codePointAt(0));
  for (let index = points.length - 1; index >= 0; index -= 1) {
    const value = points[index];
    if (value >= 0xac00 && value <= 0xd7a3) return (value - 0xac00) % 28 !== 0;
    if (value >= 48 && value <= 57) return [0, 1, 3, 6, 7, 8].includes(value - 48);
    if ((value >= 65 && value <= 90) || (value >= 97 && value <= 122)) {
      const letter = value | 0x20;
      if (letter === 0x67 && index > 0 && (points[index - 1] | 0x20) === 0x6e) return true; // "ng"
      return letter === 0x6c || letter === 0x6d || letter === 0x6e; // l, m, n
    }
  }
  return false;
}
