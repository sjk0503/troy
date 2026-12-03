// Insights: what Troy costs, and whether what it shows and stores is used.
//
// Troy cannot measure what a session would have cost without it, so this page never names a
// saving. It shows the cost honestly (what is added to every session, what a session start
// injects, what the calls return) and the two measures that say whether that cost is used:
// records shown and then followed up, records saved and then used again. Every number comes
// with its unit and its period. The data is GET /api/stats, read through usage.js, which
// answers "not known" for whatever an older usage log does not have.

import { h, s, cx } from '../dom.js';
import { icon } from '../icons.js';
import { L } from '../i18n.js';
import { count, day } from '../format.js';
import { query, retry } from '../state.js';
import { formatRoute, PERIODS } from '../router.js';
import { button, emptyState, kindIcon, kindName, kindPlural, loadError, skeleton } from '../components.js';
import { copy } from '../actions.js';
import {
  coordinationFigures, dailySeries, duration, growthFigures, hasUsage, hookFigures, measuredPerStart, niceCeiling, percent, sessionFigures,
  surfaceFigures, tokenParts, toolRows, useFigures,
} from '../usage.js';

// MARK: Words for numbers

/** An estimated number of tokens, always marked as an estimate. */
/** "1 run", "3 runs": a count with its English noun in the right number. */
const n = (value, one, many = `${one}s`) => `${count(value)} ${value === 1 ? one : many}`;
const tokens = (value) => L(`~${count(value)} tokens`, `약 ${count(value)}토큰`);
/** An exact number of characters. */
const chars = (value) => L(`${count(value)} characters`, `${count(value)}자`);
const period = (days) => L(`the last ${days} days`, `최근 ${days}일`);
const inPeriod = (days) => L(`in the last ${days} days`, `최근 ${days}일 동안`);

/** The note the server sends about token numbers, in Korean when it is the one known here. */
function tokensNote(stats) {
  // The server's own sentence (usage.TokensNote in Go; a test there keeps the two the same).
  const known = "Estimated from text size for current Claude models (about 2.8 characters per token, 0.8 token per non-ASCII character), accurate to about a quarter; exact numbers are in each client's own session logs.";
  const note = typeof stats.tokens_note === 'string' ? stats.tokens_note.trim() : '';
  if (note === '' || note === known) {
    return L('Token numbers are estimates from text size for current Claude models: about 2.8 characters to a token, and 0.8 token for each non-ASCII character. They are accurate to about a quarter. The exact numbers are in each client\'s own session logs.',
      '토큰 수는 글자 수로 추정한 값입니다. 현재 Claude 모델 기준으로 영문은 약 2.8자를 1토큰으로, 한글 같은 그 밖의 글자는 한 글자를 0.8토큰으로 계산하며, 오차는 4분의 1 정도입니다. 정확한 수치는 각 클라이언트의 세션 로그에 있습니다.');
  }
  return L(`Token numbers are estimates. ${note}`, `토큰 수는 추정값입니다. ${note}`);
}

/** "2026-12-02" as a short date of the calendar, whatever the time zone of the browser. */
function dateLabel(text) {
  const [year, month, date] = String(text).split('-').map(Number);
  if (!year || !month || !date) return String(text);
  return day(Date.UTC(year, month - 1, date), Date.now(), undefined, 'UTC');
}

function rangeText(stats, days) {
  // The chart's own first and last day, so the heading and the chart name the same dates.
  const daily = Array.isArray(stats.daily) ? stats.daily.filter((item) => item && typeof item.date === 'string') : [];
  if (daily.length > 0) {
    const first = dateLabel(daily[0].date);
    const last = dateLabel(daily[daily.length - 1].date);
    return L(`The last ${days} days, ${first} to ${last}`, `최근 ${days}일 (${first} ~ ${last})`);
  }
  const since = Date.parse(stats.since);
  const until = Date.parse(stats.until);
  if (Number.isNaN(since) || Number.isNaN(until)) return L(`The last ${days} days`, `최근 ${days}일`);
  return L(`The last ${days} days, ${day(since)} to ${day(until)}`, `최근 ${days}일 (${day(since)} ~ ${day(until)})`);
}

// MARK: Small parts

