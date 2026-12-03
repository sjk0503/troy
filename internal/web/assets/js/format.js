// Ages, dates and small text helpers, in both interface languages.
// Every function takes the clock and the language as arguments, so tests are deterministic.

import { language } from './i18n.js';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

function locale(lang) {
  return lang === 'ko' ? 'ko-KR' : 'en-US';
}

/** How long ago, in the shortest readable form: "now", "5m", "2h", "3d", "2w", then a date. */
export function age(then, now = Date.now(), lang = language(), timeZone = undefined) {
  const elapsed = Math.max(0, now - then);
  const korean = lang === 'ko';
  if (elapsed < MINUTE) return korean ? '방금' : 'now';
  if (elapsed < HOUR) return Math.floor(elapsed / MINUTE) + (korean ? '분' : 'm');
  if (elapsed < DAY) return Math.floor(elapsed / HOUR) + (korean ? '시간' : 'h');
  if (elapsed < 14 * DAY) return Math.floor(elapsed / DAY) + (korean ? '일' : 'd');
  if (elapsed < 60 * DAY) return Math.floor(elapsed / (7 * DAY)) + (korean ? '주' : 'w');
  return day(then, now, lang, timeZone);
}

/** The same as a phrase: "just now", "5m ago", "3d ago", and the date once it is one. */
export function ago(then, now = Date.now(), lang = language(), timeZone = undefined) {
  const elapsed = Math.max(0, now - then);
  const korean = lang === 'ko';
  if (elapsed < MINUTE) return korean ? '방금' : 'just now';
  const short = age(then, now, lang, timeZone);
  if (elapsed >= 60 * DAY) return short;
  return korean ? `${short} 전` : `${short} ago`;
}

/** How long something has been going on: "for 2h" reads "2시간째" in Korean. */
export function lasting(since, now = Date.now(), lang = language(), timeZone = undefined) {
  const elapsed = Math.max(0, now - since);
  const korean = lang === 'ko';
  if (elapsed < MINUTE) return korean ? '방금 시작' : 'just started';
  if (elapsed >= 60 * DAY) return korean ? `${day(since, now, lang, timeZone)}부터` : `since ${day(since, now, lang, timeZone)}`;
  const short = age(since, now, lang, timeZone);
  return korean ? `${short}째` : `for ${short}`;
}

/**
 * For the graph module, whose contract passes a bare number of milliseconds: a moment in
 * time (a record's claimedAt or updatedAt) is shown as its age, and a span as itself.
 * Anything above a hundred billion milliseconds can only be a moment (that span is three
 * years; that moment was in 1973).
 */
export function formatAge(millis, now = Date.now(), lang = language()) {
  if (!Number.isFinite(millis)) return '';
  return millis > 100_000_000_000 ? age(millis, now, lang) : age(now - millis, now, lang);
}

function yearOf(moment, timeZone) {
  return new Intl.DateTimeFormat('en-US', { year: 'numeric', timeZone }).format(new Date(moment));
}

/** A calendar date, with the year only when it is not this year. */
export function day(moment, now = Date.now(), lang = language(), timeZone = undefined) {
  const sameYear = yearOf(moment, timeZone) === yearOf(now, timeZone);
  const options = sameYear
    ? { month: 'short', day: 'numeric', timeZone }
    : { year: 'numeric', month: 'short', day: 'numeric', timeZone };
  return new Intl.DateTimeFormat(locale(lang), options).format(new Date(moment));
}

/** A date and time for histories and tooltips. */
export function timestamp(moment, lang = language(), timeZone = undefined) {
  return new Intl.DateTimeFormat(locale(lang), { dateStyle: 'medium', timeStyle: 'short', timeZone }).format(new Date(moment));
}

/** A number with thousands separators. */
export function count(value, lang = language()) {
  return new Intl.NumberFormat(locale(lang)).format(value);
}

/** Length in characters as the server counts them (Unicode code points). */
export function codePoints(text) {
  let length = 0;
  for (const _ of String(text)) length += 1;
  return length;
}

/**
 * How wide a text is drawn, in the units the server's headline rule counts: an East Asian
 * wide character (Hangul, kana, an ideograph, a fullwidth form) takes 2, anything else 1.
 * For guessing how many lines a title will take.
 */
export function displayWidth(text) {
  let width = 0;
  for (const character of String(text ?? '')) {
    const point = character.codePointAt(0);
    const wide = (point >= 0x1100 && point <= 0x115f) || (point >= 0x2e80 && point <= 0x303e) || (point >= 0x3041 && point <= 0x33ff)
      || (point >= 0x3400 && point <= 0x4dbf) || (point >= 0x4e00 && point <= 0x9fff) || (point >= 0xa000 && point <= 0xa4cf)
      || (point >= 0xac00 && point <= 0xd7a3) || (point >= 0xf900 && point <= 0xfaff) || (point >= 0xfe30 && point <= 0xfe4f)
      || (point >= 0xff00 && point <= 0xff60) || (point >= 0xffe0 && point <= 0xffe6) || (point >= 0x1f300 && point <= 0x1f64f)
      || (point >= 0x1f900 && point <= 0x1f9ff) || (point >= 0x20000 && point <= 0x3fffd);
    width += wide ? 2 : 1;
  }
  return width;
}

/**
 * A folder path with the home folder written as "~", whatever the system:
 * /Users/me/dev/shop, /home/me/dev/shop and C:\Users\me\dev\shop all start at the tilde.
 */
export function homeRelative(path) {
  const text = String(path ?? '');
  const unix = /^\/(?:Users|home)\/[^/]+(?=\/|$)/.exec(text);
  if (unix) return '~' + text.slice(unix[0].length);
  const windows = /^[A-Za-z]:[\\/]Users[\\/][^\\/]+(?=[\\/]|$)/.exec(text);
  if (windows) return '~' + text.slice(windows[0].length);
  return text;
}

/** The last part of a path: the folder or file name. */
export function baseName(path) {
  const parts = String(path ?? '').split(/[\\/]/).filter(Boolean);
  return parts.length > 0 ? parts[parts.length - 1] : String(path ?? '');
}

/** A long path with its middle left out, so the start and the file name both stay readable. */
export function middleEllipsis(text, limit) {
  const characters = Array.from(String(text ?? ''));
  if (characters.length <= limit || limit < 5) return characters.join('');
  const tail = Math.ceil((limit - 1) * 0.6);
  const head = limit - 1 - tail;
  return characters.slice(0, head).join('') + '\u2026' + characters.slice(characters.length - tail).join('');
}

/**
 * Who an agent label names: "claude-code/a3f" is the client "claude-code" in session "a3f".
 * The label "app" is the person, working in this app.
 */
export function agentParts(label) {
  const text = String(label ?? '').trim();
  if (text === '') return { client: '', session: '', isPerson: false };
  if (text === 'app') return { client: 'app', session: '', isPerson: true };
  const slash = text.indexOf('/');
  if (slash < 0) return { client: text, session: '', isPerson: false };
  return { client: text.slice(0, slash), session: text.slice(slash + 1), isPerson: false };
}
