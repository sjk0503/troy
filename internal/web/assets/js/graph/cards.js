// The card of one record. Titles and labels come from agents, so every text is set with
// textContent and nothing here builds HTML from a string.

import { headlineOf } from './headline.js';
import { icon } from './icons.js';
import { plainPreview } from './preview.js';
import { doingCountText, kindName, progressDetail, progressShort, stateName, stateSentence, staleHint, staleText, stoppedCountText, stoppedHint, waitsOnText } from './text.js';

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}

/** What the card shows, as one string: when it is unchanged the card is left alone. */
export function cardSignature(node, placed, ctx) {
  const r = node.record;
  return JSON.stringify([
    placed.role,
    r.kind,
    node.state,
    r.headline ?? '',
    r.title,
    placed.role === 'center' ? r.preview ?? '' : '',
    r.assignee ?? '',
    r.status === 'doing' && r.claimedAt != null ? ctx.formatAge(r.claimedAt) : '',
    Boolean(r.stale),
    node.waiting ? node.waitsOn : [],
    node.progress ? [node.progress.done, node.progress.total, node.progress.doing, node.progress.stopped, node.progress.blocked, node.progress.ready] : null,
    node.conflicts.length,
    node.collisions.map((c) => c.id),
    r.projectId !== ctx.homeProject ? ctx.projectLabel(r.projectId) : '',
    placed.alsoPartOf ?? [],
    placed.also ?? [],
    ctx.language,
  ]);
}

function holdsWork(node) {
  return Boolean(node.progress && node.progress.total > 0);
}

/** Claimed: in progress, or stopped because the session that claimed it ended. The card names the holder. */
function isClaimed(node) {
  return node.state === 'doing' || node.state === 'stopped';
}

/** Class names that carry the status, the kind and the role of a card. */
export function cardClasses(node, placed) {
  // A parent with parts is not something to "start now": its parts are. It shows their progress instead.
  const look = holdsWork(node) && node.state === 'ready' ? 'open' : node.state;
  const classes = ['tg-node', `tg-node--${node.record.kind}`, `is-${look}`];
  if (placed.role === 'lane') classes.push('tg-node--lane');
  if (placed.role === 'group') classes.push('tg-node--group');
  if (placed.role === 'center') classes.push('tg-node--center');
  if (placed.role === 'hop') classes.push('tg-node--hop');
  if (node.record.stale) classes.push('is-stale');
  if (node.waiting) classes.push('is-waiting');
  if (node.conflicts.length || node.collisions.length) classes.push('has-alert');
  if (node.progress) classes.push('has-parts');
  return classes;
}