function card(title, caption, ...content) {
  return h('section', { class: 'usage-card', 'aria-label': title },
    h('header', { class: 'usage-card-head' },
      h('h3', { class: 'usage-title' }, title),
      caption && h('span', { class: 'usage-caption' }, caption)),
    content);
}

/** One large number with what it counts. */
function figure(value, unit, note = null) {
  return h('div', { class: 'usage-figure' },
    h('span', { class: 'usage-number' }, value),
    h('span', { class: 'usage-unit' }, unit, note && h('span', { class: 'usage-unit-note' }, note)));
}

/** A label with its number, in a list of facts. */
function fact(label, value, hint = null) {
  return h('div', { class: 'usage-fact' },
    h('span', { class: 'usage-fact-label' }, label, hint && h('span', { class: 'usage-fact-hint' }, hint)),
    h('span', { class: 'usage-fact-value' }, value));
}

const say = (text) => h('p', { class: 'usage-say' }, text);

function bar(value, { tone = '' } = {}) {
  return h('span', { class: cx('usage-bar', tone && `is-${tone}`), 'aria-hidden': 'true' },
    h('span', { class: 'usage-bar-fill', style: { width: `${Math.round((value ?? 0) * 1000) / 10}%` } }));
}

/** One part of the page under its heading. */
function part(title, lead, ...content) {
  return h('section', { class: 'usage-part', 'aria-label': title },
    h('header', { class: 'usage-part-head' },
      h('h2', { class: 'usage-part-title' }, title),
      lead && h('p', { class: 'usage-part-lead' }, lead)),
    content);
}

// MARK: What Troy costs

function surfaceCard(stats) {
  const surface = surfaceFigures(stats);
  const title = L('Added to every session', '모든 세션에 더해지는 양');
  const why = say(L('This text is part of every request of a session, so it is read again on each turn, whether Troy is used or not.',
    '이 텍스트는 세션의 모든 요청에 실립니다. Troy를 쓰든 안 쓰든 턴마다 다시 읽힙니다.'));
  if (!surface) {
    // An older server: what the log measured per server start is all there is.
    const measured = measuredPerStart(stats);
    return card(title, L('instructions and tool listing, as sent', '안내문과 도구 목록 (전송 기준)'),
      measured != null
        ? figure(tokens(measured), L('per server start, as measured in the usage log', '서버를 한 번 시작할 때, 사용 기록에서 잰 값'))
        : h('p', { class: 'usage-missing' }, L('This version of Troy does not report it.', '이 버전의 Troy는 이 값을 알려 주지 않습니다.')),
      why);
  }
  const names = surface.alwaysLoaded.tools;
  return card(title, L('measured from this version of Troy', '이 버전의 Troy에서 잰 값'),
    figure(tokens(surface.every.tokens), L('in every session', '세션마다'), L(`exactly ${chars(surface.every.chars)}`, `정확히는 ${chars(surface.every.chars)}`)),
    h('div', { class: 'usage-facts' },
      fact(L('Instructions', '안내문'), [tokens(surface.instructions.tokens), h('span', { class: 'usage-exact' }, chars(surface.instructions.chars))]),
      fact(L('Tool definitions loaded up front', '처음부터 불러오는 도구 정의'),
        [tokens(surface.alwaysLoaded.tokens), h('span', { class: 'usage-exact' }, chars(surface.alwaysLoaded.chars))],
        names.length > 0 ? names.join(', ') : null),
      surface.everything && fact(L('A client that loads every definition', '모든 정의를 불러오는 클라이언트'),
        [tokens(surface.everything.tokens), h('span', { class: 'usage-exact' }, chars(surface.everything.chars))],
        surface.allTools.tools != null ? L(`instructions and all ${surface.allTools.tools} tools`, `안내문과 도구 ${surface.allTools.tools}개 전부`) : null)),
    why);
}

