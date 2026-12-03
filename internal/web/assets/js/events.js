// Reading /api/events, the server's event stream, with fetch.
//
// EventSource cannot send a header, and every request of the app must carry
// `Authorization: Bearer <secret>`, so the stream is read with fetch and a stream reader:
// `EventParser` turns the text into events as the server writes it (docs/HTTP-API.md), and
// `openEventStream` keeps one stream open, reconnecting after a short, growing wait when it
// drops, until it is closed or the server says the page is not signed in.

/**
 * An incremental parser of the text/event-stream format. Feed it text as it arrives with
 * `push`; it returns the events completed so far. Comment lines (`: keep-alive`) are no
 * events, but `push` still counts them in `comments`, so a reader knows the line is alive.
 */
export class EventParser {
  constructor() {
    this.buffer = '';
    this.event = '';
    this.data = [];
    this.comments = 0;
    /** The last `id:` seen, as the format defines it. Troy sends none. */
    this.lastId = '';
  }

  /** @returns {{ event: string, data: string }[]} */
  push(text) {
    this.buffer += text;
    const events = [];
    for (;;) {
      const match = /\r\n|\r|\n/.exec(this.buffer);
      if (!match) break;
      // A lone CR at the very end may be the first half of CRLF: wait for the next chunk.
      if (match[0] === '\r' && match.index === this.buffer.length - 1) break;
      const line = this.buffer.slice(0, match.index);
      this.buffer = this.buffer.slice(match.index + match[0].length);
      const done = this.line(line);
      if (done) events.push(done);
    }
    return events;
  }

  line(line) {
    if (line === '') {
      const data = this.data;
      const event = this.event || 'message';
      this.data = [];
      this.event = '';
      return data.length === 0 ? null : { event, data: data.join('\n') };
    }
    if (line.startsWith(':')) {
      this.comments += 1;
      return null;
    }
    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') this.event = value;
    else if (field === 'data') this.data.push(value);
    else if (field === 'id' && !value.includes('\0')) this.lastId = value;
    return null;
  }
}

/** How long to wait before the next try, by how many tries in a row have failed. */
export const RETRY_DELAYS = [1000, 2000, 5000, 10_000];
/**
 * A stream that has said nothing for this long is taken for dead and opened again. The
 * server writes a keep-alive comment every 15 seconds.
 */
export const SILENCE_LIMIT = 45_000;

/**
 * Keeps an event stream open.
 *
 * @param {object} options
 * @param {(signal: AbortSignal) => Promise<Response>} options.open
 *   Opens the stream: resolves to a 200 answer, or rejects with an ApiError
 *   (`kind: 'unauthorized'` for a 401, `kind: 'network'` when the server did not answer).
 * @param {() => void} [options.onOpen]  the stream is open
 * @param {(event: { event: string, data: string }) => void} [options.onEvent]
 * @param {(how: 'dropped'|'offline'|'failed') => void} [options.onDown]
 *   The stream is not open and another try is planned: it `dropped` after being open, the
 *   server is `offline` (no answer), or it `failed` with an error answer.
 * @param {() => void} [options.onSignedOut]  a 401: no further try is made
 * @param {number[]} [options.delays]
 * @param {number} [options.silence]
 * @returns {{ close(): void, readonly closed: boolean }}
 */
export function openEventStream({
  open, onOpen = () => {}, onEvent = () => {}, onDown = () => {}, onSignedOut = () => {},
  delays = RETRY_DELAYS, silence = SILENCE_LIMIT,
}) {
  let closed = false;
  let controller = null;
  let reader = null;
  let retryTimer = null;
  let silenceTimer = null;
  let failures = 0;

  const wait = () => delays[Math.min(failures, delays.length) - 1] ?? delays[delays.length - 1];

  function later(how) {
    if (closed) return;
    failures += 1;
    onDown(how);
    if (closed) return;
    retryTimer = setTimeout(() => {
      retryTimer = null;
      attempt();
    }, wait());
  }

  // Ends the stream that is open, if any: the request is aborted and the reading stops.
  function cutOff() {
    controller?.abort();
    reader?.cancel().catch(() => {});
  }

  function quietFor(limit) {
    clearTimeout(silenceTimer);
    silenceTimer = setTimeout(cutOff, limit);
  }

  async function attempt() {
    if (closed) return;
    const mine = new AbortController();
    controller = mine;
    let response;
    try {
      response = await open(mine.signal);
    } catch (error) {
      if (closed || mine.signal.aborted) return;
      if (error?.kind === 'unauthorized') {
        closed = true;
        onSignedOut();
        return;
      }
      later(error?.kind === 'network' ? 'offline' : 'failed');
      return;
    }
    if (closed) {
      response.body?.cancel().catch(() => {});
      return;
    }
    if (!response.body) {
      // A browser that cannot read an answer as it arrives.
      later('failed');
      return;
    }
    failures = 0;
    onOpen();
    reader = response.body.getReader();
    const decoder = new TextDecoder();
    const parser = new EventParser();
    quietFor(silence);
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done || closed) break;
        quietFor(silence);
        for (const event of parser.push(decoder.decode(value, { stream: true }))) {
          if (closed) break;
          onEvent(event);
        }
      }
    } catch {
      // Aborted (closed, or silent for too long) or cut off: both end this stream.
    } finally {
      clearTimeout(silenceTimer);
      silenceTimer = null;
      reader.cancel().catch(() => {});
      reader = null;
    }
    if (!closed) later('dropped');
  }

  attempt();
  return {
    close() {
      if (closed) return;
      closed = true;
      clearTimeout(retryTimer);
      clearTimeout(silenceTimer);
      retryTimer = null;
      cutOff();
    },
    get closed() {
      return closed;
    },
  };
}
