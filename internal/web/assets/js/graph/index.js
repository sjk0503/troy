// The graph module of the Troy web app.
//
//   createGraph(container, options) -> { update, fit, centerOn, destroy }
//
// Two views of the same records:
//   flow   the whole project laid out by the flow of work (flow-layout.js)
//   focus  one record and its neighbours, each kind in a fixed place (focus-layout.js)
//
// The module owns everything inside its container and reads only CSS variables from
// tokens.css. It fetches nothing: the host passes records and links and gets callbacks.
// Cards are HTML (crisp text that wraps and themes with CSS) over one SVG layer of edges,
// inside a single transformed "world".

import { cardClasses, cardSignature, fillCard } from './cards.js';
import { layoutFlow } from './flow-layout.js';
import { layoutFocus } from './focus-layout.js';
import { icon, svgElement } from './icons.js';
import { RELATIONS, buildModel, otherEnd, selectVisible } from './model.js';
import * as T from './text.js';
import { MAX_SCALE, MIN_SCALE, createViewport } from './viewport.js';

const DEFAULT_PREFS = { showFinished: false, showUnlinked: false, hiddenRelations: [], legendCollapsed: false };
const WHOLE_FITS_FROM = 0.72; // show everything at once when it stays at least this large
const COMFORTABLE = 0.9; // otherwise open at this scale, around the work in progress
const CULL_FROM = 500; // with fewer cards everything stays mounted
const HOVER_DWELL = 110;
const NARROW = 1040; // below this width the focus view uses the smaller measures, and a selected record is framed with its neighbours
const READABLE = 0.6; // the smallest scale at which a selected record is framed with its neighbours
const COMPACT_FOCUS = { nodeW: 206, centerW: 300, sideGap: 84, margin: 18, bandGap: 52 };

function h(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}

function button(className, label, onClick) {
  const b = h('button', className);
  b.type = 'button';
  if (label != null) b.appendChild(h('span', 'tg-btn-label', label));
  if (onClick) b.addEventListener('click', onClick);
  return b;
}

function cleanPrefs(prefs) {
  const p = prefs && typeof prefs === 'object' ? prefs : {};
  return {
    showFinished: Boolean(p.showFinished),
    showUnlinked: Boolean(p.showUnlinked),
    hiddenRelations: Array.isArray(p.hiddenRelations) ? p.hiddenRelations.filter((r) => RELATIONS.includes(r)) : [],
    legendCollapsed: Boolean(p.legendCollapsed),
  };
}

/** The choices that change what is laid out; folding the legend changes none of it. */
function layoutPrefs(prefs) {
  return JSON.stringify([prefs.showFinished, prefs.showUnlinked, prefs.hiddenRelations]);
}

