// The card of one record. Titles and labels come from agents, so every text is set with
// textContent and nothing here builds HTML from a string.

import { headlineOf } from './headline.js';
import { icon } from './icons.js';
import { doingCountText, kindName, progressText, stateName, stateSentence, staleHint, staleText, waitsOnText } from './text.js';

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
    node.progress ? [node.progress.done, node.progress.total, node.progress.doing] : null,
    node.conflicts.length,
    node.collisions.map((c) => c.id),
    r.projectId !== ctx.homeProject ? ctx.projectLabel(r.projectId) : '',
    placed.alsoPartOf ?? [],
    placed.also ?? [],
    ctx.language,
  ]);
}

/** Class names that carry the status, the kind and the role of a card. */
export function cardClasses(node, placed) {
  const classes = ['tg-node', `tg-node--${node.record.kind}`, `is-${node.state}`];
  if (placed.role === 'lane') classes.push('tg-node--lane');
  if (placed.role === 'group') classes.push('tg-node--group');
  if (placed.role === 'center') classes.push('tg-node--center');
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
    if (r.preview) card.appendChild(el('div', 'tg-node-preview', r.preview));
  } else {
    top.appendChild(el('div', 'tg-node-title', headlineOf(r)));
    card.appendChild(top);
  }

  const meta = el('div', 'tg-node-meta');
  const status = el('span', `tg-status tg-status--${node.state}`);
  status.appendChild(icon(node.state));
  let words;
  if (node.state === 'doing') words = r.assignee || stateName(L, 'doing');
  else if (node.state === 'blocked') words = waitsOnText(L, node.waitsOn);
  else if (node.state === 'open') words = center ? stateName(L, 'open') : kindName(L, r.kind);
  else words = stateName(L, node.state);
  status.appendChild(el('span', 'tg-status-text', words));
  meta.appendChild(status);

  if (node.state === 'doing') {
    if (r.claimedAt != null) meta.appendChild(el('span', 'tg-meta-age', formatAge(r.claimedAt)));
    if (r.stale) {
      const flag = el('span', 'tg-flag tg-flag--stale');
      flag.appendChild(icon('stale'));
      flag.appendChild(el('span', '', staleText(L)));
      flag.title = staleHint(L);
      meta.appendChild(flag);
    }
    if (node.waiting) {
      const wait = el('span', 'tg-flag tg-flag--wait');
      wait.appendChild(icon('blocked'));
      wait.appendChild(el('span', '', `#${node.waitsOn[0]}${node.waitsOn.length > 1 ? ` +${node.waitsOn.length - 1}` : ''}`));
      wait.title = waitsOnText(L, node.waitsOn);
      meta.appendChild(wait);
    }
  }
  if (node.progress && node.progress.total > 0) {
    const progress = el('span', 'tg-meta-progress', `${node.progress.done}/${node.progress.total}`);
    progress.title = progressText(L, node.progress);
    meta.appendChild(progress);
    if (node.progress.doing > 0 && (placed.role === 'lane' || center)) {
      meta.appendChild(el('span', 'tg-meta-doing', doingCountText(L, node.progress.doing)));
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
    also.title = L(`Also part of ${placed.alsoPartOf.map((id) => `#${id}`).join(', ')}`, `${placed.alsoPartOf.map((id) => `#${id}`).join(', ')}에도 속함`);
    meta.appendChild(also);
  }
  meta.appendChild(el('span', 'tg-meta-space'));
  if (!center) meta.appendChild(el('span', 'tg-id', `#${r.id}`));
  card.appendChild(meta);

  if (node.progress && node.progress.total > 0) {
    const bar = el('div', 'tg-node-bar');
    for (const [key, count] of [['done', node.progress.done], ['doing', node.progress.doing], ['blocked', node.progress.blocked], ['ready', node.progress.ready]]) {
      if (!count) continue;
      const part = el('i', `tg-node-bar-${key}`);
      part.style.width = `${(count / node.progress.total) * 100}%`;
      bar.appendChild(part);
    }
    card.appendChild(bar);
  }

  if (node.conflicts.length || node.collisions.length) {
    const alert = el('span', 'tg-node-alert');
    alert.appendChild(icon('warning'));
    const reasons = [];
    if (node.conflicts.length) reasons.push(L(`Conflicts with ${node.conflicts.map((id) => `#${id}`).join(', ')}`, `${node.conflicts.map((id) => `#${id}`).join(', ')}와 충돌`));
    for (const hit of node.collisions) reasons.push(L(`Same files as #${hit.id}: ${hit.paths.join(', ')}`, `#${hit.id}와 같은 파일 작업 중: ${hit.paths.join(', ')}`));
    alert.title = reasons.join('\n');
    card.appendChild(alert);
  }

  // The full title is what a pointer and a screen reader get.
  const sentence = stateSentence(L, node, formatAge);
  card.title = r.title;
  card.setAttribute('aria-label', `${kindName(L, r.kind)} #${r.id}: ${r.title}. ${sentence}`);
}