function hookCard(stats, days) {
  const hook = hookFigures(stats);
  const title = L('Injected at session start', '세션 시작 때 넣는 양');
  const why = say(L('The session-start hook prints the project\'s state before the first turn. It runs when a session starts, and again after a resume or a compaction.',
    '세션 시작 훅은 첫 턴 전에 프로젝트 상태를 출력합니다. 세션을 시작할 때 실행되고, 재개하거나 압축한 뒤에도 다시 실행됩니다.'));
  if (hook.runs === 0) {
    return card(title, period(days),
      h('p', { class: 'usage-missing' }, L(`The session-start hook did not run ${inPeriod(days)}. Claude Code and Codex get it when they are connected.`,
        `${inPeriod(days)} 세션 시작 훅이 실행되지 않았습니다. Claude Code와 Codex는 연결할 때 훅이 함께 추가됩니다.`)),
      why);
  }
  const sourceName = (name) => ({
    startup: L('new session', '새 세션'), resume: L('resumed session', '재개한 세션'), compact: L('after a compaction', '압축한 뒤'), clear: L('after a clear', '비운 뒤'),
  }[name] ?? name);
  return card(title, period(days),
    hook.perRun != null && figure(tokens(hook.perRun), hook.printed != null ? L('per run that printed something', '출력이 있었던 실행 한 번에') : L('per run', '실행 한 번에')),
    h('div', { class: 'usage-facts' },
      fact(L('Hook runs', '훅 실행'), L(n(hook.runs, 'run'), `${count(hook.runs)}회`),
        hook.sources.length > 0 ? hook.sources.map((item) => `${sourceName(item.name)}\u00a0${count(item.count)}`).join(', ') : null),
      hook.silent != null && fact(L('Printed nothing', '아무것도 출력하지 않음'), L(n(hook.silent, 'run'), `${count(hook.silent)}회`),
        L('a folder with no project costs nothing', '프로젝트가 없는 폴더에서는 비용이 없습니다')),
      hook.tokens != null && fact(L('All runs together', '모든 실행 합계'), tokens(hook.tokens))),
    why);
}

function callsCard(stats, days) {
  const { rows, total, protocolErrors } = toolRows(stats);
  const title = L('Tool calls', '도구 호출');
  const why = say(L('Every call is a round trip that makes the model read the conversation again, so fewer, fuller calls cost less than many small ones.',
    '호출은 매번 모델이 대화를 다시 읽는 왕복입니다. 작은 호출을 여러 번 하는 것보다 내용이 충실한 호출 몇 번이 비용이 덜 듭니다.'));
  if (rows.length === 0) {
    return card(title, period(days), h('p', { class: 'usage-missing' }, L(`No tool was called ${inPeriod(days)}.`, `${inPeriod(days)} 호출된 도구가 없습니다.`)), why);
  }
  const head = (label, unit) => h('th', { scope: 'col', class: unit != null ? 'is-number' : null }, label, unit && h('span', { class: 'usage-th-unit' }, unit));
  const estimate = L('est. tokens', '추정 토큰');
  return card(title, period(days),
    h('div', { class: 'usage-table-wrap' },
      h('table', { class: 'usage-table' },
        h('thead', null, h('tr', null,
          head(L('Tool', '도구')), head(L('Calls', '호출'), ''), head(L('Errors', '오류'), ''),
          head(L('Returned', '반환'), estimate), head(L('Arguments', '인자'), estimate), head(L('Typical time', '보통 걸린 시간'), ''))),
        h('tbody', null, rows.map((row) => h('tr', { key: row.name },
          h('th', { scope: 'row' }, h('code', null, row.name)),
          h('td', { class: 'is-number' }, count(row.calls)),
          h('td', { class: cx('is-number', row.errors > 0 && 'has-errors') }, count(row.errors)),
          h('td', { class: 'is-number' }, `~${count(row.resultTokens)}`),
          h('td', { class: 'is-number' }, `~${count(row.argumentTokens)}`),
          h('td', {
            class: 'is-number',
            title: row.p95Micros != null ? L(`Half of the calls took at most this long; 95 in 100 took at most ${duration(row.p95Micros)}.`, `호출의 절반이 이 시간 안에 끝났고, 100번 중 95번은 ${duration(row.p95Micros)} 안에 끝났습니다.`) : null,
          }, duration(row.medianMicros))))),
        rows.length > 1 && h('tfoot', null, h('tr', null,
          h('th', { scope: 'row' }, L('All tools', '모든 도구')),
          h('td', { class: 'is-number' }, count(total.calls)),
          h('td', { class: 'is-number' }, count(total.errors)),
          h('td', { class: 'is-number' }, `~${count(total.resultTokens)}`),
          h('td', { class: 'is-number' }, `~${count(total.argumentTokens)}`),
          h('td', null))))),
    protocolErrors > 0 && h('p', { class: 'usage-note' }, L(`${protocolErrors === 1 ? '1 more call' : `${count(protocolErrors)} more calls`} reached no tool: an unknown name, or arguments that could not be read.`,
      `이 밖에 ${count(protocolErrors)}번의 호출은 어떤 도구에도 닿지 못했습니다. 이름이 틀렸거나 인자를 읽을 수 없었습니다.`)),
    why);
}