export function createGraph(container, options = {}) {
  const opts = {
    records: options.records ?? [],
    links: options.links ?? [],
    truncated: Boolean(options.truncated),
    L: options.L ?? ((english) => english),
    formatAge: options.formatAge ?? (() => ''),
    projectName: options.projectName ?? null,
    onSelect: options.onSelect ?? null,
    onOpen: options.onOpen ?? null,
    onFocus: options.onFocus ?? null,
    onModeChange: options.onModeChange ?? null,
    onPrefsChange: options.onPrefsChange ?? null,
  };
  const state = {
    mode: options.mode === 'focus' ? 'focus' : 'flow',
    focusId: options.focusId ?? null,
    selectedId: options.selectedId ?? null,
    prefs: { ...DEFAULT_PREFS, ...cleanPrefs(options.prefs) },
    model: buildModel(opts.records, opts.links),
    selection: null,
    layout: null,
    placed: new Map(), // id -> placed card of the current layout
    touching: new Map(), // id -> edges of the current layout at that record
    pins: new Set(), // folded records the host asked to see
    expanded: new Set(), // focus groups opened past their cap
    history: [], // earlier centres of the focus view
    hoverId: null,
    hoverEdge: null,
    doingCursor: -1,
    stoppedCursor: -1,
    viewReady: false,
    lastFocusAt: 0,
    destroyed: false,
  };
  const L = (english, korean) => opts.L(english, korean);
  const ctx = {
    L,
    formatAge: (millis) => opts.formatAge(millis),
    projectLabel: (projectId) => (opts.projectName && opts.projectName(projectId)) || L(`project #${projectId}`, `프로젝트 #${projectId}`),
    homeProject: state.model.homeProject,
    language: 'en',
  };

  // ---- Skeleton --------------------------------------------------------------------------------
  const root = h('div', 'tg');
  const toolbar = h('div', 'tg-toolbar');
  toolbar.setAttribute('role', 'toolbar');
  const stage = h('div', 'tg-stage');
  const viewportEl = h('div', 'tg-viewport');
  viewportEl.tabIndex = 0;
  viewportEl.setAttribute('role', 'application');
  const world = h('div', 'tg-world');
  const laneLayer = h('div', 'tg-layer tg-lanes');
  const edgeLayer = svgElement('svg', { class: 'tg-layer tg-edges', 'aria-hidden': 'true' });
  const nodeLayer = h('div', 'tg-layer tg-nodes');
  const labelLayer = h('div', 'tg-layer tg-labels');
  world.append(laneLayer, edgeLayer, nodeLayer, labelLayer);
  viewportEl.appendChild(world);
  const notice = h('div', 'tg-notice');
  notice.setAttribute('role', 'status');
  const empty = h('div', 'tg-empty');
  empty.hidden = true;
  const live = h('div', 'tg-live');
  live.setAttribute('aria-live', 'polite');
  const sticky = h('div', 'tg-sticky');
  stage.append(viewportEl, sticky, empty, live);
  const legend = h('div', 'tg-legend');
  const legendBody = h('div', 'tg-legend-body');
  // Folds the legend to one line: the direction of the map and this button. Kept across
  // rebuilds of the legend, so the keyboard focus stays on it.
  const legendToggle = button('tg-legend-toggle', '', () => {
    state.prefs = { ...state.prefs, legendCollapsed: !state.prefs.legendCollapsed };
    if (opts.onPrefsChange) opts.onPrefsChange({ ...state.prefs, hiddenRelations: [...state.prefs.hiddenRelations] });
    renderLegend();
  });
  legend.append(legendBody, legendToggle);
  root.append(toolbar, notice, stage, legend);
  container.appendChild(root);

  let fadeNewCards = false;
  const stickyChips = new Map(); // lane key -> { el, signature }
  const mounted = new Map(); // id -> { el, signature, x, y, role }
  const mountedEdges = new Map(); // key -> { g, d, mark }
  let cullQueued = false;
  let hoverTimer = 0;

  // ---- Toolbar ---------------------------------------------------------------------------------
  const modeGroup = h('div', 'tg-seg');
  modeGroup.setAttribute('role', 'group');
  const flowButton = button('tg-seg-btn', '', () => switchMode('flow'));
  flowButton.prepend(icon('flow'));
  const focusButton = button('tg-seg-btn', '', () => switchMode('focus'));
  focusButton.prepend(icon('focus'));
  modeGroup.append(flowButton, focusButton);
  const backButton = button('tg-btn tg-btn--back', '', () => goBack());
  backButton.prepend(icon('back'));
  const doingButton = button('tg-btn tg-btn--doing', '', () => goToClaims('doing'));
  doingButton.prepend(h('span', 'tg-pulse-dot'));
  // Claimed, but nobody is at it any more: a second, quieter count right after the first.
  const stoppedButton = button('tg-btn tg-btn--stopped', '', () => goToClaims('stopped'));
  stoppedButton.prepend(icon('stopped'));
  const finishedToggle = button('tg-btn tg-fold', '', () => setPrefs({ showFinished: !state.prefs.showFinished }));
  const unlinkedToggle = button('tg-btn tg-fold', '', () => setPrefs({ showUnlinked: !state.prefs.showUnlinked }));
  const spacer = h('span', 'tg-toolbar-space');
  const summary = h('span', 'tg-summary');
  const zoomGroup = h('div', 'tg-zoom');
  const zoomOut = button('tg-icon-btn', null, () => viewport.zoomAt(1 / 1.25, null, null, true));
  zoomOut.appendChild(icon('minus'));
  const zoomLabel = button('tg-zoom-level', '100%', () => viewport.zoomAt(1 / viewport.state.k, null, null, true));
  const zoomIn = button('tg-icon-btn', null, () => viewport.zoomAt(1.25, null, null, true));
  zoomIn.appendChild(icon('plus'));
  const fitButton = button('tg-icon-btn', null, () => fitAll(true));
  fitButton.appendChild(icon('fit'));
  zoomGroup.append(zoomOut, zoomLabel, zoomIn, fitButton);
  toolbar.append(modeGroup, backButton, doingButton, stoppedButton, finishedToggle, unlinkedToggle, spacer, summary, zoomGroup);

  const viewport = createViewport(viewportEl, world, {
    onChange: (view) => {
      zoomLabel.textContent = `${Math.round(view.k * 100)}%`;
      root.classList.toggle('tg-far', view.k < 0.55);
      root.classList.toggle('tg-tiny', view.k < 0.32);
      root.classList.toggle('tg-speck', view.k < 0.1);
      queueFrame();
    },
  });

  function setLabel(b, text) {
    b.querySelector('.tg-btn-label').textContent = text;
  }

  function renderToolbar() {
    const flow = state.mode === 'flow';
    toolbar.setAttribute('aria-label', L('Graph controls', '그래프 도구'));
    modeGroup.setAttribute('aria-label', L('View', '보기'));
    setLabel(flowButton, L('Flow', '전체 흐름'));
    flowButton.title = L('The whole project, laid out by the flow of work', '프로젝트 전체를 일의 흐름대로 봅니다');
    flowButton.setAttribute('aria-pressed', String(flow));
    setLabel(focusButton, L('Focus', '기록 중심'));
    focusButton.title = L('One record and everything linked to it (F on a selected record)', '한 기록과 거기에 연결된 기록만 봅니다 (기록을 선택하고 F)');
    focusButton.setAttribute('aria-pressed', String(!flow));

    backButton.hidden = flow || state.history.length === 0;
    setLabel(backButton, L('Back', '뒤로'));
    backButton.title = L('Back to the record you came from', '방금 보던 기록으로 돌아갑니다');

    const doing = state.model.inProgress.length;
    setLabel(doingButton, doing ? L(`In progress ${doing}`, `진행 중 ${doing}`) : L('Nothing in progress', '진행 중인 일 없음'));
    doingButton.disabled = doing === 0;
    doingButton.classList.toggle('is-idle', doing === 0);
    doingButton.title = doing ? L('Go to the work in progress; press again for the next one (I)', '진행 중인 일로 이동합니다. 다시 누르면 다음 일로 (I)') : '';

    const stopped = state.model.stopped.length;
    stoppedButton.hidden = stopped === 0;
    setLabel(stoppedButton, L(`Session ended ${stopped}`, `세션 종료 ${stopped}`));
    stoppedButton.title = L(
      'Claimed, but the session that claimed them has ended, so nobody is working on them now. Go to them one by one.',
      '맡은 세션이 끝나 지금은 아무도 작업하지 않는 기록입니다. 누르면 하나씩 찾아갑니다.',
    );

    const counts = state.selection ? state.selection.counts : { finished: 0, unlinked: 0 };
    finishedToggle.hidden = !flow || counts.finished === 0;
    unlinkedToggle.hidden = !flow || counts.unlinked === 0;
    fillFold(finishedToggle, state.prefs.showFinished,
      L(`${counts.finished} finished shown`, `끝난 기록 ${counts.finished}개 표시 중`),
      L(`${counts.finished} finished hidden`, `끝난 기록 ${counts.finished}개 숨김`),
      L('Done, dropped and replaced records that no open work links to, and notes linked only to them.', '열린 일과 직접 연결되지 않은 완료, 중단, 대체된 기록과 거기에만 연결된 메모입니다.'),
      L(`${counts.finished} finished`, `끝난 기록 ${counts.finished}`));
    fillFold(unlinkedToggle, state.prefs.showUnlinked,
      L(`${counts.unlinked} without links shown`, `연결 없는 기록 ${counts.unlinked}개 표시 중`),
      L(`${counts.unlinked} without links hidden`, `연결 없는 기록 ${counts.unlinked}개 숨김`),
      L('Records nothing links to and that link to nothing. Open tasks are always shown.', '어떤 기록과도 연결되지 않은 기록입니다. 열린 할 일은 항상 표시합니다.'),
      L(`${counts.unlinked} unlinked`, `연결 없음 ${counts.unlinked}`));

    summary.textContent = '';
    if (flow && state.layout) {
      const shown = state.layout.nodes.length;
      const total = state.model.nodes.length;
      summary.appendChild(h('span', '', shown === total ? L(`${total} records`, `기록 ${total}개`) : L(`${shown} of ${total} records`, `기록 ${total}개 중 ${shown}개`)));
    }
    zoomGroup.setAttribute('role', 'group');
    zoomGroup.setAttribute('aria-label', L('Zoom', '확대와 축소'));
    zoomOut.title = L('Zoom out (-)', '축소 (-)');
    zoomOut.setAttribute('aria-label', L('Zoom out', '축소'));
    zoomIn.title = L('Zoom in (+)', '확대 (+)');
    zoomIn.setAttribute('aria-label', L('Zoom in', '확대'));
    zoomLabel.title = L('Back to 100%', '100%로');
    fitButton.title = L('Fit everything in view (0)', '전체가 보이게 맞춤 (0)');
    fitButton.setAttribute('aria-label', L('Fit everything in view', '전체가 보이게 맞춤'));
    viewportEl.setAttribute('aria-label', flow
      ? L('Project map. Arrow keys move between records, Enter opens one, F focuses on it, Escape clears the selection.', '프로젝트 지도. 화살표 키로 기록 사이를 이동하고, Enter로 열고, F로 그 기록을 중심에 놓고, Esc로 선택을 풉니다.')
      : L('One record and its neighbours. Arrow keys move between records, Enter opens one, F puts it in the centre.', '한 기록과 연결된 기록. 화살표 키로 이동하고, Enter로 열고, F로 그 기록을 중심에 놓습니다.'));
  }

  // `shortText` is what a narrow pane shows: the eye and the outline already say shown or hidden.
  function fillFold(b, shown, shownText, hiddenText, hint, shortText) {
    b.textContent = '';
    b.appendChild(icon(shown ? 'eye' : 'eyeOff'));
    b.appendChild(h('span', 'tg-btn-label', shown ? shownText : hiddenText));
    b.appendChild(h('span', 'tg-btn-short', shortText));
    b.setAttribute('aria-pressed', String(shown));
    b.classList.toggle('is-on', shown);
    b.title = `${hint} ${shown ? L('Click to hide.', '누르면 숨깁니다.') : L('Click to show.', '누르면 표시합니다.')}`;
  }

  // ---- Legend ----------------------------------------------------------------------------------
  function relationSample(relation) {
    const svg = svgElement('svg', { class: `tg-sample tg-sample--${relation}`, viewBox: '0 0 44 12', width: '44', height: '12', 'aria-hidden': 'true' });
    if (relation === 'part_of') {
      svg.appendChild(svgElement('rect', { x: '1', y: '1.5', width: '42', height: '9', rx: '3', class: 'tg-sample-box' }));
      svg.appendChild(svgElement('rect', { x: '4', y: '4', width: '10', height: '4', rx: '1.5', class: 'tg-sample-card' }));
      svg.appendChild(svgElement('rect', { x: '18', y: '4', width: '10', height: '4', rx: '1.5', class: 'tg-sample-card' }));
      return svg;
    }
    const arrow = relation === 'depends_on' || relation === 'derived_from' || relation === 'supersedes';
    svg.appendChild(svgElement('path', { d: arrow ? 'M1 6H34' : 'M1 6H43', class: 'tg-sample-line' }));
    if (arrow) svg.appendChild(svgElement('path', { d: 'M43 6L33 1.6V10.4Z', class: 'tg-sample-head' }));
    if (relation === 'conflicts_with') {
      svg.appendChild(svgElement('path', { d: 'M22 0.8L28.4 11H15.6Z', class: 'tg-sample-warn' }));
      svg.appendChild(svgElement('path', { d: 'M22 4.6V7.4M22 9V9.2', class: 'tg-sample-bang' }));
    }
    return svg;
  }

  let legendSignature = '';

  function renderLegend() {
    // Rebuilt only when what it says changes, so a data refresh does not disturb a pointer resting on it.
    const collapsed = state.prefs.legendCollapsed;
    const signature = `${ctx.language}|${state.prefs.hiddenRelations.join(',')}|${collapsed}`;
    if (signature === legendSignature) return;
    legendSignature = signature;
    legendBody.textContent = '';
    legend.setAttribute('role', 'region');
    legend.setAttribute('aria-label', L('Legend', '범례'));
    legend.classList.toggle('is-collapsed', collapsed);
    legendToggle.textContent = '';
    legendToggle.appendChild(h('span', 'tg-btn-label', collapsed ? L('Legend', '범례') : L('Hide', '접기')));
    legendToggle.appendChild(icon(collapsed ? 'chevronRight' : 'chevronDown'));
    legendToggle.setAttribute('aria-expanded', String(!collapsed));
    legendToggle.title = collapsed ? L('Show what the lines, colours and icons mean', '선, 색, 아이콘이 뜻하는 것을 펼쳐 봅니다') : L('Fold the legend to one line', '범례를 한 줄로 접습니다');

    const rule = h('span', 'tg-legend-rule', T.flowRule(L));
    rule.title = T.flowRuleHint(L);
    if (collapsed) {
      legendBody.appendChild(rule);
      return;
    }
    const relations = h('div', 'tg-legend-group tg-legend-relations');
    relations.appendChild(rule);
    for (const relation of ['depends_on', 'derived_from', 'supersedes', 'relates_to', 'conflicts_with', 'part_of']) {
      const text = T.legendRelation(L, relation);
      const hidden = state.prefs.hiddenRelations.includes(relation);
      const b = h('button', `tg-legend-rel tg-legend-rel--${relation}`);
      b.type = 'button';
      if (text.from) b.appendChild(h('span', 'tg-legend-end', text.from));
      b.appendChild(relationSample(relation));
      b.appendChild(h('span', 'tg-legend-end', text.to));
      b.setAttribute('aria-pressed', String(!hidden));
      b.classList.toggle('is-off', hidden);
      b.title = `${text.hint} ${hidden ? L('Click to show these links.', '누르면 이 연결을 표시합니다.') : L('Click to hide these links.', '누르면 이 연결을 숨깁니다.')}`;
      b.addEventListener('click', () => {
        const next = new Set(state.prefs.hiddenRelations);
        if (next.has(relation)) next.delete(relation);
        else next.add(relation);
        setPrefs({ hiddenRelations: [...next] });
      });
      relations.appendChild(b);
    }
    if (!state.prefs.hiddenRelations.includes('depends_on')) {
      const waiting = h('span', 'tg-legend-item tg-legend-waiting');
      waiting.appendChild(relationSample('depends_on'));
      waiting.appendChild(h('span', '', L('still waiting', '아직 기다리는 중')));
      relations.appendChild(waiting);
    }
    legendBody.appendChild(relations);

    const statuses = h('div', 'tg-legend-group tg-legend-statuses');
    for (const state_ of ['doing', 'stopped', 'ready', 'blocked', 'done', 'dropped']) {
      const item = h('span', `tg-legend-item tg-status tg-status--${state_}`);
      item.appendChild(icon(state_));
      item.appendChild(h('span', '', state_ === 'dropped' ? L('Dropped or replaced', '중단 또는 대체됨') : T.stateName(L, state_)));
      if (state_ === 'stopped') item.title = T.stoppedHint(L);
      statuses.appendChild(item);
    }
    const alert = h('span', 'tg-legend-item tg-legend-alert');
    alert.appendChild(icon('warning'));
    alert.appendChild(h('span', '', L('Collides', '충돌')));
    statuses.appendChild(alert);
    legendBody.appendChild(statuses);

    const kinds = h('div', 'tg-legend-group tg-legend-kinds');
    for (const kind of ['task', 'decision', 'note', 'result', 'prompt']) {
      const item = h('span', 'tg-legend-item');
      const badge = h('span', `tg-kind tg-kind--${kind}`);
      badge.appendChild(icon(kind));
      item.appendChild(badge);
      item.appendChild(h('span', '', T.kindName(L, kind)));
      kinds.appendChild(item);
    }
    legendBody.appendChild(kinds);
  }

  // ---- Layout ----------------------------------------------------------------------------------
  function computeLayout() {
    ctx.homeProject = state.model.homeProject;
    if (state.mode === 'flow') {
      const pinned = [...state.pins];
      if (state.selectedId != null) pinned.push(state.selectedId);
      state.selection = selectVisible(state.model, { showFinished: state.prefs.showFinished, showUnlinked: state.prefs.showUnlinked, pinned });
      state.layout = layoutFlow(state.model, state.selection, { hiddenRelations: state.prefs.hiddenRelations });
    } else {
      state.selection = selectVisible(state.model, state.prefs);
      const center = state.model.byId.get(state.focusId);
      if (center) ctx.homeProject = center.record.projectId;
      // In a narrow pane the cards and the gaps between them are a little smaller, so that the
      // picture still fits at a size that reads well.
      const size = viewport.size();
      const options = { hiddenRelations: state.prefs.hiddenRelations, expanded: state.expanded, metrics: size.w > 0 && size.w < NARROW ? COMPACT_FOCUS : undefined };
      state.layout = layoutFocus(state.model, state.focusId, options);
      // With room to spare, show one more step on the flow sides.
      if (!state.layout.missing && size.w > 0) {
        const wider = layoutFocus(state.model, state.focusId, { ...options, secondHop: true });
        if (wider.nodes.length > state.layout.nodes.length && (size.w - 32) / wider.width >= 0.9 && (size.h - 32) / wider.height >= 0.75) state.layout = wider;
      }
    }
    state.placed = new Map(state.layout.nodes.map((node) => [node.id, node]));
    state.touching = new Map();
    for (const edge of state.layout.edges) {
      for (const id of [edge.from, edge.to]) {
        if (!state.touching.has(id)) state.touching.set(id, []);
        state.touching.get(id).push(edge);
      }
    }
    viewport.setContent(state.layout.width, state.layout.height);
  }

  // ---- Scene: lanes, captions, cards, edges ----------------------------------------------------
  function place(el, box) {
    el.style.left = `${box.x}px`;
    el.style.top = `${box.y}px`;
    el.style.width = `${box.w}px`;
    el.style.height = `${box.h}px`;
  }

  function renderStatic() {
    const layout = state.layout;
    laneLayer.textContent = '';
    world.style.width = `${layout.width}px`;
    world.style.height = `${layout.height}px`;
    edgeLayer.setAttribute('width', String(Math.ceil(layout.width)));
    edgeLayer.setAttribute('height', String(Math.ceil(layout.height)));
    const hideBoxes = state.prefs.hiddenRelations.includes('part_of');

    for (const lane of layout.lanes) {
      const band = h('div', `tg-lane tg-lane--${lane.kind}`);
      if (hideBoxes) band.classList.add('is-plain');
      place(band, lane);
      laneLayer.appendChild(band);
      if (lane.label) {
        const label = h('div', 'tg-lane-label');
        place(label, lane.label);
        const shelf = lane.kind === 'shelf';
        label.appendChild(h('div', 'tg-lane-title', shelf ? L('Without links', '연결 없는 기록') : L('On their own', '따로 있는 기록')));
        label.appendChild(h('div', 'tg-lane-sub', shelf
          ? L(`${lane.count} records that nothing links to`, `어디에도 연결되지 않은 기록 ${lane.count}개`)
          : L(`${lane.count} records outside any larger task`, `상위 작업에 속하지 않은 기록 ${lane.count}개`)));
        laneLayer.appendChild(label);
      }
    }
    for (const group of layout.groups ?? []) {
      if (state.mode !== 'flow') break;
      const box = h('div', `tg-group tg-group--d${Math.min(group.depth, 3)}`);
      if (hideBoxes) box.classList.add('is-plain');
      place(box, group);
      laneLayer.appendChild(box);
    }
    // Below a rule: records that link into this work without being part of it.
    for (const rule of layout.rules ?? []) {
      const line = h('div', 'tg-annex-rule');
      line.style.left = `${rule.x}px`;
      line.style.top = `${rule.y}px`;
      line.style.width = `${rule.w}px`;
      const label = h('span', 'tg-annex-label', L(`Linked, not part of it: ${rule.count}`, `속하지는 않지만 연결된 기록 ${rule.count}개`));
      line.appendChild(label);
      laneLayer.appendChild(line);
    }
    for (const zone of layout.zones ?? []) {
      const box = h('div', `tg-zone tg-zone--${zone.key}`);
      place(box, zone);
      laneLayer.appendChild(box);
    }
    for (const caption of layout.captions ?? []) {
      const text = T.groupText(L, caption.key);
      const label = h('div', `tg-caption tg-caption--${caption.key} tg-caption--${caption.align}`);
      place(label, caption);
      if (caption.key === 'conflicts') label.appendChild(icon('warning'));
      label.appendChild(h('span', 'tg-caption-title', text.title));
      label.appendChild(h('span', 'tg-caption-count', String(caption.count)));
      label.appendChild(h('span', 'tg-caption-hint', text.hint));
      laneLayer.appendChild(label);
    }
    for (const more of layout.more ?? []) {
      const b = button('tg-more', L(`${more.count} more`, `${more.count}개 더 보기`), () => {
        state.expanded.add(more.key);
        refresh({ layout: true });
      });
      place(b, more);
      laneLayer.appendChild(b);
    }
    for (const more of layout.hopMore ?? []) {
      const b = button('tg-more tg-more--hop', L(`${more.count} more`, `${more.count}개 더`), () => focusOn(more.via));
      b.title = L('Put this neighbour in the centre to see them', '이 기록을 중심에 놓으면 모두 볼 수 있습니다');
      place(b, more);
      laneLayer.appendChild(b);
    }
    // Under a neighbour: what else joins it to the centre, and the note its link carries.
    if (state.mode === 'focus') {
      for (const node of layout.nodes) {
        if (!node.note && !(node.ties && node.ties.length)) continue;
        const line = h('div', 'tg-link-note');
        const said = [];
        for (const tie of node.ties ?? []) {
          const alerting = tie.relation === 'conflicts_with' || tie.relation === 'collision';
          const chip = h('span', `tg-also${alerting ? ' tg-also--alert' : ''}`);
          if (alerting) chip.appendChild(icon('warning'));
          const words = T.edgeText(L, { relation: tie.relation, from: tie.from, to: tie.to }, state.focusId);
          const detail = tie.note || (tie.paths ?? []).join(', ');
          chip.appendChild(h('span', '', detail ? `${words}: ${detail}` : words));
          said.push(detail ? `${words}: ${detail}` : words);
          line.appendChild(chip);
        }
        if (node.note) {
          line.appendChild(h('span', 'tg-link-note-text', node.note));
          said.push(node.note);
        }
        line.title = said.join('\n');
        // The layout gave it one line or two; what is longer still ends in an ellipsis.
        const lines = Math.max(1, node.noteLines ?? 1);
        line.style.setProperty('--tg-note-lines', String(lines));
        place(line, { x: node.x, y: node.y + node.h + 2, w: node.w, h: layout.metrics.noteH - 2 + (lines - 1) * layout.metrics.noteLineH });
        laneLayer.appendChild(line);
      }
    }
  }

  function wanted(box, view) {
    return box.x1 >= view.x0 && box.x0 <= view.x1 && box.y1 >= view.y0 && box.y0 <= view.y1;
  }

  function syncNodes() {
    const layout = state.layout;
    const cull = layout.nodes.length > CULL_FROM;
    const view = cull ? viewport.visibleRect(420) : null;
    const keep = new Set();
    for (const placed of layout.nodes) {
      if (cull && placed.id !== state.selectedId && !wanted({ x0: placed.x, y0: placed.y, x1: placed.x + placed.w, y1: placed.y + placed.h }, view)) continue;
      keep.add(placed.id);
      const node = state.model.byId.get(placed.id);
      let entry = mounted.get(placed.id);
      const signature = cardSignature(node, placed, ctx);
      if (!entry) {
        const el = h('div');
        el.dataset.id = String(placed.id);
        el.id = `${uid}-n${placed.id}`;
        el.setAttribute('role', 'button');
        entry = { el, signature: '', x: null, y: null, w: null, h: null };
        mounted.set(placed.id, entry);
        // A card that is new to the map fades in; one that merely scrolls into view is simply there.
        if (fadeNewCards) el.classList.add('is-entering');
        nodeLayer.appendChild(el);
      }
      if (entry.signature !== signature) {
        entry.el.className = cardClasses(node, placed).join(' ') + (entry.el.classList.contains('is-entering') ? ' is-entering' : '');
        fillCard(entry.el, node, placed, ctx);
        entry.signature = signature;
      }
      if (entry.x !== placed.x || entry.y !== placed.y) {
        entry.el.style.transform = `translate(${placed.x}px, ${placed.y}px)`;
        entry.x = placed.x;
        entry.y = placed.y;
      }
      if (entry.w !== placed.w || entry.h !== placed.h) {
        entry.el.style.width = `${placed.w}px`;
        entry.el.style.height = `${placed.h}px`;
        entry.w = placed.w;
        entry.h = placed.h;
      }
      entry.el.classList.toggle('is-selected', placed.id === state.selectedId);
      entry.el.classList.toggle('is-lit', lit.nodes.has(placed.id));
    }
    for (const [id, entry] of mounted) {
      if (keep.has(id)) continue;
      entry.el.remove();
      mounted.delete(id);
    }
  }

  function syncEdges() {
    const layout = state.layout;
    const cull = layout.edges.length > CULL_FROM;
    const view = cull ? viewport.visibleRect(260) : null;
    const keep = new Set();
    for (const edge of layout.edges) {
      if (edge.implied || !edge.d) continue;
      const isLit = lit.edges.has(edge.key);
      if (edge.quiet && !isLit) continue;
      // An edge too long to follow is two short pieces, each naming the far end, until it is lit.
      const stubbed = Boolean(edge.far && edge.stub && !isLit);
      if (cull && !isLit && !(stubbed ? edge.stub.boxes.some((box) => wanted(box, view)) : wanted(edge.box, view))) continue;
      keep.add(edge.key);
      let entry = mountedEdges.get(edge.key);
      if (!entry) {
        const g = svgElement('g');
        g.dataset.key = edge.key;
        const hit = svgElement('path', { class: 'tg-edge-hit' });
        const line = svgElement('path', { class: 'tg-edge-line' });
        const head = svgElement('path', { class: 'tg-edge-head' });
        g.append(hit, line, head);
        edgeLayer.appendChild(g);
        entry = { g, hit, line, head, flowing: null, d: null, mark: null, tags: null };
        mountedEdges.set(edge.key, entry);
      }
      const d = stubbed ? edge.stub.d : edge.d;
      const classes = ['tg-edge', `tg-edge--${edge.relation}`];
      if (edge.blocking) classes.push('is-blocking');
      if (edge.open) classes.push('is-open');
      if (edge.backward) classes.push('is-backward');
      if (edge.quiet) classes.push('is-quiet');
      if (edge.toZone) classes.push('is-zone');
      if (edge.hop) classes.push('is-hop');
      if (stubbed) classes.push('is-stub');
      if (isLit) classes.push('is-lit');
      if (entry.d !== d && !world.classList.contains('tg-still')) classes.push('is-moved');
      entry.g.setAttribute('class', classes.join(' '));
      if (entry.d !== d) {
        entry.hit.setAttribute('d', d);
        entry.line.setAttribute('d', d);
        entry.head.setAttribute('d', edge.head || 'M0 0');
        entry.head.style.display = edge.head ? '' : 'none';
        if (entry.flowing) entry.flowing.setAttribute('d', d);
        entry.d = d;
      }
      // Moving beads on a lit edge, in the direction the work flows.
      if (isLit && edge.flow && !entry.flowing) {
        entry.flowing = svgElement('path', { class: 'tg-edge-flow', d });
        entry.g.insertBefore(entry.flowing, entry.head);
      } else if (!isLit && entry.flowing) {
        entry.flowing.remove();
        entry.flowing = null;
      }
      // A warning sign in the middle of everything that collides.
      const alerting = (edge.relation === 'conflicts_with' || edge.relation === 'collision' || edge.alert) && !stubbed;
      if (alerting && edge.mid) {
        if (!entry.mark) {
          entry.mark = h('span', 'tg-edge-mark');
          entry.mark.appendChild(icon('warning'));
          labelLayer.appendChild(entry.mark);
        }
        entry.mark.className = `tg-edge-mark${edge.open || edge.alert ? ' is-open' : ''}${isLit ? ' is-lit' : ''}`;
        entry.mark.style.transform = `translate(${edge.mid.x}px, ${edge.mid.y}px)`;
      } else if (entry.mark) {
        entry.mark.remove();
        entry.mark = null;
      }
      // The two ends of a stubbed edge say where it leads: a click goes there.
      if (stubbed) {
        if (!entry.tags) {
          entry.tags = [button('tg-edge-tag', null, () => goTo(edge.to)), button('tg-edge-tag', null, () => goTo(edge.from))];
          entry.tags[0].tabIndex = -1;
          entry.tags[1].tabIndex = -1;
          labelLayer.append(entry.tags[0], entry.tags[1]);
        }
        const ends = [[edge.stub.tagFrom, edge.to], [edge.stub.tagTo, edge.from]];
        ends.forEach(([anchor, otherId], i) => {
          const tag = entry.tags[i];
          tag.className = `tg-edge-tag tg-edge-tag--${edge.relation} tg-edge-tag--${anchor.align}${edge.blocking ? ' is-blocking' : ''}`;
          tag.textContent = `#${otherId}`;
          tag.style.left = `${anchor.x}px`;
          tag.style.top = `${anchor.y}px`;
          const other = state.model.byId.get(otherId);
          tag.title = other ? `${T.edgeText(L, edge, i === 0 ? edge.from : edge.to)}: #${otherId} ${other.record.title}` : '';
        });
      } else if (entry.tags) {
        entry.tags[0].remove();
        entry.tags[1].remove();
        entry.tags = null;
      }
    }
    for (const [key, entry] of mountedEdges) {
      if (keep.has(key)) continue;
      entry.g.remove();
      if (entry.mark) entry.mark.remove();
      if (entry.tags) {
        entry.tags[0].remove();
        entry.tags[1].remove();
      }
      mountedEdges.delete(key);
    }
  }

  // Brings a record into the middle of the view and selects it.
  function goTo(id) {
    const p = state.placed.get(id);
    if (!p) return;
    viewport.centerOn({ x: p.x + p.w / 2, y: p.y + p.h / 2 }, { scale: Math.max(viewport.state.k, COMFORTABLE), animate: true });
    select(id);
    setTimeout(() => {
      if (state.destroyed) return;
      syncNodes();
      syncEdges();
      flash([id]);
    }, 320);
  }

  // After the view moved: mount what came into view, and keep the lane names on screen.
  function queueFrame() {
    if (cullQueued || !state.layout) return;
    cullQueued = true;
    requestAnimationFrame(() => {
      cullQueued = false;
      if (state.destroyed) return;
      if (state.layout.nodes.length > CULL_FROM || state.layout.edges.length > CULL_FROM) {
        syncNodes();
        syncEdges();
      }
      syncSticky();
    });
  }

  // A lane's name stays readable: when its header has scrolled away, or is too small to read,
  // a chip at the left edge of the view says which lane this is and how far along it is.
  function syncSticky() {
    const layout = state.layout;
    const view = viewport.state;
    const size = viewport.size();
    const keep = new Set();
    if (state.mode === 'flow') {
      for (const lane of layout.lanes) {
        const top = lane.y * view.k + view.y;
        const bottom = (lane.y + lane.h) * view.k + view.y;
        if (bottom < 34 || top > size.h - 34 || bottom - top < 30) continue;
        const header = lane.headerId != null ? state.placed.get(lane.headerId) : null;
        const anchor = header ?? lane.label;
        const right = (anchor.x + anchor.w) * view.k + view.x;
        const anchorBottom = (anchor.y + anchor.h) * view.k + view.y;
        if (view.k >= 0.55 && right > 96 && anchorBottom > 30) continue;
        keep.add(lane.key);
        const node = header ? state.model.byId.get(lane.headerId) : null;
        const progress = node && node.progress && node.progress.total > 0 ? node.progress : null;
        const title = node
          ? node.record.headline || node.record.title
          : lane.kind === 'shelf' ? L('Without links', '연결 없는 기록') : L('On their own', '따로 있는 기록');
        const signature = JSON.stringify([title, progress ? [progress.done, progress.total, progress.doing, progress.stopped] : lane.count, node ? node.state : '', ctx.language]);
        let entry = stickyChips.get(lane.key);
        if (!entry) {
          const el = button('tg-sticky-chip', null, () => {
            const target = lane.headerId != null ? state.placed.get(lane.headerId) : lane.label;
            if (!target) return;
            viewport.set({ x: 24 - target.x * COMFORTABLE, y: Math.min(60, size.h / 4) - target.y * COMFORTABLE, k: COMFORTABLE }, true);
            if (lane.headerId != null) select(lane.headerId);
          });
          entry = { el, signature: '' };
          stickyChips.set(lane.key, entry);
          sticky.appendChild(el);
        }
        if (entry.signature !== signature) {
          entry.signature = signature;
          entry.el.textContent = '';
          if (node) {
            const badge = h('span', `tg-kind tg-kind--${node.record.kind}`);
            badge.appendChild(icon(node.record.kind));
            entry.el.appendChild(badge);
          }
          entry.el.appendChild(h('span', 'tg-sticky-title', title));
          if (progress) {
            entry.el.appendChild(h('span', 'tg-meta-progress', `${progress.done}/${progress.total}`));
            if (progress.doing > 0) {
              const doing = h('span', 'tg-meta-doing');
              doing.appendChild(h('span', 'tg-meta-doing-dot'));
              doing.appendChild(h('span', '', String(progress.doing)));
              entry.el.appendChild(doing);
            }
            if (progress.stopped > 0) {
              const stopped = h('span', 'tg-meta-stopped');
              stopped.appendChild(icon('stopped'));
              stopped.appendChild(h('span', '', String(progress.stopped)));
              entry.el.appendChild(stopped);
            }
          } else if (!node) entry.el.appendChild(h('span', 'tg-meta-progress', String(lane.count)));
          entry.el.title = node
            ? `${node.record.title}${progress ? `\n${T.progressDetail(L, progress)}` : ''}`
            : title;
        }
        const left = Math.max(8, Math.min(lane.x * view.k + view.x + 8, size.w - 120));
        // Astride the lane's upper edge, where it covers no card until the lane's top has scrolled away.
        const y = Math.max(8, Math.min(top - 14, bottom - 34));
        entry.el.style.transform = `translate(${Math.round(left)}px, ${Math.round(y)}px)`;
      }
    }
    for (const [key, entry] of stickyChips) {
      if (keep.has(key)) continue;
      entry.el.remove();
      stickyChips.delete(key);
    }
  }

  // ---- Lighting: what a selected or hovered record connects to ---------------------------------
  const lit = { nodes: new Set(), edges: new Set(), labels: [] };

  // The words for an edge that is hovered itself: the relation read along the arrow, and whatever
  // else joins the same two records.
  function edgeWords(edge) {
    const words = [T.relationText(L, edge.relation)];
    for (const other of edge.also ?? []) words.push(T.relationText(L, other.relation));
    return words.join(', ');
  }

  function computeLit() {
    lit.nodes = new Set();
    lit.edges = new Set();
    lit.labels = [];
    const layout = state.layout;
    if (!layout) return;
    const edgeHover = state.hoverEdge ? layout.edges.find((edge) => edge.key === state.hoverEdge) : null;
    if (edgeHover && !edgeHover.implied) {
      lit.nodes.add(edgeHover.from);
      lit.nodes.add(edgeHover.to);
      lit.edges.add(edgeHover.key);
      if (edgeHover.mid && !edgeHover.toZone) {
        const words = edgeWords(edgeHover);
        const notes = [edgeHover.note, ...(edgeHover.also ?? []).map((other) => other.note || other.paths.join(', '))].filter(Boolean).join(', ');
        lit.labels.push({ edge: edgeHover, x: edgeHover.mid.x, y: edgeHover.mid.y, align: 'center', text: notes ? `${words}: ${notes}` : words });
      }
      return;
    }
    const focusView = state.mode === 'focus';
    // In the focus view everything shown already belongs to the centre: only a hover lights up.
    const id = state.hoverId != null ? state.hoverId : focusView ? null : state.selectedId;
    if (id == null || !state.placed.has(id)) return;
    lit.nodes.add(id);
    for (const edge of state.touching.get(id) ?? []) {
      const other = otherEnd(edge, id);
      if (!state.placed.has(other)) continue;
      lit.nodes.add(other);
      if (edge.implied || !edge.d) continue;
      lit.edges.add(edge.key);
      if (focusView || edge.toZone) continue;
      const anchor = edge.from === id ? edge.nearTo : edge.nearFrom;
      // Next to a card there is room for one phrase; a warning sign stands for the rest, which a hover on the edge spells out.
      if (anchor) lit.labels.push({ edge, x: anchor.x, y: anchor.y, align: anchor.align, text: T.edgeText(L, edge, id), alert: edge.alert });
    }
  }

  function applyLit() {
    computeLit();
    world.classList.toggle('has-lit', lit.nodes.size > 0);
    for (const [id, entry] of mounted) entry.el.classList.toggle('is-lit', lit.nodes.has(id));
    syncEdges();
    for (const label of labelLayer.querySelectorAll('.tg-edge-label')) label.remove();
    for (const label of lit.labels) {
      const el = h('span', `tg-edge-label tg-edge-label--${label.edge.relation} tg-edge-label--${label.align}${label.edge.blocking ? ' is-blocking' : ''}`, label.text);
      if (label.alert) el.appendChild(icon('warning'));
      el.style.left = `${label.x}px`;
      el.style.top = `${label.y}px`;
      labelLayer.appendChild(el);
    }
  }

  // ---- Empty states and notices ----------------------------------------------------------------
  function renderEmpty() {
    empty.textContent = '';
    notice.textContent = '';
    const total = state.model.nodes.length;
    const layout = state.layout;
    let title = '';
    let body = '';
    const actions = [];
    if (state.mode === 'focus') {
      if (layout.missing) {
        if (!total) {
          title = L('No records yet', '아직 기록이 없습니다');
          body = L('Records appear here as agents save their work, or when you add one.', '에이전트가 작업을 저장하거나 직접 기록을 추가하면 여기에 나타납니다.');
        } else if (state.focusId != null) {
          title = L('This record is not here', '이 기록은 여기에 없습니다');
          body = L(`#${state.focusId} is not among the records loaded for this view.`, `#${state.focusId} 기록은 이 화면에 불러온 기록에 없습니다.`);
        } else {
          title = L('Pick a record', '기록을 고르세요');
          body = L('Select a record in the flow and press F, or double-click it, to see everything linked to it.', '전체 흐름에서 기록을 선택하고 F를 누르거나 더블 클릭하면 그 기록에 연결된 것을 모두 볼 수 있습니다.');
        }
        if (total) actions.push(button('tg-btn', L('Back to the flow', '전체 흐름으로'), () => switchMode('flow')));
      } else if (layout.nodes.length === 1) {
        notice.appendChild(h('span', 'tg-notice-item', L('This record has no links yet. Agents add links when they save; you can add one from the record.', '이 기록에는 아직 연결이 없습니다. 에이전트가 저장할 때 연결을 붙이고, 기록에서 직접 추가할 수도 있습니다.')));
      }
    } else if (total === 0) {
      title = L('No records yet', '아직 기록이 없습니다');
      body = L('Records appear here as agents save their work, or when you add one.', '에이전트가 작업을 저장하거나 직접 기록을 추가하면 여기에 나타납니다.');
    } else {
      const counts = state.selection.counts;
      const noLinks = state.model.linkCount === 0;
      const hint = L('Links draw the flow. Agents add them when they save, and you can add one from any record.', '연결이 있어야 흐름이 그려집니다. 에이전트가 저장할 때 연결을 붙이고, 기록에서 직접 추가할 수도 있습니다.');
      if (layout.nodes.length === 0) {
        title = noLinks ? L('No links yet', '아직 연결이 없습니다') : L('Everything is folded away', '모든 기록이 접혀 있습니다');
        body = noLinks
          ? hint
          : L('Nothing is open or in progress. The finished records and the ones without links are one click away.', '열려 있거나 진행 중인 일이 없습니다. 끝난 기록과 연결 없는 기록은 아래 버튼으로 볼 수 있습니다.');
        if (counts.hiddenFinished) actions.push(button('tg-btn', L(`Show ${counts.hiddenFinished} finished records`, `끝난 기록 ${counts.hiddenFinished}개 보기`), () => setPrefs({ showFinished: true })));
        if (counts.hiddenUnlinked) actions.push(button('tg-btn', L(`Show ${counts.hiddenUnlinked} records without links`, `연결 없는 기록 ${counts.hiddenUnlinked}개 보기`), () => setPrefs({ showUnlinked: true })));
      } else if (noLinks) {
        notice.appendChild(h('span', 'tg-notice-item', `${L('No links yet.', '아직 연결이 없습니다.')} ${hint}`));
      }
    }
    if (opts.truncated && total) {
      notice.appendChild(h('span', 'tg-notice-item', L(`Showing the ${total.toLocaleString('en-US')} most recently updated records.`, `최근에 고친 기록 ${total.toLocaleString('ko-KR')}개만 표시합니다.`)));
    }
    notice.hidden = notice.childElementCount === 0;
    empty.hidden = !title;
    if (!title) return;
    empty.appendChild(h('div', 'tg-empty-title', title));
    empty.appendChild(h('div', 'tg-empty-body', body));
    if (actions.length) {
      const row = h('div', 'tg-empty-actions');
      row.append(...actions);
      empty.appendChild(row);
    }
  }

  // ---- Refresh ---------------------------------------------------------------------------------
  const uid = `tg${Math.random().toString(36).slice(2, 8)}`;

  function refresh({ data = false, layout = false, view = null } = {}) {
    if (state.destroyed) return;
    if (data) {
      const before = [state.model.inProgress.join(','), state.model.stopped.join(',')];
      state.model = buildModel(opts.records, opts.links);
      // The walk through the claimed work starts over only when that work changed.
      if (state.model.inProgress.join(',') !== before[0]) state.doingCursor = -1;
      if (state.model.stopped.join(',') !== before[1]) state.stoppedCursor = -1;
    }
    ctx.language = L('en', 'ko');
    root.dataset.mode = state.mode;
    root.lang = ctx.language;
    const first = !state.layout;
    if (data || layout || first) computeLayout();
    renderToolbar();
    renderLegend();
    if (first || view) world.classList.add('tg-still');
    // The view is set before the cards are mounted, so that the right ones are.
    if (!state.viewReady || view === 'initial') initialView();
    renderStatic();
    computeLit();
    fadeNewCards = !first && !view;
    syncNodes();
    fadeNewCards = false;
    applyLit();
    renderEmpty();
    viewportEl.setAttribute('aria-activedescendant', state.selectedId != null && mounted.has(state.selectedId) ? `${uid}-n${state.selectedId}` : '');
    syncSticky();
    if (first || view) {
      // Let the first frame land without the glide that later changes get.
      requestAnimationFrame(() => requestAnimationFrame(() => world.classList.remove('tg-still')));
    }
    requestAnimationFrame(() => {
      for (const entry of mounted.values()) entry.el.classList.remove('is-entering');
    });
  }

  function boundsOf(ids, pad = 0) {
    let x0 = Infinity;
    let y0 = Infinity;
    let x1 = -Infinity;
    let y1 = -Infinity;
    for (const id of ids) {
      const p = state.placed.get(id);
      if (!p) continue;
      x0 = Math.min(x0, p.x);
      y0 = Math.min(y0, p.y);
      x1 = Math.max(x1, p.x + p.w);
      y1 = Math.max(y1, p.y + p.h);
    }
    if (x0 === Infinity) return null;
    return { x: x0 - pad, y: y0 - pad, w: x1 - x0 + 2 * pad, h: y1 - y0 + 2 * pad };
  }

  function initialView() {
    const size = viewport.size();
    if (size.w <= 0 || size.h <= 0 || !state.layout) return;
    state.viewReady = true;
    const layout = state.layout;
    const all = { x: 0, y: 0, w: layout.width, h: layout.height };
    if (!layout.nodes.length) {
      viewport.set({ x: 0, y: 0, k: 1 });
      return;
    }
    const whole = viewport.scaleFor(all, 16);
    if (state.mode === 'focus') {
      if (whole >= 0.62) viewport.frame(all, { max: 1, pad: 16 });
      else {
        const center = state.placed.get(state.focusId);
        viewport.centerOn({ x: center.x + center.w / 2, y: center.y + center.h / 2 }, { scale: 0.8, animate: false });
      }
      return;
    }
    const selected = state.selectedId != null && state.placed.has(state.selectedId) ? state.selectedId : null;
    if (whole >= WHOLE_FITS_FROM && !(selected != null && narrow() && whole < COMFORTABLE)) {
      viewport.frame(all, { max: 1, pad: 16 });
      return;
    }
    // A record was selected before the map opened: start there, with its neighbours.
    if (selected != null) {
      showAround(selected, false);
      return;
    }
    // Too large to read at once: open on the work in progress, at a size that reads well. When
    // only the height is too much, the whole width is shown, a little smaller, so nothing is cut
    // at either side.
    const acrossFits = (size.w - 32) / layout.width;
    const doing = state.model.inProgress.filter((id) => state.placed.has(id));
    // At scale k: the view around the work in progress, its left edge moved off any card.
    const viewAt = (k) => {
      let target = doing.length ? boundsOf(doing, 40) : null;
      if (target && (target.w * k > size.w - 32 || target.h * k > size.h - 32)) target = boundsOf([doing[0]], 40);
      const axis = (content, room, t0, t1) => {
        if (content * k <= room - 32) return (room - content * k) / 2;
        if (t0 == null) return 16;
        const wantsCentre = room / 2 - ((t0 + t1) / 2) * k;
        return Math.max(room - 16 - content * k, Math.min(16, wantsCentre));
      };
      let x = axis(layout.width, size.w, target?.x, target ? target.x + target.w : null);
      if (layout.width * k > size.w - 32) x = -uncutLeft(-x / k, k, [target, doing.length ? boundsOf([doing[0]]) : null]) * k;
      const whole = !target || (target.x * k + x >= 0 && (target.x + target.w) * k + x <= size.w);
      return { view: { x, y: axis(layout.height, size.h, target?.y, target ? target.y + target.h : null), k }, whole };
    };
    // A little smaller than comfortable, down to what still reads well, when that keeps the work
    // in progress whole without cutting a card at the left edge.
    let chosen = viewAt(acrossFits >= WHOLE_FITS_FROM ? Math.min(COMFORTABLE, acrossFits) : COMFORTABLE);
    for (let k = COMFORTABLE - 0.03; !chosen.whole && k >= WHOLE_FITS_FROM - 1e-9; k -= 0.03) {
      const next = viewAt(k);
      if (next.whole) chosen = next;
    }
    viewport.set(chosen.view);
  }

  function fitAll(animate) {
    if (!state.layout || !state.layout.nodes.length) return;
    viewport.frame({ x: 0, y: 0, w: state.layout.width, h: state.layout.height }, { max: 1, min: MIN_SCALE, pad: 16, animate });
  }

  // ---- Actions ---------------------------------------------------------------------------------
  function setPrefs(change) {
    const opensShelf = change.showUnlinked === true && !state.prefs.showUnlinked;
    state.prefs = { ...state.prefs, ...cleanPrefs({ ...state.prefs, ...change }) };
    if (opts.onPrefsChange) opts.onPrefsChange({ ...state.prefs, hiddenRelations: [...state.prefs.hiddenRelations] });
    refresh({ layout: true });
    // The shelf opens at the very bottom of the map: bring it into view so the click has a visible answer.
    const shelf = opensShelf && state.mode === 'flow' ? state.layout.lanes.find((lane) => lane.kind === 'shelf') : null;
    if (shelf) viewport.reveal({ x: shelf.x, y: shelf.y, w: Math.min(shelf.w, 600), h: Math.min(shelf.h, 240) }, { margin: 24 });
  }

  function select(id, { reveal = false, silent = false } = {}) {
    if (id === state.selectedId) {
      if (reveal && id != null) revealCard(id);
      return;
    }
    // A folded record is on the map only while it is selected, so the map changes with it.
    const leaves = state.mode === 'flow' && state.selection.forced.has(state.selectedId) && !state.pins.has(state.selectedId);
    const arrives = state.mode === 'flow' && id != null && !state.placed.has(id) && state.model.byId.has(id);
    state.selectedId = id;
    state.hoverId = null;
    state.hoverEdge = null;
    clearTimeout(hoverTimer);
    if (leaves || arrives) refresh({ layout: true });
    else {
      for (const [nodeId, entry] of mounted) entry.el.classList.toggle('is-selected', nodeId === id);
      applyLit();
      viewportEl.setAttribute('aria-activedescendant', id != null && mounted.has(id) ? `${uid}-n${id}` : '');
    }
    if (reveal && id != null) revealCard(id);
    if (!silent && opts.onSelect) opts.onSelect(id);
  }

  // In a narrow pane a selected record is shown together with what it links to directly. The
  // left edge of the view is then moved to where it cuts no card: a card at that edge is either
  // all there or not there at all, so no lane opens on half a title.
  function viewAround(id) {
    const p = state.placed.get(id);
    const size = viewport.size();
    if (!p || size.w <= 0 || size.h <= 0) return null;
    // Its neighbours along the flow and in conflict first; what is merely related, and lines
    // too long to follow (drawn as two labelled stubs), only when everything still fits.
    const near = [id];
    const all = [id];
    for (const edge of state.touching.get(id) ?? []) {
      if (edge.implied || !edge.d || edge.far) continue;
      const other = otherEnd(edge, id);
      if (!state.placed.has(other)) continue;
      if (!all.includes(other)) all.push(other);
      if (edge.relation !== 'relates_to' && edge.relation !== 'part_of' && !near.includes(other)) near.push(other);
    }
    const wide = boundsOf(all, 20);
    const box = viewport.scaleFor(wide, 16) >= 0.72 ? wide : boundsOf(near, 20);
    const k = Math.max(READABLE, Math.min(COMFORTABLE, viewport.scaleFor(box, 16)));
    const w = size.w / k;
    const h = size.h / k;
    const edge = 16 / k;
    // Centred on the neighbourhood, but never so that the selected card leaves the view.
    const keepIn = (start, room, from, length) => Math.max(from + length + edge - room, Math.min(from - edge, start));
    // No empty room past the map's own edges while there is map to show instead.
    const within = (start, room, length) => Math.max(-edge, Math.min(start, length + edge - room));
    let left = keepIn(within(box.x + box.w / 2 - w / 2, w, state.layout.width), w, p.x, p.w);
    const top = keepIn(within(box.y + box.h / 2 - h / 2, h, state.layout.height), h, p.y, p.h);
    left = uncutLeft(left, k, [box, p]);
    return { x: -left * k, y: -top * k, k };
  }

  // The left edge of a view (in world units, at scale k) moved to where it cuts no card and no
  // lane name: the cut cards come in whole, or go out whole. `keep` lists rectangles in order of
  // importance; the first one that can stay in view decides.
  function uncutLeft(left, k, keep) {
    const w = viewport.size().w / k;
    const edge = 16 / k;
    const cut = state.layout.nodes.filter((n) => n.x < left - 1 && n.x + n.w > left + 1);
    for (const lane of state.layout.lanes) if (lane.label && lane.label.x < left - 1 && lane.label.x + lane.label.w > left + 1) cut.push(lane.label);
    if (!cut.length || left <= 0) return left;
    const showCut = Math.min(...cut.map((n) => n.x)) - edge;
    const hideCut = Math.max(...cut.map((n) => n.x + n.w)) + 8 / k;
    const keeps = (l, r) => r.x >= l + edge / 2 && r.x + r.w <= l + w - edge / 2;
    // Going out whole is second best, and worse still when it opens empty room past the map's end.
    const roomy = hideCut + w <= state.layout.width + edge;
    for (const pass of [true, false]) {
      for (const r of keep) {
        if (!r) continue;
        if (keeps(showCut, r)) return showCut;
        if ((roomy || !pass) && keeps(hideCut, r)) return hideCut;
      }
    }
    return left;
  }

  function showAround(id, animate) {
    const next = viewAround(id);
    if (next) viewport.set(next, animate);
  }

  function narrow() {
    const size = viewport.size();
    return size.w > 0 && size.w < NARROW;
  }

  function revealCard(id) {
    const p = state.placed.get(id);
    if (p) viewport.reveal({ x: p.x, y: p.y, w: p.w, h: p.h }, { margin: 56 });
  }

  function focusOn(id, { silent = false, remember = true } = {}) {
    if (id == null || !state.model.byId.has(id)) return;
    const changed = state.mode !== 'focus' || state.focusId !== id;
    if (changed && remember && state.mode === 'focus' && state.focusId != null) state.history.push(state.focusId);
    if (state.mode !== 'focus') state.history = [];
    const modeChanged = state.mode !== 'focus';
    const selectionChanged = state.selectedId !== id;
    state.mode = 'focus';
    state.focusId = id;
    state.selectedId = id;
    state.hoverId = null;
    state.hoverEdge = null;
    state.expanded = new Set();
    state.lastFocusAt = performance.now();
    if (changed) refresh({ layout: true, view: modeChanged ? 'initial' : null });
    if (changed && !modeChanged) {
      // Keep the new centre where the eye already is: in the middle.
      const size = viewport.size();
      const whole = viewport.scaleFor({ x: 0, y: 0, w: state.layout.width, h: state.layout.height }, 16);
      if (size.w > 0 && whole >= 0.62) viewport.frame({ x: 0, y: 0, w: state.layout.width, h: state.layout.height }, { max: 1, pad: 16, animate: true });
      else {
        const p = state.placed.get(id);
        if (p) viewport.centerOn({ x: p.x + p.w / 2, y: p.y + p.h / 2 }, { animate: true });
      }
    }
    // One callback for one action: asking for a centre says "focus view" as well. The centre is
    // also the selected record, so a host that shows details for the selection hears of that too.
    if (!silent) {
      if (opts.onFocus) opts.onFocus(id);
      else if (modeChanged && opts.onModeChange) opts.onModeChange('focus');
      if (selectionChanged && opts.onSelect) opts.onSelect(id);
    }
  }

  function goBack() {
    const id = state.history.pop();
    if (id == null) return;
    focusOn(id, { remember: false });
  }

  function switchMode(mode) {
    if (mode === state.mode) return;
    if (mode === 'focus') {
      const id = state.selectedId ?? state.focusId ?? state.model.inProgress[0] ?? null;
      if (id != null && state.model.byId.has(id)) {
        focusOn(id);
        return;
      }
      state.mode = 'focus';
      state.focusId = null;
      refresh({ layout: true, view: 'initial' });
      if (opts.onModeChange) opts.onModeChange('focus');
      return;
    }
    state.mode = 'flow';
    state.hoverId = null;
    state.hoverEdge = null;
    // Come back to the map where the focus was.
    const back = state.focusId;
    if (back != null && state.model.byId.has(back)) state.selectedId = back;
    refresh({ layout: true, view: 'initial' });
    if (back != null && state.placed.has(back)) {
      const p = state.placed.get(back);
      const view = viewport.visibleRect();
      if (p.x < view.x0 || p.x + p.w > view.x1 || p.y < view.y0 || p.y + p.h > view.y1) viewport.centerOn({ x: p.x + p.w / 2, y: p.y + p.h / 2 }, { animate: false });
    }
    if (opts.onModeChange) opts.onModeChange('flow');
  }

  function flash(ids) {
    for (const id of ids) {
      const entry = mounted.get(id);
      if (!entry) continue;
      entry.el.classList.remove('is-flash');
      // Restart the animation.
      void entry.el.offsetWidth;
      entry.el.classList.add('is-flash');
    }
  }

  // Walks through the claimed work: what is in progress ("doing"), or what stopped because its
  // session ended ("stopped"). First all of them at once when they fit; after that one by one.
  function goToClaims(which) {
    const doing = which === 'doing';
    const ids = doing ? state.model.inProgress : state.model.stopped;
    const cursor = doing ? 'doingCursor' : 'stoppedCursor';
    if (!ids.length) return;
    if (state.mode === 'focus') {
      state[cursor] = (ids.indexOf(state.focusId) + 1) % ids.length;
      focusOn(ids[state[cursor]]);
      return;
    }
    const shown = ids.filter((id) => state.placed.has(id));
    if (!shown.length) return;
    if (state[cursor] < 0 && shown.length > 1) {
      const box = boundsOf(shown, 70);
      if (viewport.scaleFor(box, 16) >= 0.7) {
        state[cursor] = shown.length - 1;
        viewport.frame(box, { max: 1, min: 0.7, pad: 16, animate: true });
        queueFrame();
        setTimeout(() => flash(shown), 60);
        announce(doing
          ? L(`${shown.length} records in progress`, `진행 중인 기록 ${shown.length}개`)
          : L(`${shown.length} records whose session ended`, `세션이 끝난 기록 ${shown.length}개`));
        return;
      }
    }
    state[cursor] = (state[cursor] + 1) % shown.length;
    const id = shown[state[cursor]];
    const p = state.placed.get(id);
    viewport.centerOn({ x: p.x + p.w / 2, y: p.y + p.h / 2 }, { scale: Math.max(viewport.state.k, COMFORTABLE), animate: true });
    setTimeout(() => {
      if (state.destroyed) return;
      syncNodes();
      flash([id]);
    }, 300);
    const record = state.model.byId.get(id).record;
    const n = state[cursor] + 1;
    announce(doing
      ? L(`In progress ${n} of ${shown.length}: ${record.title}`, `진행 중 ${shown.length}개 중 ${n}번째: ${record.title}`)
      : L(`Session ended ${n} of ${shown.length}: ${record.title}`, `세션 종료 ${shown.length}개 중 ${n}번째: ${record.title}`));
  }

  function announce(text) {
    live.textContent = text;
  }

  // ---- Pointer ---------------------------------------------------------------------------------
  const cardOf = (event) => {
    const el = event.target instanceof Element ? event.target.closest('.tg-node') : null;
    return el && nodeLayer.contains(el) ? Number(el.dataset.id) : null;
  };

  function onClick(event) {
    if (event.target instanceof Element && event.target.closest('button')) return;
    const id = cardOf(event);
    viewportEl.focus({ preventScroll: true });
    if (id == null) {
      select(null);
      return;
    }
    if (state.mode === 'focus' && id !== state.focusId) {
      // A second click of a double click must not hop on to whatever slid under the pointer.
      if (performance.now() - state.lastFocusAt < 400) return;
      focusOn(id);
      return;
    }
    select(id);
  }

  function onDoubleClick(event) {
    const id = cardOf(event);
    if (id == null || state.mode === 'focus') return;
    focusOn(id);
  }

  function setHover(id, edgeKey) {
    clearTimeout(hoverTimer);
    if (id === state.hoverId && edgeKey === state.hoverEdge) return;
    const apply = () => {
      if (state.destroyed) return;
      state.hoverId = id;
      state.hoverEdge = edgeKey;
      applyLit();
    };
    // A short dwell, so that crossing the map with the pointer does not make it flicker.
    hoverTimer = setTimeout(apply, id == null && edgeKey == null ? 70 : HOVER_DWELL);
  }

  function onPointerOver(event) {
    if (viewportEl.classList.contains('is-panning') || event.pointerType === 'touch') return;
    const target = event.target instanceof Element ? event.target : null;
    if (!target) return;
    const card = target.closest('.tg-node');
    if (card && nodeLayer.contains(card)) {
      setHover(Number(card.dataset.id), null);
      return;
    }
    const hit = target.closest('.tg-edge');
    if (hit && edgeLayer.contains(hit)) {
      setHover(null, hit.dataset.key);
      return;
    }
    setHover(null, null);
  }

  // ---- Keyboard --------------------------------------------------------------------------------
  function step(direction) {
    const nodes = state.layout.nodes;
    if (!nodes.length) return;
    const current = state.placed.get(state.selectedId);
    if (!current) {
      const start = state.mode === 'focus'
        ? state.focusId
        : state.model.inProgress.find((id) => state.placed.has(id)) ?? nodes.slice().sort((a, b) => a.y - b.y || a.x - b.x)[0].id;
      select(start, { reveal: true });
      return;
    }
    const linked = new Set((state.touching.get(current.id) ?? []).map((edge) => otherEnd(edge, current.id)));
    const cx = current.x + current.w / 2;
    const cy = current.y + current.h / 2;
    let best = null;
    let bestCost = Infinity;
    for (const node of nodes) {
      if (node.id === current.id) continue;
      const dx = node.x + node.w / 2 - cx;
      const dy = node.y + node.h / 2 - cy;
      const along = direction === 'right' ? dx : direction === 'left' ? -dx : direction === 'down' ? dy : -dy;
      const across = Math.abs(direction === 'right' || direction === 'left' ? dy : dx);
      if (along < 8) continue;
      // Straight ahead first; what an edge leads to counts as much nearer than it is.
      let cost = along + across * 2.4;
      if (across > along * 2.5) cost *= 2.5;
      if (linked.has(node.id)) cost *= 0.4;
      if (cost < bestCost) {
        bestCost = cost;
        best = node;
      }
    }
    if (best) select(best.id, { reveal: true });
  }

  function onKeyDown(event) {
    if (event.target !== viewportEl || event.altKey || event.ctrlKey || event.metaKey) return;
    const key = event.key;
    let handled = true;
    if (key === 'ArrowRight') step('right');
    else if (key === 'ArrowLeft') step('left');
    else if (key === 'ArrowUp') step('up');
    else if (key === 'ArrowDown') step('down');
    else if (key === 'Enter') {
      if (state.selectedId != null && opts.onOpen) opts.onOpen(state.selectedId);
      else handled = false;
    } else if (event.code === 'KeyF' || key === 'f' || key === 'F') {
      if (state.selectedId != null) focusOn(state.selectedId);
      else handled = false;
    } else if (key === 'Escape') {
      if (state.selectedId != null) select(null);
      else handled = false;
    } else if (key === '+' || key === '=') viewport.zoomAt(1.25, null, null, true);
    else if (key === '-' || key === '_') viewport.zoomAt(1 / 1.25, null, null, true);
    else if (key === '0') fitAll(true);
    else if (event.code === 'KeyI' || key === 'i' || key === 'I') goToClaims('doing');
    else if (key === 'Backspace' && state.mode === 'focus' && state.history.length) goBack();
    else handled = false;
    if (handled) {
      event.preventDefault();
      event.stopPropagation();
    }
  }

  viewportEl.addEventListener('click', onClick);
  viewportEl.addEventListener('dblclick', onDoubleClick);
  viewportEl.addEventListener('pointerover', onPointerOver);
  viewportEl.addEventListener('pointerleave', () => setHover(null, null));
  viewportEl.addEventListener('keydown', onKeyDown);

  let lastSize = viewport.size();
  const resizeObserver = typeof ResizeObserver === 'function'
    ? new ResizeObserver(() => {
        if (state.destroyed) return;
        const size = viewport.size();
        if (!state.viewReady) initialView();
        else if (state.mode === 'focus' && Math.abs(size.w - lastSize.w) > 48) refresh({ layout: true });
        else {
          // A panel opening beside the graph must not cover the record it is about: when the
          // selected card was in view before, it stays in view.
          const p = state.selectedId != null ? state.placed.get(state.selectedId) : null;
          if (p) {
            const view = viewport.state;
            const x = p.x * view.k + view.x;
            const y = p.y * view.k + view.y;
            const wasInView = x < lastSize.w && x + p.w * view.k > 0 && y < lastSize.h && y + p.h * view.k > 0;
            // Narrower than before and narrow now: the record and its neighbours, cut nowhere.
            if (wasInView && state.mode === 'flow' && narrow() && size.w < lastSize.w - 24) showAround(p.id, true);
            else if (wasInView) revealCard(p.id);
          }
        }
        lastSize = size;
        queueFrame();
      })
    : null;
  if (resizeObserver) resizeObserver.observe(viewportEl);

  refresh({ data: false });

  // ---- Controller ------------------------------------------------------------------------------
  return {
    update(partial = {}) {
      if (state.destroyed) return;
      let data = false;
      let layout = false;
      let view = null;
      if ('records' in partial && partial.records !== opts.records) {
        opts.records = partial.records ?? [];
        data = true;
      }
      if ('links' in partial && partial.links !== opts.links) {
        opts.links = partial.links ?? [];
        data = true;
      }
      if ('truncated' in partial) opts.truncated = Boolean(partial.truncated);
      if (typeof partial.L === 'function') opts.L = partial.L;
      if (typeof partial.formatAge === 'function') opts.formatAge = partial.formatAge;
      if ('projectName' in partial) opts.projectName = partial.projectName ?? null;
      for (const name of ['onSelect', 'onOpen', 'onFocus', 'onModeChange', 'onPrefsChange']) {
        if (name in partial) opts[name] = partial[name] ?? null;
      }
      if ('prefs' in partial && partial.prefs) {
        const next = { ...DEFAULT_PREFS, ...cleanPrefs(partial.prefs) };
        if (layoutPrefs(next) !== layoutPrefs(state.prefs)) layout = true;
        state.prefs = next;
      }
      if ('mode' in partial && (partial.mode === 'flow' || partial.mode === 'focus') && partial.mode !== state.mode) {
        state.mode = partial.mode;
        state.hoverId = null;
        state.hoverEdge = null;
        if (state.mode === 'flow' && state.focusId != null && !('selectedId' in partial)) state.selectedId = state.focusId;
        if (state.mode === 'focus') state.history = [];
        layout = true;
        view = 'initial';
      }
      if ('focusId' in partial && (partial.focusId ?? null) !== state.focusId) {
        if (state.mode === 'focus' && view !== 'initial' && state.focusId != null) state.history.push(state.focusId);
        state.focusId = partial.focusId ?? null;
        state.expanded = new Set();
        if (state.mode === 'focus') {
          layout = true;
          if (!('selectedId' in partial)) state.selectedId = state.focusId;
        }
      }
      let reveal = false;
      if ('selectedId' in partial && (partial.selectedId ?? null) !== state.selectedId) {
        const id = partial.selectedId ?? null;
        // The map is laid out again only when the selection brings a folded record in or lets one go.
        if (state.mode === 'flow' && state.selection) {
          const leaves = state.selection.forced.has(state.selectedId) && !state.pins.has(state.selectedId);
          const arrives = id != null && !state.placed.has(id) && state.model.byId.has(id);
          layout = layout || leaves || arrives;
        }
        state.selectedId = id;
        state.hoverId = null;
        state.hoverEdge = null;
        reveal = id != null;
      }
      const refocused = state.mode === 'focus' && layout && view !== 'initial' && !data;
      refresh({ data, layout, view });
      if (refocused && state.layout.nodes.length) {
        const whole = viewport.scaleFor({ x: 0, y: 0, w: state.layout.width, h: state.layout.height }, 16);
        if (whole >= 0.62) viewport.frame({ x: 0, y: 0, w: state.layout.width, h: state.layout.height }, { max: 1, pad: 16, animate: true });
      }
      if (reveal && view !== 'initial') {
        // Chosen elsewhere (a list, the inspector): in a narrow pane it comes with its neighbours.
        const p = state.placed.get(state.selectedId);
        const seen = p && (() => {
          const r = viewport.visibleRect();
          return p.x >= r.x0 && p.x + p.w <= r.x1 && p.y >= r.y0 && p.y + p.h <= r.y1;
        })();
        if (state.mode === 'flow' && narrow() && !seen) showAround(state.selectedId, true);
        else revealCard(state.selectedId);
      }
    },
    fit() {
      fitAll(true);
    },
    centerOn(id) {
      if (state.destroyed || !state.model.byId.has(id)) return;
      if (state.mode === 'flow' && !state.placed.has(id)) {
        state.pins.add(id);
        refresh({ layout: true });
      }
      const p = state.placed.get(id);
      if (!p) return;
      viewport.centerOn({ x: p.x + p.w / 2, y: p.y + p.h / 2 }, { scale: Math.max(viewport.state.k, COMFORTABLE), animate: true });
      setTimeout(() => {
        if (state.destroyed) return;
        syncNodes();
        flash([id]);
      }, 300);
    },
    destroy() {
      state.destroyed = true;
      clearTimeout(hoverTimer);
      if (resizeObserver) resizeObserver.disconnect();
      viewport.destroy();
      root.remove();
    },
  };
}

export { MAX_SCALE, MIN_SCALE };
