// What the app remembers between visits: language, theme, the last place, graph preferences.
// localStorage can be missing or refuse to work (private windows, tests), so every access is
// guarded and a failure only means the choice is not remembered.

const PREFIX = 'troy.';

function store() {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

/** The remembered string, or `fallback`. */
export function remembered(key, fallback = null) {
  try {
    const value = store()?.getItem(PREFIX + key);
    return value == null ? fallback : value;
  } catch {
    return fallback;
  }
}

/** Remembers a string; `null` forgets it. */
export function remember(key, value) {
  try {
    if (value == null) store()?.removeItem(PREFIX + key);
    else store()?.setItem(PREFIX + key, String(value));
  } catch {
    // Not remembered. Nothing else depends on it.
  }
}

/** The remembered JSON value, or `fallback` when there is none or it does not parse. */
export function rememberedJSON(key, fallback = null) {
  const text = remembered(key);
  if (text == null) return fallback;
  try {
    return JSON.parse(text);
  } catch {
    return fallback;
  }
}

export function rememberJSON(key, value) {
  remember(key, value == null ? null : JSON.stringify(value));
}