function totalBand(stats, days) {
  const total = tokenParts(stats);
  if (!total || total.total <= 0) return null;
  const names = {
    fixed: L('Instructions and tool listing, as sent', '안내문과 도구 목록 (전송 기준)'), hook: L('Session-start hook', '세션 시작 훅'),
    results: L('Tool results', '도구 결과'), arguments: L('Tool arguments', '도구 인자'),
  };
  const parts = total.parts.filter((part) => part.tokens > 0);
  return h('section', { class: 'usage-total', 'aria-label': L('All of it together', '전체 합계') },
    h('div', { class: 'usage-total-head' },
      h('span', { class: 'usage-total-label' }, L(`Everything Troy put into agents' context ${inPeriod(days)}`, `${inPeriod(days)} Troy가 에이전트의 컨텍스트에 넣은 전체 양`)),
      h('span', { class: 'usage-total-number' }, tokens(total.total))),
    h('div', { class: 'usage-stack', role: 'img', 'aria-label': parts.map((part) => `${names[part.key]} ${percent(part.ratio)}`).join(', ') },
      parts.map((part) => h('span', { class: `usage-stack-part part-${part.key}`, key: part.key, style: { width: `${part.ratio * 100}%` }, title: `${names[part.key]}: ${tokens(part.tokens)}` }))),
    h('div', { class: 'usage-legend' }, parts.map((part) => h('span', { class: 'usage-legend-item', key: part.key },
      h('span', { class: `usage-swatch part-${part.key}`, 'aria-hidden': 'true' }),
      h('span', { class: 'usage-legend-name' }, names[part.key]),
      h('span', { class: 'usage-legend-value' }, `${tokens(part.tokens)}, ${percent(part.ratio)}`)))),
    h('p', { class: 'usage-note' }, L('Instructions and definitions are counted once per server start. A client sends them again with every request, which this log cannot see, so the real figure is higher.',
      '안내문과 정의는 서버를 시작할 때 한 번만 셉니다. 클라이언트는 요청마다 다시 보내지만 이 기록으로는 알 수 없으므로 실제 수치는 더 큽니다.')));
}

// MARK: Is it used

function useCard({ label, pair, sentence, low, none, extra = null }) {
  if (!pair) {
    return h('article', { class: 'use-card is-unknown' },
      h('h3', { class: 'use-label' }, label),
      h('p', { class: 'use-unknown' }, L('This usage log does not count it yet. It is counted from the next sessions on, once every connected client runs the current Troy.',
        '이 사용 기록에는 아직 이 값이 없습니다. 연결된 클라이언트가 모두 최신 Troy를 실행하면 다음 세션부터 집계됩니다.')),
      h('p', { class: 'use-low' }, low));
  }
  if (pair.of === 0) {
    return h('article', { class: 'use-card is-unknown' }, h('h3', { class: 'use-label' }, label), h('p', { class: 'use-unknown' }, none), h('p', { class: 'use-low' }, low));
  }
  return h('article', { class: 'use-card' },
    h('h3', { class: 'use-label' }, label),
    h('div', { class: 'use-figure' },
      h('span', { class: 'use-percent' }, percent(pair.ratio)),
      h('span', { class: 'use-fraction' }, L(`${count(pair.part)} of ${count(pair.of)} records`, `기록 ${count(pair.of)}개 중 ${count(pair.part)}개`))),
    bar(pair.ratio, { tone: 'use' }),
    h('p', { class: 'use-sentence' }, sentence),
    h('p', { class: 'use-low' }, low),
    extra && h('p', { class: 'use-low' }, extra));
}

