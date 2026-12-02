// Pieces every screen shares, so a record looks the same wherever it appears: the status
// glyph, the kind icon, the agent that holds it, tags, ages, empty states.

import { h, cx } from './dom.js';
import { icon } from './icons.js';
import { L } from './i18n.js';
import { age, ago, timestamp, agentParts, lasting } from './format.js';
import { hasEnded, titleParts } from './model.js';
import { releaseClaim } from './actions.js';

// MARK: Names

export function kindName(kind) {
  switch (kind) {
    case 'task': return L('Task', '할 일');
    case 'decision': return L('Decision', '결정');
    case 'note': return L('Note', '메모');
    case 'result': return L('Result', '결과');
    case 'prompt': return L('Prompt', '프롬프트');
    default: return kind;
  }
}

export function kindPlural(kind) {
  switch (kind) {
    case 'task': return L('Tasks', '할 일');
    case 'decision': return L('Decisions', '결정');
    case 'note': return L('Notes', '메모');
    case 'result': return L('Results', '결과');
    case 'prompt': return L('Prompts', '프롬프트');
    default: return kind;
  }
}

/** The name of a display state: the four statuses, plus 'ended', 'ready', 'blocked' and 'superseded'. */
export function stateName(state) {
  switch (state) {
    case 'doing': return L('In progress', '진행 중');
    case 'ended': return L('Session ended', '세션 종료');
    case 'ready': return L('Can start now', '바로 시작 가능');
    case 'blocked': return L('Waiting', '대기');
    case 'open': return L('Open', '열림');
    case 'done': return L('Done', '완료');
    case 'dropped': return L('Dropped', '중단');
    case 'superseded': return L('Replaced', '대체됨');
    default: return state;
  }
}

/** One sentence saying what a display state means, for tooltips. */
export function stateHint(state) {
  switch (state) {
    case 'doing': return L('Someone is working on it now.', '지금 누군가 작업하고 있습니다.');
    case 'ended': return L('Claimed, but the session that claimed it is gone. Nobody is working on it now.', '맡았던 세션이 끝났습니다. 지금은 아무도 작업하지 않습니다.');
    case 'ready': return L('An open task that waits on nothing.', '기다리는 것이 없는 할 일입니다.');
    case 'blocked': return L('Waits on work that is not finished.', '아직 끝나지 않은 작업을 기다립니다.');
    case 'open': return L('Current, and nobody is working on it.', '유효하지만 작업 중인 사람은 없습니다.');
    case 'done': return L('Finished.', '끝났습니다.');
    case 'dropped': return L('Abandoned or no longer valid.', '그만두었거나 더는 유효하지 않습니다.');
    case 'superseded': return L('A newer record replaces this one.', '더 새로운 기록이 이 기록을 대체했습니다.');
    default: return '';
  }
}

// MARK: Glyphs

/**
 * The status glyph: a pulsing blue point for work in progress, a grey pause for work whose
 * session has ended, a teal point for a task that can start, an amber hourglass for a blocked
 * one, a grey ring for open, a green check for done, a grey cross for dropped. The same
 * everywhere.
 */
export function stateGlyph(state, { stale = false, label = true } = {}) {
  const title = label ? stateName(state) : null;
  const common = { title, role: label ? 'img' : null, 'aria-label': title, 'aria-hidden': label ? null : 'true' };
  switch (state) {
    case 'doing':
      return h('span', { class: cx('st st-doing', stale && 'is-stale'), ...common }, h('span', { class: 'st-dot' }));
    case 'ended':
      return h('span', { class: 'st st-ended', ...common }, icon('ended', { size: 14 }));
    case 'ready':
      return h('span', { class: 'st st-ready', ...common }, h('span', { class: 'st-dot' }));
    case 'blocked':
      return h('span', { class: 'st st-blocked', ...common }, icon('blocked', { size: 14 }));
    case 'done':
      return h('span', { class: 'st st-done', ...common }, icon('done', { size: 14 }));
    case 'dropped':
      return h('span', { class: 'st st-dropped', ...common }, icon('dropped', { size: 14 }));
    case 'superseded':
      return h('span', { class: 'st st-superseded', ...common }, icon('replaced', { size: 14 }));
    default:
      return h('span', { class: 'st st-open', ...common }, h('span', { class: 'st-ring' }));
  }
}

/** The status as glyph and word. */
export function stateBadge(state, options = {}) {
  return h('span', { class: `state-badge state-${state}` }, stateGlyph(state, { ...options, label: false }), h('span', null, stateName(state)));
}

/**
 * The state a record shows where its links are not known (search results, linked records):
 * a status, 'ended' for work whose session is gone, 'superseded' for a replaced record.
 */
