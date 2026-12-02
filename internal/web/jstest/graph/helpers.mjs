// Shared by the graph tests. Not a test file itself.

import { buildModel, selectVisible } from '../../assets/js/graph/model.js';
import { layoutFlow } from '../../assets/js/graph/flow-layout.js';
import { fixtureByName } from '../../dev/graph-fixtures.mjs';

const cache = new Map();

/** A fixture by name, generated once. Tests must not change it: copy first. */
export function fixture(name) {
  if (!cache.has(name)) cache.set(name, fixtureByName(name));
  return cache.get(name);
}

/** A record summary with the fields the graph reads; everything else gets a plain default. */
export function record(id, fields = {}) {
  return {
    id,
    projectId: 1,
    kind: 'task',
    status: 'open',
    title: `Record ${id}`,
    headline: `Record ${id}`,
    preview: '',
    tags: [],
    paths: [],
    source: 'app',
    assignee: null,
    claimedAt: null,
    stale: false,
    isSuperseded: false,
    linkCount: 0,
    createdAt: 1_000 * id,
    updatedAt: 1_000 * id,
    ...fields,
  };
}

let nextLink = 1;

/** A link that reads "source relation target", like the API's. */
export function link(sourceId, relation, targetId, note = '') {
  return { id: nextLink++, sourceId, targetId, relation, note, createdBy: 'app', createdAt: 0 };
}

/** Model, selection and flow layout in one go. `show` is what the person unfolded. */
export function flowOf(records, links, show = {}) {
  const model = buildModel(records, links);
  const selection = selectVisible(model, show);
  const layout = layoutFlow(model, selection, { hiddenRelations: show.hiddenRelations });
  const placed = new Map(layout.nodes.map((node) => [node.id, node]));
  return { model, selection, layout, placed };
}

export function rectsOverlap(a, b, slack = 0) {
  return a.x < b.x + b.w - slack && b.x < a.x + a.w - slack && a.y < b.y + b.h - slack && b.y < a.y + a.h - slack;
}

/** Pairs of cards that overlap. Cards are compared within their column neighbourhood, so this stays fast. */
export function overlappingCards(nodes) {
  const sorted = nodes.slice().sort((a, b) => a.x - b.x || a.y - b.y);
  const found = [];
  for (let i = 0; i < sorted.length; i++) {
    for (let j = i + 1; j < sorted.length && sorted[j].x < sorted[i].x + sorted[i].w; j++) {
      if (rectsOverlap(sorted[i], sorted[j])) found.push([sorted[i].id, sorted[j].id]);
    }
  }
  return found;
}

/** Points along an SVG path made of absolute M, L, C and Z commands. */
export function samplePath(d, steps = 16) {
  const points = [];
  const tokens = d.match(/[MLCZ]|-?\d+(?:\.\d+)?/g) ?? [];
  let i = 0;
  let at = null;
  const number = () => Number(tokens[i++]);
  while (i < tokens.length) {
    const command = tokens[i++];
    if (command === 'M') {
      at = { x: number(), y: number() };
      points.push(at);
    } else if (command === 'L') {
      const to = { x: number(), y: number() };
      for (let s = 1; s <= steps; s++) points.push({ x: at.x + ((to.x - at.x) * s) / steps, y: at.y + ((to.y - at.y) * s) / steps });
      at = to;
    } else if (command === 'C') {
      const c1 = { x: number(), y: number() };
      const c2 = { x: number(), y: number() };
      const to = { x: number(), y: number() };
      for (let s = 1; s <= steps; s++) {
        const t = s / steps;
        const u = 1 - t;
        points.push({
          x: u * u * u * at.x + 3 * u * u * t * c1.x + 3 * u * t * t * c2.x + t * t * t * to.x,
          y: u * u * u * at.y + 3 * u * u * t * c1.y + 3 * u * t * t * c2.y + t * t * t * to.y,
        });
      }
      at = to;
    }
  }
  return points;
}

/** The same lists in another order: a layout must not depend on the order it is handed things in. */
export function shuffled(list, seed = 1) {
  const out = list.slice();
  let a = seed >>> 0;
  const rand = () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  for (let i = out.length - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [out[i], out[j]] = [out[j], out[i]];
  }
  return out;
}