function useSection(stats, days) {
  const use = useFigures(stats);
  const shown = use.followedUp;
  const saved = use.reused;
  return h('section', { class: 'use', 'aria-label': L('Is it used?', '실제로 쓰이나요?') },
    h('header', { class: 'use-head' },
      h('h2', { class: 'use-title' }, L('Is it used?', '실제로 쓰이나요?')),
      h('p', { class: 'use-lead' }, L('The two honest measures of whether the cost above is worth paying.', '위의 비용을 치를 만한지 알려 주는 가장 솔직한 지표 두 가지입니다.'))),
    h('div', { class: 'use-cards' },
      useCard({
        label: L('Shown to agents, then followed up', '에이전트에게 보여 준 뒤 실제로 다룬 기록'),
        pair: shown,
        sentence: shown && L(`Of ${count(shown.of)} records shown to agents ${inPeriod(days)} (at session start, by troy_context or troy_search), ${count(shown.part)} were followed up in the same session: read, updated or linked.`,
          `${inPeriod(days)} 에이전트에게 보여 준 기록 ${count(shown.of)}개(세션 시작, troy_context, troy_search) 가운데 ${count(shown.part)}개를 같은 세션에서 읽거나 고치거나 연결했습니다.`),
        low: L('A low share means state is delivered but ignored.', '비율이 낮으면 상태를 전달해도 쓰이지 않는다는 뜻입니다.'),
        none: L(`No records were shown to agents ${inPeriod(days)}.`, `${inPeriod(days)} 에이전트에게 보여 준 기록이 없습니다.`),
      }),
      useCard({
        label: L('Saved, then used again', '저장한 뒤 다시 쓰인 기록'),
        pair: saved,
        sentence: saved && L(`Of ${count(saved.of)} records saved ${inPeriod(days)}, ${count(saved.part)} were used again by a later session: shown, read, updated or linked.`,
          `${inPeriod(days)} 저장한 기록 ${count(saved.of)}개 가운데 ${count(saved.part)}개가 이후 세션에서 다시 쓰였습니다(표시, 읽기, 수정, 연결).`),
        low: L('A low share means memory is written and never read.', '비율이 낮으면 기억을 쌓기만 하고 읽지 않는다는 뜻입니다.'),
        none: L(`No records were saved ${inPeriod(days)}.`, `${inPeriod(days)} 저장한 기록이 없습니다.`),
        extra: days <= 7 ? L('What was saved in the last few days has had little time to be read again: a longer period says more.', '최근 며칠 사이에 저장한 기록은 다시 읽힐 시간이 부족했습니다. 기간을 길게 잡으면 더 정확합니다.') : null,
      })));
}

// MARK: The rest: sessions, coordination, growth, days

function sessionsCard(stats, days) {
  const sessions = sessionFigures(stats);
  return card(L('Sessions', '세션'), period(days),
    figure(count(sessions.starts), L('server starts', '서버 시작'), L('one for each session of a client', '클라이언트 세션 하나에 한 번')),
    sessions.clients.length > 0 && h('div', { class: 'usage-shares' }, sessions.clients.map((client) => h('div', { class: 'usage-share', key: client.name },
      h('span', { class: 'usage-share-name' }, client.name),
      bar(client.ratio),
      h('span', { class: 'usage-share-value' }, L(n(client.count, 'session'), `세션 ${count(client.count)}개`), h('span', { class: 'usage-exact' }, percent(client.ratio)))))),
    sessions.withCall != null && sessions.starts > 0 && h('div', { class: 'usage-facts' },
      fact(L('Made at least one tool call', '도구를 한 번 이상 호출'), [L(`${count(sessions.withCall)} of ${count(sessions.starts)} sessions`, `세션 ${count(sessions.starts)}개 중 ${count(sessions.withCall)}개`),
        h('span', { class: 'usage-exact' }, percent(sessions.withCallRatio))])),
    sessions.runningBefore > 0 && h('p', { class: 'usage-note' }, L(`${count(sessions.runningBefore)} more ${sessions.runningBefore === 1 ? 'session' : 'sessions'} started before this period and made calls in it.`,
      `이 밖에 ${count(sessions.runningBefore)}개는 기간 전에 시작해 기간 중에 호출했습니다.`)),
    say(L('A session that calls nothing still carries the instructions and definitions.', '아무것도 호출하지 않은 세션에도 안내문과 정의는 실립니다.')));
}