export function plainState(record) {
  if (hasEnded(record)) return 'ended';
  if (record.status === 'open') return record.isSuperseded ? 'superseded' : 'open';
  return record.status;
}

/** The glyph of a record by what is known from the record alone. */
export function recordGlyph(record, { label = true } = {}) {
  return stateGlyph(plainState(record), { stale: record.stale, label });
}

/** The kind as its small icon, in the kind's quiet tint. `tile` puts it on a soft square. */
export function kindIcon(kind, { tile = false, size = 16 } = {}) {
  return h('span', { class: cx('kind', `kind-${kind}`, tile && 'kind-tile'), title: kindName(kind) },
    icon(kind, { size, label: kindName(kind) }));
}

/** A small round separator between meta items. An element, not a character. */
export function sep() {
  return h('span', { class: 'sep', 'aria-hidden': 'true' });
}

// MARK: People and time

/**
 * Who holds or wrote a record. "claude-code/a3f" shows the client and, dimmer, the session;
 * the label "app" is the person using this app.
 */
export function agent(label, { glyph = true } = {}) {
  const parts = agentParts(label);
  if (parts.client === '') return h('span', { class: 'agent is-nobody' }, L('nobody', '담당 없음'));
  if (parts.isPerson) {
    return h('span', { class: 'agent is-person', title: L('Changed in this app', '이 앱에서 변경') },
      glyph && icon('person', { size: 13 }), h('span', { class: 'agent-client' }, L('you', '나')));
  }
  return h('span', { class: 'agent', title: label },
    glyph && icon('agent', { size: 13 }),
    h('span', { class: 'agent-client' }, parts.client),
    parts.session && h('span', { class: 'agent-session' }, '/' + parts.session));
}

/** An agent label as it reads inside a sentence: whoever works in this app is "you". */
export function agentName(label) {
  const parts = agentParts(label);
  if (parts.client === '') return '';
  return parts.isPerson ? L('you', '나') : String(label).trim();
}

/** A short age with the exact time on hover. */
export function ageLabel(moment, { phrase = false } = {}) {
  return h('time', { class: 'age', datetime: new Date(moment).toISOString(), title: timestamp(moment) },
    phrase ? ago(moment) : age(moment));
}

/** How long a claim has lasted, with when it was made on hover. */
export function claimAge(moment) {
  return h('time', { class: 'age', datetime: new Date(moment).toISOString(), title: L(`Claimed ${timestamp(moment)}`, `${timestamp(moment)}에 맡음`) },
    lasting(moment));
}

/** The small amber mark of a claim older than a day. */
export function staleMark() {
  return h('span', {
    class: 'stale-mark',
    title: L('Claimed more than 24 hours ago. It may have been abandoned.', '맡은 지 24시간이 넘었습니다. 멈춰 있을 수 있습니다.'),
  }, icon('clock', { size: 12 }), L('stale', '멈춘 듯'));
}

/** The calm mark of a claim whose session is gone. */
export function endedMark() {
  return h('span', { class: 'ended-mark', title: stateHint('ended') }, icon('ended', { size: 12 }), L('session ended', '세션 종료'));
}

/** In a sentence, after the name of whoever holds a record: says so when their session is gone. */
export function holderNote(record) {
  return hasEnded(record) ? L(', session ended', ', 세션 종료') : '';
}

/**
 * Ends a claim with one click: the record is open again and any agent can start it. Offered
 * where a claim is stale or its session is gone.
 */
export function releaseButton(record) {
  return h('button', {
    class: 'btn small release', type: 'button',
    title: L('Set it back to open, so it shows with the tasks that can start', '열림 상태로 되돌려 바로 시작할 수 있는 할 일로 보이게 합니다'),
    onClick: (event) => {
      // Inside a link or a row: releasing must not also open the record.
      event.preventDefault();
      event.stopPropagation();
      releaseClaim(record);
    },
  }, icon('release', { size: 14 }), h('span', { class: 'btn-label' }, L('Release', '담당 해제')));
}

// MARK: Small parts

export function tagChip(tag, { href = null, onClick = null, selected = false } = {}) {
  const content = [h('span', { class: 'tag-hash', 'aria-hidden': 'true' }, '#'), tag];
  if (href) return h('a', { class: cx('tag', selected && 'is-selected'), href, title: L(`Records tagged "${tag}"`, `"${tag}" 태그가 붙은 기록`) }, content);
  if (onClick) return h('button', { class: cx('tag', selected && 'is-selected'), type: 'button', onClick }, content);
  return h('span', { class: 'tag' }, content);
}

/**
 * A record's title for a list: its core in full strength and the rest quieter, so a long
 * agent-written title is understood at a glance and still says everything. One line that
 * ends in an ellipsis where the room does; `wrap` lets it take two lines.
 */
