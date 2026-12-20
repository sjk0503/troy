// Talking to the local Troy server, as docs/HTTP-API.md describes it.
//
// Every request carries `Authorization: Bearer <secret>`, the secret this browser signed in
// with, read as the request is made (session.js), and `X-Troy: 1` (the server requires it on
// writes). No cookie is sent: the server neither sets nor reads one. An answer that is not an
// error proves a secret this page took from its address, and from then on it is kept for the
// other tabs too. A 401 forgets the secret the request was made with; if the browser holds
// another one (a newer sign-in made in another tab, or the one a made-up address did not get
// to replace), the request is made once more with that one instead of signing the page out.
// A failure becomes an ApiError whose `kind` is the server's: notFound, invalid, conflict,
// database, unauthorized or forbidden, or `network` when the server did not answer at all.

import { L } from './i18n.js';
import { adoptSecret, confirmSecret, forgetSecret, onSecretStored, secret, signInHeaders } from './session.js';

export class ApiError extends Error {
  /**
   * @param {string} kind
   * @param {string} message  text for the person
   * @param {number} status   the HTTP status, 0 when there was no answer
   */
  constructor(kind, message, status = 0) {
    super(message);
    this.name = 'ApiError';
    this.kind = kind;
    this.status = status;
  }
}

const KIND_OF_STATUS = { 400: 'invalid', 401: 'unauthorized', 403: 'forbidden', 404: 'notFound', 409: 'conflict' };

let whenSignedOut = () => {};
let whenSignedIn = () => {};
/** True while this page is signed out: it had no secret, or the server refused the one it had. */
let out = false;
let stopWatching = () => {};
/** The window this page signs in for: the one startSession was given. */
let home = globalThis;

/** Runs `listener` when the server says this page is not signed in (a 401), once until it signs in again. */
export function onSignedOut(listener) {
  whenSignedOut = listener;
}

/** Runs `listener` when a page that was signed out is signed in again by another tab of this browser. */
export function onSignedIn(listener) {
  whenSignedIn = listener;
}

/** True while this page is signed out. */
export function isSignedOut() {
  return out;
}

/** The server knows no secret of this browser any more: tell whoever listens, once. */
export function signedOut(error) {
  if (out) return;
  out = true;
  whenSignedOut(error);
}

/**
 * Starts the sign-in of this page: takes the secret out of the address (session.js) and
 * listens for a sign-in made in another tab, which brings a signed-out page back. Returns
 * true when the page starts signed in. Call it before anything reads the address.
 */
export function startSession(scope = globalThis) {
  home = scope;
  out = adoptSecret(scope) == null;
  stopWatching();
  stopWatching = onSecretStored(() => {
    if (!out) return;
    out = false;
    whenSignedIn();
  }, scope);
  return !out;
}

/** The ApiError of a server that did not answer at all. */
export function notAnswering() {
  return new ApiError('network', L(
    'Troy is not answering. It may have been closed: run "troy ui" to start it again.',
    'Troy가 응답하지 않습니다. 종료되었을 수 있습니다. "troy ui"를 실행해 다시 시작하세요.'));
}

export async function failure(response) {
  let kind = KIND_OF_STATUS[response.status] ?? 'database';
  let message = '';
  try {
    const body = await response.json();
    if (body && typeof body.error === 'object' && body.error) {
      if (typeof body.error.kind === 'string') kind = body.error.kind;
      if (typeof body.error.message === 'string') message = body.error.message;
    }
  } catch {
    // Not the error shape: the status alone has to do.
  }
  if (message === '') {
    message = L(`The server answered with an error (${response.status}).`, `서버가 오류로 응답했습니다 (${response.status}).`);
  }
  return new ApiError(kind, message, response.status);
}

async function send(method, path, body, signal, accept = 'application/json', again = true) {
  const used = secret(home);
  const headers = { ...signInHeaders(used), 'X-Troy': '1', Accept: accept };
  const init = { method, headers, signal, cache: 'no-store', credentials: 'omit' };
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  let response;
  try {
    response = await fetch(path, init);
  } catch (error) {
    if (error?.name === 'AbortError') throw error;
    throw notAnswering();
  }
  if (!response.ok) {
    const error = await failure(response);
    if (response.status === 401) {
      // Storage forgets it only if it still holds the secret this request was made with.
      const other = forgetSecret(used, home);
      if (again && other && other !== used) return send(method, path, body, signal, accept, false);
      signedOut(error);
    }
    throw error;
  }
  // An answer that is not an error proves the secret: from now on every tab may use it.
  confirmSecret(used, home);
  return response;
}

/** A JSON answer, or null for an empty one (204). */
async function json(method, path, body, signal) {
  const response = await send(method, path, body, signal);
  if (response.status === 204) return null;
  const text = await response.text();
  return text === '' ? null : JSON.parse(text);
}

/** `/api/records` with `{ project: 3, kind: ['task'], q: '' }` becomes `/api/records?project=3&kind=task`. */
export function url(path, params = {}) {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(params)) {
    if (value == null || value === '' || value === false) continue;
    if (Array.isArray(value)) {
      if (value.length > 0) query.set(name, value.join(','));
    } else {
      query.set(name, value === true ? '1' : String(value));
    }
  }
  const text = query.toString();
  return text ? `${path}?${text}` : path;
}

export const api = {
  get: (path, { signal } = {}) => json('GET', path, undefined, signal),
  post: (path, body = {}) => json('POST', path, body),
  patch: (path, body) => json('PATCH', path, body),
  put: (path, body) => json('PUT', path, body),
  delete: (path) => json('DELETE', path),

  /**
   * The open answer of a stream (the event stream), signed in like every request. A 401
   * signs the page out; any other failure is an ApiError.
   */
  stream: (path, { signal } = {}) => send('GET', path, undefined, signal, 'text/event-stream'),

  /**
   * A file the server sends as an attachment (a backup, an export). It is fetched with the
   * sign-in header (navigating to it could not send one) and resolves to its bytes and the
   * name the server gave it, so a failure can be shown instead of saved as a file.
   */
  async file(path) {
    const response = await send('GET', path);
    const blob = await response.blob();
    return { blob, name: attachmentName(response.headers.get('Content-Disposition')) };
  },
};

/** The file name of a Content-Disposition header, or an empty string. */
export function attachmentName(header) {
  if (!header) return '';
  const extended = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(header);
  if (extended) {
    try {
      return decodeURIComponent(extended[1].trim());
    } catch {
      // Fall through to the plain name.
    }
  }
  const plain = /filename\s*=\s*"((?:[^"\\]|\\.)*)"/i.exec(header) ?? /filename\s*=\s*([^;]+)/i.exec(header);
  return plain ? plain[1].replace(/\\(.)/g, '$1').trim() : '';
}

/** Hands a downloaded file to the browser to save. */
export function saveFile(blob, name) {
  const address = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = address;
  anchor.download = name || 'troy-download';
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(address), 10_000);
}