function coordinationCard(stats, days) {
  const c = coordinationFigures(stats);
  const kindName = (name) => ({
    pathOverlap: L('same files', '같은 파일'), unfinishedDependency: L('waits on unfinished work', '끝나지 않은 작업 대기'), conflict: L('conflicting records', '충돌하는 기록'),
  }[name] ?? name);
  const times = (value) => L(value === 1 ? 'once' : n(value, 'time'), `${count(value)}회`);
  return card(L('Coordination', '협업 조율'), period(days),
    h('div', { class: 'usage-facts' },
      fact(L('Claims', '작업 맡기'), times(c.claims), L('an agent marked a record as in progress', '에이전트가 기록을 진행 중으로 표시')),
      fact(L('Refused claims', '거절된 맡기'), times(c.refused), L('the record was held by another session', '다른 세션이 맡고 있던 기록')),
      fact(L('Takeovers', '넘겨받기'), times(c.takeovers), L('a claim taken from a session that was gone', '끝난 세션의 담당을 넘겨받음')),
      fact(L('Warnings on save or update', '저장이나 수정 때 경고'), times(c.warned),
        c.kinds.length > 0 ? c.kinds.map((item) => `${kindName(item.name)}\u00a0${count(item.count)}`).join(', ') : null),
      fact(L('Similar records pointed out', '비슷한 기록 안내'), times(c.similar), L('on a save, before a duplicate is made', '저장할 때, 중복이 생기기 전에')),
      fact(L('Exact repeats not stored twice', '같은 기록 다시 저장 방지'), times(c.duplicates))),
    say(L('Where several agents work on one project, this is Troy keeping them out of each other\'s way.', '여러 에이전트가 한 프로젝트에서 일할 때 Troy가 서로 겹치지 않게 조율한 횟수입니다.')));
}

function growthCard(stats, days) {
  const growth = growthFigures(stats);
  const title = L('What was added', '새로 쌓인 내용');
  if (!growth) {
    return card(title, period(days), h('p', { class: 'usage-missing' }, L('The database could not be read for these numbers.', '데이터베이스를 읽지 못해 이 수치를 낼 수 없습니다.')));
  }
  return card(title, L(`${period(days)}, from the database`, `${period(days)}, 데이터베이스 기준`),
    figure(count(growth.records), L('records created', '새 기록')),
    growth.kinds.length > 0 && h('div', { class: 'usage-kinds' }, growth.kinds.map((item) => h('span', { class: 'usage-kind', key: item.kind },
      kindIcon(item.kind), L(`${count(item.count)} ${(item.count === 1 ? kindName(item.kind) : kindPlural(item.kind)).toLowerCase()}`, `${kindPlural(item.kind)} ${count(item.count)}`)))),
    h('div', { class: 'usage-facts' },
      fact(L('Links created', '새 연결'), L(n(growth.links, 'link'), `${count(growth.links)}개`)),
      fact(L('Projects created', '새 프로젝트'), L(n(growth.projects, 'project'), `${count(growth.projects)}개`))),
    say(L('Memory that grows is only worth its cost if it is read: see the second measure above.', '쌓인 기억은 다시 읽힐 때만 값을 합니다. 위의 두 번째 지표를 함께 보세요.')));
}

function dailyChart(stats, days) {
  const series = dailySeries(stats);
  if (series.days.length === 0) return null;
  const top = niceCeiling(series.max);
  const slots = series.days.length;
  const height = 100;
  const title = L('Tool calls per day', '날짜별 도구 호출');
  const marks = [series.days[0], series.days[Math.floor((slots - 1) / 2)], series.days[slots - 1]];
  return card(title, period(days),
    h('div', { class: 'usage-chart' },
      h('div', { class: 'usage-chart-scale', 'aria-hidden': 'true' }, h('span', null, L(`${count(top)} calls`, `${count(top)}회`)), h('span', null, '0')),
      s('svg', {
        class: 'usage-chart-bars', viewBox: `0 0 ${slots * 10} ${height}`, preserveAspectRatio: 'none', role: 'img',
        'aria-label': L(`${title}, ${period(days)}: between 0 and ${count(series.max)} calls a day.`, `${title}, ${period(days)}: 하루 0회에서 ${count(series.max)}회 사이.`),
      },
      series.days.map((item, index) => {
        const tall = top > 0 ? (item.calls / top) * height : 0;
        // A day with nothing still gets a mark on the baseline, so the days can be counted.
        const drawn = Math.max(tall, 1);
        return s('rect', {
          key: item.date, class: cx('usage-chart-bar', item.calls === 0 && 'is-empty'), x: index * 10 + 1.5, width: 7, y: height - drawn, height: drawn, rx: 1,
        }, s('title', null, L(`${dateLabel(item.date)}: ${count(item.calls)} tool calls, ${count(item.starts)} server starts, ~${count(item.tokens)} tokens`,
          `${dateLabel(item.date)}: 도구 호출 ${count(item.calls)}회, 서버 시작 ${count(item.starts)}회, 약 ${count(item.tokens)}토큰`)));
      })),
      h('div', { class: 'usage-chart-days', 'aria-hidden': 'true' }, marks.map((item, index) => h('span', { key: `${index}-${item.date}` }, dateLabel(item.date))))));
}

