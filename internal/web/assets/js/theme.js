// Light, dark, or whatever the system says. The choice is an attribute on <html> that
// tokens.css reads; without the attribute the system decides.

import { remember, remembered } from './storage.js';

const KEY = 'theme';
const listeners = new Set();
let preference = 'system';

function apply() {
  const root = document.documentElement;
  if (preference === 'system') root.removeAttribute('data-theme');
  else root.setAttribute('data-theme', preference);
}

/** Reads the remembered choice. Call once at start. */
export function initTheme() {
  const stored = remembered(KEY, 'system');
  preference = stored === 'light' || stored === 'dark' ? stored : 'system';
  apply();
  // While following the system, a change there is a change here.
  globalThis.matchMedia?.('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (preference === 'system') for (const listener of listeners) listener(effectiveTheme());
  });
}

/** 'system', 'light' or 'dark'. */
export function themePreference() {
  return preference;
}

/** 'light' or 'dark': what is on screen now. */
export function effectiveTheme() {
  if (preference !== 'system') return preference;
  return globalThis.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export function setTheme(next) {
  preference = next === 'light' || next === 'dark' ? next : 'system';
  remember(KEY, preference === 'system' ? null : preference);
  apply();
  for (const listener of listeners) listener(effectiveTheme());
}

export function onThemeChange(listener) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
