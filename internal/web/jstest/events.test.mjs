// Reading the event stream with fetch: the parser of the text/event-stream format, and the
// loop that keeps one stream open (reconnecting, keep-alive comments, a 401, closing).

import test from 'node:test';
import assert from 'node:assert/strict';
import { EventParser, openEventStream } from '../assets/js/events.js';
import { ApiError } from '../assets/js/api.js';

// MARK: The parser

test('events are completed by a blank line, whatever the line ends and chunks', () => {
  const whole = ': connected\n\nevent: change\ndata: {"dataVersion":7}\n\n: keep-alive\n\nevent: change\r\ndata: {"dataVersion":8}\r\n\r\n';
  const expected = [{ event: 'change', data: '{"dataVersion":7}' }, { event: 'change', data: '{"dataVersion":8}' }];
  // All at once, and cut at every possible place, even inside CRLF.
  assert.deepEqual(new EventParser().push(whole), expected);
  for (let cut = 0; cut <= whole.length; cut += 1) {
    const parser = new EventParser();
    const events = [...parser.push(whole.slice(0, cut)), ...parser.push(whole.slice(cut))];
    assert.deepEqual(events, expected, `cut at ${cut}`);
    assert.equal(parser.comments, 2);
  }
  // One character at a time.
  const parser = new EventParser();
  const events = [];
  for (const character of whole) events.push(...parser.push(character));
  assert.deepEqual(events, expected);
});

test('the fields of the format', () => {
  const parser = new EventParser();
  assert.deepEqual(parser.push('data: one\ndata:two\ndata\n\n'), [{ event: 'message', data: 'one\ntwo\n' }]);
  assert.deepEqual(parser.push('event: change\n\n'), [], 'an event without data is no event');
  assert.deepEqual(parser.push('data: after\n\n'), [{ event: 'message', data: 'after' }], 'and its name does not carry over');
  // A CR at the very end may be half of a CRLF, so that line waits for the next text.
  assert.deepEqual(parser.push('id: 4\nretry: 100\nunknown: x\ndata:  two spaces\r\r'), []);
  assert.equal(parser.lastId, '4');
  assert.deepEqual(parser.push('data: no end yet'), [{ event: 'message', data: ' two spaces' }]);
  assert.deepEqual(parser.push('\n'), []);
});

// MARK: The stream loop

/** A server answer whose body the test writes to as it goes. */
function liveAnswer() {
  const encoder = new TextEncoder();
  let control;
  const body = new ReadableStream({ start(c) { control = c; } });
  return {
    response: new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }),
    write: (text) => control.enqueue(encoder.encode(text)),
    end: () => control.close(),
    cut: () => control.error(new TypeError('network error')),
  };
}

/** Waits until `check` is true, for at most two seconds. */
async function until(check, what) {
  const deadline = Date.now() + 2000;
  while (!check()) {
    if (Date.now() > deadline) assert.fail(`timed out waiting for ${what}`);
    await new Promise((wake) => setTimeout(wake, 5));
  }
}

function recorder() {
  const seen = [];
  return {
    seen,
    onOpen: () => seen.push('open'),
    onEvent: (event) => seen.push(`${event.event} ${event.data}`),
    onDown: (how) => seen.push(`down ${how}`),
    onSignedOut: () => seen.push('signed out'),
  };
}

test('events arrive as they are written; keep-alive comments are no events', async () => {
  const answer = liveAnswer();
  const log = recorder();
  const stream = openEventStream({ open: async () => answer.response, ...log });
  answer.write(': connected\n\n');
  answer.write('event: change\ndata: {"dataVersion":3}\n\n');
  answer.write(': keep-alive\n\n');
  answer.write('event: change\ndata: {"dataVersion":4}\n\n');
  await until(() => log.seen.length === 3, 'two events');
  assert.deepEqual(log.seen, ['open', 'change {"dataVersion":3}', 'change {"dataVersion":4}']);
  stream.close();
});