// MARK: The page

function periodSwitch(route) {
  return h('nav', { class: 'segmented usage-period', 'aria-label': L('Period', '기간') }, PERIODS.map((days) => h('a', {
    class: cx('segment', route.days === days && 'is-on'), key: days, href: formatRoute({ view: 'insights', days }), 'aria-current': route.days === days ? 'true' : null,
  }, L(`${days} days`, `${days}일`))));
}

function heading(route, stats = null) {
  return h('header', { class: 'usage-head' },
    h('div', { class: 'usage-head-text' },
      h('h2', { class: 'usage-heading' }, L('What Troy costs, and whether it is used', 'Troy에 드는 비용과 실제 쓰임')),
      h('p', { class: 'usage-lead' },
        stats && h('strong', null, `${rangeText(stats, route.days)}. `),
        L('Troy cannot measure what a session would have cost without it, so nothing on this page is a saving. It shows what Troy puts into your agents\' context, and whether they use what it shows and stores.',
          'Troy 없이 세션에 얼마가 들었을지는 잴 수 없어서, 이 화면에 절감량은 없습니다. Troy가 에이전트의 컨텍스트에 넣는 양과, 에이전트가 그것을 실제로 쓰는지를 보여 줍니다.'))),
    periodSwitch(route));
}

/** A few lines for someone who has never seen this page. */
function readingGuide() {
  const item = (name, text) => h('li', { class: 'usage-guide-item' }, h('strong', null, name), h('span', null, text));
  return h('section', { class: 'usage-guide', 'aria-label': L('How to read this page', '이 화면 읽는 법') },
    h('h3', { class: 'usage-guide-title' }, icon('info', { size: 14 }), L('How to read this page', '이 화면 읽는 법')),
    h('ol', { class: 'usage-guide-list' },
      item(L('Cost first.', '먼저 비용.'), L('The top row is the text Troy adds to a session, in estimated tokens: always, at each session start, and with each call.',
        '첫 줄은 Troy가 세션에 더하는 텍스트를 추정 토큰으로 보여 줍니다. 항상 실리는 양, 세션을 시작할 때 넣는 양, 호출할 때마다 오가는 양입니다.')),
      item(L('Then use.', '다음은 쓰임.'), L('The two large numbers say whether agents act on what they are shown, and whether what they save is read again.',
        '큰 숫자 둘은 에이전트가 보여 준 것을 실제로 다루는지, 저장한 것이 다시 읽히는지를 알려 줍니다.')),
      item(L('Read them together.', '둘을 함께.'), L('High use at a modest cost is memory at work. A high cost with low use is overhead in those sessions.',
        '비용이 크지 않고 쓰임이 높으면 기억이 제 몫을 하는 것입니다. 비용은 큰데 쓰임이 낮으면 그 세션에는 부담일 뿐입니다.'))));
}