/** Fills a card element with what the record says now. */
export function fillCard(card, node, placed, ctx) {
  const { L, formatAge } = ctx;
  const r = node.record;
  const center = placed.role === 'center';
  card.textContent = '';

  // One step further out in the focus view: a single line with status, short title and number.
  if (placed.role === 'hop') {
    const status = el('span', `tg-status tg-status--${node.state}`);
    status.appendChild(icon(node.state));
    card.appendChild(status);
    card.appendChild(el('span', 'tg-hop-title', headlineOf(r)));
    card.appendChild(el('span', 'tg-id', `#${r.id}`));
    card.title = r.title;
    card.setAttribute('aria-label', `${kindName(L, r.kind)} #${r.id}: ${r.title}. ${stateSentence(L, node, formatAge)}`);
    return;
  }

  // Only work that someone is doing right now pulses.
  if (node.state === 'doing') card.appendChild(el('span', 'tg-node-halo'));

  const top = el('div', 'tg-node-top');
  const kind = el('span', `tg-kind tg-kind--${r.kind}`);
  kind.appendChild(icon(r.kind));
  top.appendChild(kind);
  if (center) {
    const lead = el('div', 'tg-node-lead');
    lead.appendChild(el('span', 'tg-node-kindname', kindName(L, r.kind)));
    lead.appendChild(el('span', 'tg-id', `#${r.id}`));
    top.appendChild(lead);
    card.appendChild(top);
    card.appendChild(el('div', 'tg-node-title', r.title));
    // The body may be Markdown; the card shows its words without the marks.
    const preview = plainPreview(r.preview);
    if (preview) card.appendChild(el('div', 'tg-node-preview', preview));
  } else {
    top.appendChild(el('div', 'tg-node-title', headlineOf(r)));
    card.appendChild(top);
  }

  const meta = el('div', 'tg-node-meta');
  const parent = holdsWork(node);
  const ownState = parent && (node.state === 'ready' || node.state === 'open') ? null : node.state;
  if (ownState) {
    const status = el('span', `tg-status tg-status--${ownState}`);
    status.appendChild(icon(ownState));
    let words;
    if (ownState === 'doing' || ownState === 'stopped') {
      words = r.assignee || stateName(L, ownState);
      if (ownState === 'stopped') status.title = stoppedHint(L);
    } else if (ownState === 'blocked') {
      // A parent also has to say how far its parts are: the short form leaves room for that.
      words = parent ? node.waitsOn.map((id) => `#${id}`).slice(0, 2).join(' ') + (node.waitsOn.length > 2 ? ` +${node.waitsOn.length - 2}` : '') : waitsOnText(L, node.waitsOn);
      status.title = waitsOnText(L, node.waitsOn);
    } else if (ownState === 'open') words = center ? stateName(L, 'open') : kindName(L, r.kind);
    else words = stateName(L, ownState);
    status.appendChild(el('span', 'tg-status-text', words));
    meta.appendChild(status);
  } else {
    // What it contains says more than its own status.
    const status = el('span', 'tg-status tg-status--parts');
    status.appendChild(icon('parts'));
    status.appendChild(el('span', 'tg-status-text', progressShort(L, node.progress)));
    status.title = progressDetail(L, node.progress);
    meta.appendChild(status);
  }

  const claimed = isClaimed(node);
  if (claimed) {
    if (r.claimedAt != null) meta.appendChild(el('span', 'tg-meta-age', formatAge(r.claimedAt)));
    // A claim whose session ended says so; "stale" is only a guess for claims nobody can check.
    if (node.state === 'doing' && r.stale) {
      const flag = el('span', 'tg-flag tg-flag--stale');
      flag.appendChild(icon('stale'));
      flag.appendChild(el('span', '', staleText(L)));
      flag.title = staleHint(L);
      meta.appendChild(flag);
    }
    // The centre card has room for the words in its strip; a small card carries them on its upper edge.
    if (node.state === 'stopped' && center) {
      const flag = el('span', 'tg-flag tg-flag--ended', stateName(L, 'stopped'));
      flag.title = stoppedHint(L);
      meta.appendChild(flag);
    }
  }
  if (parent) {
    if (ownState) {
      const progress = el('span', 'tg-meta-progress', `${node.progress.done}/${node.progress.total}`);
      progress.title = progressDetail(L, node.progress);
      meta.appendChild(progress);
    }
    // What its parts are up to: in progress now, and stopped because a session ended, each on its own.
    if (node.progress.doing > 0 && !claimed) {
      const doing = el('span', 'tg-meta-doing');
      doing.appendChild(el('span', 'tg-meta-doing-dot'));
      doing.appendChild(el('span', '', doingCountText(L, node.progress.doing)));
      meta.appendChild(doing);
    }
    if (node.progress.stopped > 0 && !claimed) {
      const stopped = el('span', 'tg-meta-stopped');
      stopped.appendChild(icon('stopped'));
      stopped.appendChild(el('span', '', String(node.progress.stopped)));
      stopped.title = stoppedCountText(L, node.progress.stopped);
      meta.appendChild(stopped);
    }
  }
  if (r.projectId !== ctx.homeProject) {
    const project = el('span', 'tg-meta-project');
    project.appendChild(icon('folder'));
    project.appendChild(el('span', '', ctx.projectLabel(r.projectId)));
    project.title = L('In another project', '다른 프로젝트의 기록');
    meta.appendChild(project);
  }
  if (placed.alsoPartOf && placed.alsoPartOf.length) {
    const also = el('span', 'tg-meta-also');
    also.appendChild(icon('parts'));
    also.appendChild(el('span', '', placed.alsoPartOf.map((id) => `#${id}`).join(', ')));
    // Korean particles change with the sound of the number before them, so the numbers come last.
    also.title = L(`Also part of ${placed.alsoPartOf.map((id) => `#${id}`).join(', ')}`, `다른 상위도 있음: ${placed.alsoPartOf.map((id) => `#${id}`).join(', ')}`);
    meta.appendChild(also);
  }
  meta.appendChild(el('span', 'tg-meta-space'));
  if (!center) meta.appendChild(el('span', 'tg-id', `#${r.id}`));
  card.appendChild(meta);

  if (node.progress && node.progress.total > 0) {
    const bar = el('div', 'tg-node-bar');
    for (const [key, count] of [['done', node.progress.done], ['doing', node.progress.doing], ['stopped', node.progress.stopped], ['blocked', node.progress.blocked], ['ready', node.progress.ready]]) {
      if (!count) continue;
      const part = el('i', `tg-node-bar-${key}`);
      part.style.width = `${(count / node.progress.total) * 100}%`;
      bar.appendChild(part);
    }
    card.appendChild(bar);
  }

  // Claimed, yet something it needs is not finished: an hourglass where the amber edge arrives.
  if (claimed && node.waiting) {
    const wait = el('span', 'tg-node-wait');
    wait.appendChild(icon('blocked'));
    wait.title = waitsOnText(L, node.waitsOn);
    card.appendChild(wait);
  }

  // Stopped because the session that claimed it ended: said in words, on the card's upper edge.
  if (node.state === 'stopped' && !center) {
    const ended = el('span', 'tg-node-ended', stateName(L, 'stopped'));
    ended.title = stoppedHint(L);
    card.appendChild(ended);
  }

  if (node.conflicts.length || node.collisions.length) {
    const alert = el('span', 'tg-node-alert');
    alert.appendChild(icon('warning'));
    const reasons = [];
    if (node.conflicts.length) reasons.push(L(`Conflicts with ${node.conflicts.map((id) => `#${id}`).join(', ')}`, `충돌: ${node.conflicts.map((id) => `#${id}`).join(', ')}`));
    for (const hit of node.collisions) reasons.push(L(`Same files as #${hit.id}: ${hit.paths.join(', ')}`, `같은 파일 작업 중: #${hit.id} (${hit.paths.join(', ')})`));
    alert.title = reasons.join('\n');
    card.appendChild(alert);
  }

  // The full title is what a pointer and a screen reader get.
  const sentence = stateSentence(L, node, formatAge);
  card.title = r.title;
  card.setAttribute('aria-label', `${kindName(L, r.kind)} #${r.id}: ${r.title}. ${sentence}`);
}