export function titleLine(record, { class: extra = '', wrap = false } = {}) {
  const parts = titleParts(record);
  return h('span', { class: cx('title-line', wrap && 'is-wrapping', extra), title: record.title },
    h('span', { class: 'title-head' }, parts.clause ? parts.head : parts.head + parts.tail),
    parts.clause && h('span', { class: 'title-tail' }, parts.tail));
}

/** `#42`, the way records are cited. */
export function recordId(id) {
  return h('span', { class: 'rid' }, `#${id}`);
}

/** Up to `limit` paths in monospace, then "+N". */
export function pathList(paths, limit = 3) {
  if (!paths || paths.length === 0) return null;
  const shown = paths.slice(0, limit);
  const rest = paths.length - shown.length;
  return h('span', { class: 'paths', title: paths.join('\n') },
    shown.map((path) => h('code', { class: 'path' }, path)),
    rest > 0 && h('span', { class: 'paths-more' }, `+${rest}`));
}

/**
 * A button.
 * @param {string|Node|(string|Node)[]} label
 * @param {{ icon?: string, onClick?: (event: Event) => void, kind?: 'primary'|'ghost'|'danger'|'danger-solid'|'', small?: boolean,
 *           disabled?: boolean, title?: string, type?: string, busy?: boolean, class?: string, [name: string]: any }} options
 */
export function button(label, { icon: name, onClick, kind = '', small = false, disabled = false, title, type = 'button', busy = false, class: extra = '', ...rest } = {}) {
  // A busy button stays enabled: disabling the focused element would drop the focus out of
  // its dialog. It ignores presses instead.
  const press = busy ? (event) => event.preventDefault() : onClick;
  return h('button', {
    class: cx('btn', kind, small && 'small', busy && 'is-busy', extra), type: busy ? 'button' : type, onClick: press, disabled, title,
    'aria-busy': busy ? 'true' : null, ...rest,
  }, name && icon(name, { size: small ? 14 : 16 }), label != null && label !== '' && h('span', { class: 'btn-label' }, label));
}

/** A button that is only an icon. `label` is what it says to a screen reader and on hover. */
export function iconButton(name, label, onClick, { small = false, class: extra = '', active = false, ...rest } = {}) {
  return h('button', {
    class: cx('icon-btn', small && 'small', active && 'is-active', extra), type: 'button', title: label, 'aria-label': label, onClick, ...rest,
  }, icon(name, { size: small ? 14 : 16 }));
}

/** What a screen shows when there is nothing to show: what that means and what to do next. */
export function emptyState({ icon: name = 'info', title, message, actions = null, compact = false }) {
  return h('div', { class: cx('empty', compact && 'is-compact') },
    h('div', { class: 'empty-icon' }, icon(name, { size: compact ? 18 : 22 })),
    h('div', { class: 'empty-text' },
      title && h('h3', { class: 'empty-title' }, title),
      message && h('p', { class: 'empty-message' }, message)),
    actions && h('div', { class: 'empty-actions' }, actions));
}

/**
 * The text for a failed request, in the language of the page. The server writes its messages in
 * English, so known cases get a translated text; others keep the server's own words.
 */
export function errorText(error) {
  if (!error) return '';
  if (error.status === 501) {
    return L('This Troy server does not support this yet. Update Troy to use it.', '이 Troy 서버는 아직 이 기능을 지원하지 않습니다. Troy를 업데이트하면 쓸 수 있습니다.');
  }
  if (error.status === 404 || error.kind === 'notFound') return L('It is not there any more.', '더 이상 존재하지 않습니다.');
  return error.message ?? '';
}

/** A failed load, with a way to try again (not offered when trying again cannot help). */
export function loadError(error, onRetry) {
  const final = error?.status === 501;
  return h('div', { class: 'load-error', role: 'alert' },
    icon('warning'),
    h('div', { class: 'load-error-text' },
      h('strong', null, L('This could not be loaded.', '불러오지 못했습니다.')),
      h('span', null, errorText(error))),
    onRetry && !final && button(L('Try again', '다시 시도'), { onClick: onRetry, small: true }));
}

/** Grey bars standing in for content that is on its way. Shown only if loading takes a moment. */
export function skeleton(rows = 4) {
  return h('div', { class: 'skeleton', 'aria-busy': 'true', 'aria-label': L('Loading', '불러오는 중') },
    Array.from({ length: rows }, (_, index) => h('div', { class: 'skeleton-row', style: { width: `${88 - ((index * 17) % 40)}%` } })));
}

/** A count with its noun, in both languages: counted(3, 'record', '기록') is "3 records" / "기록 3개". */
export function counted(count, english, korean, englishPlural = english + 's') {
  return L(`${count} ${count === 1 ? english : englishPlural}`, `${korean} ${count}개`);
}