function noLog(stats, route) {
  return h('div', { class: 'insights', key: 'insights' },
    heading(route),
    emptyState({
      icon: 'insights',
      title: L('No usage log yet', '아직 사용 기록이 없습니다'),
      message: L('Troy starts a usage log the first time an AI client starts its MCP server. It stays on this computer and holds counts and sizes, never the text of your records. Connect a client and work in a session: this page then shows what Troy adds to it and whether that is used.',
        'AI 클라이언트가 Troy의 MCP 서버를 처음 시작할 때 사용 기록이 만들어집니다. 이 컴퓨터에만 남고, 기록의 본문이 아니라 횟수와 크기만 담습니다. 클라이언트를 연결해 세션에서 작업하면 Troy가 세션에 더하는 양과 그것이 쓰이는지가 여기에 나타납니다.'),
      actions: [
        h('a', { class: 'btn primary', href: '#/settings/clients' }, icon('plug'), h('span', { class: 'btn-label' }, L('Connect an AI client', 'AI 클라이언트 연결'))),
        typeof stats.log === 'string' && stats.log !== '' && h('button', {
          class: 'code-chip', type: 'button', title: L('Where the usage log will be. Click to copy.', '사용 기록이 만들어질 위치입니다. 눌러서 복사하세요.'),
          onClick: () => copy(stats.log, L('Path copied', '경로를 복사했습니다')),
        }, h('code', null, stats.log), icon('copy', { size: 14 })),
      ],
    }));
}

/** A server that was started without the usage summary (501): not a failure, nothing to retry. */
function notReported(route) {
  return h('div', { class: 'insights', key: 'insights' },
    heading(route),
    emptyState({
      icon: 'insights',
      title: L('Usage is not reported here', '여기서는 사용량을 볼 수 없습니다'),
      message: L('This Troy server does not report usage yet. Update Troy to see this page.',
        '이 Troy 서버는 아직 사용량을 알려 주지 않습니다. Troy를 업데이트하면 이 화면을 볼 수 있습니다.'),
    }));
}

export function InsightsView(route) {
  const entry = query(`/api/stats?days=${route.days}`);
  const stats = entry.data;
  if (stats === undefined) {
    if (entry.error?.status === 501) return notReported(route);
    return h('div', { class: 'insights', key: 'insights' }, heading(route), entry.error ? loadError(entry.error, () => retry(entry.path)) : skeleton(8));
  }
  if (stats.exists !== true) return noLog(stats, route);
  const days = typeof stats.days === 'number' ? stats.days : route.days;
  if (!hasUsage(stats)) {
    // A log that is there, with nothing in this period: what every session carries is still known.
    return h('div', { class: 'insights', key: 'insights' },
      heading(route, stats),
      h('div', { class: 'quiet-box' },
        h('span', { class: 'st st-idle' }, h('span', { class: 'st-ring' })),
        h('div', null,
          h('strong', null, L(`Nothing was logged ${inPeriod(days)}.`, `${inPeriod(days)} 기록된 사용 내역이 없습니다.`)),
          h('p', null, L('No AI client started Troy in this period. Choose a longer period, or come back after a session.', '이 기간에는 AI 클라이언트가 Troy를 시작하지 않았습니다. 기간을 늘리거나 세션을 진행한 뒤 다시 확인하세요.')))),
      h('div', { class: 'usage-row is-single' }, surfaceCard(stats)));
  }
  return h('div', { class: 'insights', key: 'insights' },
    heading(route, stats),
    h('p', { class: 'usage-tokens-note' }, icon('info', { size: 14 }), h('span', null, tokensNote(stats))),
    part(L('What it costs', '드는 비용'), L(`Text Troy adds to your agents' context, ${period(days)}`, `${period(days)} Troy가 에이전트의 컨텍스트에 더한 텍스트`),
      h('div', { class: 'usage-row' }, surfaceCard(stats), hookCard(stats, days)),
      callsCard(stats, days),
      totalBand(stats, days)),
    useSection(stats, days),
    part(L('Around it', '그 밖의 수치'), L('Who used Troy, how agents coordinated, and what was added', '누가 Troy를 썼는지, 에이전트끼리 어떻게 조율했는지, 무엇이 쌓였는지'),
      h('div', { class: 'usage-row is-three' }, sessionsCard(stats, days), coordinationCard(stats, days), growthCard(stats, days)),
      dailyChart(stats, days)),
    readingGuide(),
    h('p', { class: 'usage-foot' },
      L('The same numbers on the command line: ', '명령줄에서도 같은 수치를 볼 수 있습니다: '),
      button(`troy stats --days ${days}`, { small: true, kind: 'ghost', onClick: () => copy(`troy stats --days ${days}`, L('Command copied', '명령을 복사했습니다')) })));
}