test('a dropped stream is opened again after a short wait that grows while tries fail, and resets once open', async () => {
  const log = recorder();
  const opened = [];
  const answers = [liveAnswer(), new ApiError('network', 'gone'), new ApiError('network', 'gone'), liveAnswer()];
  let script = [...answers];
  const again = openEventStream({
    open: async () => {
      opened.push(Date.now());
      const next = script.shift();
      if (next instanceof Error) throw next;
      return next.response;
    },
    delays: [20, 60, 120],
    ...log,
  });
  await until(() => log.seen.includes('open'), 'the first open');
  answers[0].cut();
  await until(() => log.seen.filter((item) => item === 'open').length === 2, 'the second open');
  assert.deepEqual(log.seen, ['open', 'down dropped', 'down offline', 'down offline', 'open']);
  // Waits: 20 after the drop, then 60, then 120.
  const gaps = opened.slice(1).map((at, index) => at - opened[index]);
  assert.ok(gaps[1] >= 50 && gaps[2] >= 100, `the waits grow: ${gaps}`);

  // Open again, so the next drop waits the shortest time again.
  const before = opened.length;
  script = [liveAnswer()];
  const droppedAt = Date.now();
  answers[3].end();
  await until(() => opened.length === before + 1, 'the reopen');
  assert.ok(opened.at(-1) - droppedAt < 60, 'back to the first wait after a stream was open');
  again.close();
});

test('a 401 signs out and no further try is made', async () => {
  const log = recorder();
  let tries = 0;
  const stream = openEventStream({
    open: async () => {
      tries += 1;
      throw new ApiError('unauthorized', 'This page is not signed in.', 401);
    },
    delays: [5],
    ...log,
  });
  await until(() => log.seen.length === 1, 'the sign-out');
  await new Promise((wake) => setTimeout(wake, 40));
  assert.deepEqual(log.seen, ['signed out']);
  assert.equal(tries, 1);
  assert.equal(stream.closed, true);
});

test('another error answer is retried and reported as failed', async () => {
  const log = recorder();
  const script = [new ApiError('database', 'Troy is stopping.', 503), liveAnswer()];
  const stream = openEventStream({ open: async () => { const next = script.shift(); if (next instanceof Error) throw next; return next.response; }, delays: [5], ...log });
  await until(() => log.seen.includes('open'), 'the open after the failure');
  assert.deepEqual(log.seen, ['down failed', 'open']);
  stream.close();
});

test('a stream silent for longer than the limit is taken for dead and opened again', async () => {
  const log = recorder();
  const quiet = liveAnswer();
  const next = liveAnswer();
  const script = [quiet, next];
  const stream = openEventStream({ open: async () => script.shift().response, delays: [5], silence: 60, ...log });
  quiet.write(': connected\n\n');
  await until(() => log.seen.filter((item) => item === 'open').length === 2, 'the reopen after silence');
  assert.deepEqual(log.seen, ['open', 'down dropped', 'open']);
  // Keep-alive comments keep a stream that has no events alive.
  const beat = setInterval(() => next.write(': keep-alive\n\n'), 20);
  await new Promise((wake) => setTimeout(wake, 200));
  clearInterval(beat);
  assert.deepEqual(log.seen, ['open', 'down dropped', 'open']);
  stream.close();
});

test('closing aborts the request in flight and the open stream, and nothing is tried again', async () => {
  const log = recorder();
  const signals = [];
  const answer = liveAnswer();
  const stream = openEventStream({
    open: async (signal) => {
      signals.push(signal);
      return answer.response;
    },
    delays: [5],
    ...log,
  });
  await until(() => log.seen.includes('open'), 'the open');
  stream.close();
  assert.equal(signals[0].aborted, true, 'the fetch is aborted');
  await new Promise((wake) => setTimeout(wake, 40));
  assert.deepEqual(log.seen, ['open']);
  assert.equal(signals.length, 1);

  // Closed while the request is still on its way: its answer is dropped.
  const late = liveAnswer();
  let release;
  const pending = new Promise((done) => { release = done; });
  const log2 = recorder();
  const second = openEventStream({ open: async () => { await pending; return late.response; }, ...log2 });
  second.close();
  release();
  await new Promise((wake) => setTimeout(wake, 20));
  assert.deepEqual(log2.seen, []);
});
