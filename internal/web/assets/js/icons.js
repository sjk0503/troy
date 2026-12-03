// Troy's own icons: small line drawings on a 16 by 16 grid, drawn in the current text colour.
// Kind is told by shape (never by colour alone), status by a glyph that is the same in
// lists, cards and chips.

import { s } from './dom.js';

// Each icon is a list of shapes: [tag, attributes]. A shape with `fill: 1` is filled.
const SHAPES = {
  // Kinds
  task: [['rect', { x: 2.5, y: 2.5, width: 11, height: 11, rx: 3 }], ['polyline', { points: '5.3,8.3 7.2,10.2 10.8,6.2' }]],
  decision: [['path', { d: 'M8 1.9 14.1 8 8 14.1 1.9 8Z' }], ['circle', { cx: 8, cy: 8, r: 1.3, fill: 1 }]],
  note: [['path', { d: 'M4.5 2.5h4.8l3.2 3.2v7.3a.5.5 0 0 1-.5.5h-7.5a.5.5 0 0 1-.5-.5v-10a.5.5 0 0 1 .5-.5Z' }], ['path', { d: 'M9.3 2.7v3h3M6.3 8.6h3.4M6.3 10.9h3.4' }]],
  result: [['path', { d: 'M8 1.9 13.5 4.9v6.2L8 14.1l-5.5-3V4.9Z' }], ['path', { d: 'M2.7 5 8 7.9l5.3-2.9M8 7.9v6' }]],
  prompt: [['path', { d: 'M3 3h10a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H8.3L5.2 14v-2.5H3a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1Z' }], ['path', { d: 'M5.4 5.9 7 7.3 5.4 8.7M8.6 8.7h2' }]],

  // Status
  check: [['polyline', { points: '3.4,8.6 6.5,11.6 12.6,4.8' }]],
  done: [['circle', { cx: 8, cy: 8, r: 6 }], ['polyline', { points: '5.3,8.2 7.2,10.1 10.8,6.2' }]],
  dropped: [['circle', { cx: 8, cy: 8, r: 6 }], ['path', { d: 'M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4' }]],
  blocked: [['path', { d: 'M4 2.5h8M4 13.5h8M4.8 2.5c0 3.2 3.2 3.4 3.2 5.5s-3.2 2.3-3.2 5.5M11.2 2.5c0 3.2-3.2 3.4-3.2 5.5s3.2 2.3 3.2 5.5' }]],
  replaced: [['path', { d: 'M4.6 6.2h5.2a3.2 3.2 0 0 1 0 6.4H6.5' }], ['polyline', { points: '7,3.6 4.4,6.2 7,8.8' }]],
  warning: [['path', { d: 'M8 2.3 14.2 13H1.8Z' }], ['path', { d: 'M8 6.6v3' }], ['circle', { cx: 8, cy: 11.2, r: 0.7, fill: 1 }]],
  info: [['circle', { cx: 8, cy: 8, r: 6 }], ['path', { d: 'M8 7.4v3.4' }], ['circle', { cx: 8, cy: 5.2, r: 0.7, fill: 1 }]],
  clock: [['circle', { cx: 8, cy: 8, r: 6 }], ['polyline', { points: '8,4.6 8,8 10.4,9.4' }]],
  lock: [['rect', { x: 3.5, y: 7, width: 9, height: 6.5, rx: 1.5 }], ['path', { d: 'M5.5 7V5.2a2.5 2.5 0 0 1 5 0V7' }]],

  // Navigation
  now: [['polyline', { points: '1.6,8.4 4.4,8.4 6.2,3.6 9.4,12.6 11.2,8.4 14.4,8.4' }]],
  graph: [['circle', { cx: 3.8, cy: 4, r: 1.8 }], ['circle', { cx: 12.2, cy: 6.2, r: 1.8 }], ['circle', { cx: 6, cy: 12.2, r: 1.8 }], ['path', { d: 'M5.5 4.5 10.5 5.7M4.3 5.8l1.2 4.7M10.8 7.4 7.4 11' }]],
  records: [['path', { d: 'M6 4h7.5M6 8h7.5M6 12h7.5' }], ['circle', { cx: 2.9, cy: 4, r: 0.9, fill: 1 }], ['circle', { cx: 2.9, cy: 8, r: 0.9, fill: 1 }], ['circle', { cx: 2.9, cy: 12, r: 0.9, fill: 1 }]],
  settings: [['path', { d: 'M2.5 4.8h5.3M11.2 4.8h2.3M2.5 11.2h2.3M8.2 11.2h5.3' }], ['circle', { cx: 9.5, cy: 4.8, r: 1.7 }], ['circle', { cx: 6.5, cy: 11.2, r: 1.7 }]],
  insights: [['path', { d: 'M2.5 13.5h11M4.5 11V8M8 11V3.8M11.5 11V6.2' }]],
  projects: [['rect', { x: 2.5, y: 2.5, width: 4.6, height: 4.6, rx: 1.2 }], ['rect', { x: 8.9, y: 2.5, width: 4.6, height: 4.6, rx: 1.2 }], ['rect', { x: 2.5, y: 8.9, width: 4.6, height: 4.6, rx: 1.2 }], ['rect', { x: 8.9, y: 8.9, width: 4.6, height: 4.6, rx: 1.2 }]],
  folder: [['path', { d: 'M2 4.4a1 1 0 0 1 1-1h3.1l1.5 1.7H13a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1Z' }]],
  archive: [['rect', { x: 2, y: 3, width: 12, height: 3, rx: 0.8 }], ['path', { d: 'M3 6v6.5a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1V6M6.5 9h3' }]],

  // Actions
  search: [['circle', { cx: 7, cy: 7, r: 4.3 }], ['path', { d: 'M10.3 10.3 13.6 13.6' }]],
  plus: [['path', { d: 'M8 3.3v9.4M3.3 8h9.4' }]],
  close: [['path', { d: 'M4.2 4.2l7.6 7.6M11.8 4.2l-7.6 7.6' }]],
  chevronDown: [['polyline', { points: '4,6.2 8,10.2 12,6.2' }]],
  chevronRight: [['polyline', { points: '6.2,4 10.2,8 6.2,12' }]],
  chevronUp: [['polyline', { points: '4,9.8 8,5.8 12,9.8' }]],
  arrowRight: [['path', { d: 'M3 8h9.6M9.2 4.4 12.8 8l-3.6 3.6' }]],
  arrowLeft: [['path', { d: 'M13 8H3.4M6.8 4.4 3.2 8l3.6 3.6' }]],
  copy: [['rect', { x: 5.5, y: 5.5, width: 8, height: 8, rx: 1.6 }], ['path', { d: 'M10.5 5.4V3.6a1.1 1.1 0 0 0-1.1-1.1H3.6a1.1 1.1 0 0 0-1.1 1.1v5.8a1.1 1.1 0 0 0 1.1 1.1h1.8' }]],
  edit: [['path', { d: 'M2.6 13.4l.7-3 7.4-7.4a1.4 1.4 0 0 1 2 0l.3.3a1.4 1.4 0 0 1 0 2l-7.4 7.4Z' }], ['path', { d: 'M9.6 4.1l2.3 2.3' }]],
  trash: [['path', { d: 'M2.8 4.5h10.4M6.2 4.5V3a.5.5 0 0 1 .5-.5h2.6a.5.5 0 0 1 .5.5v1.5M4.2 4.5l.6 8.1a1 1 0 0 0 1 .9h4.4a1 1 0 0 0 1-.9l.6-8.1M6.7 7.2v3.6M9.3 7.2v3.6' }]],
  link: [['path', { d: 'M6.9 9.1a2.6 2.6 0 0 0 3.7 0l2.2-2.2a2.6 2.6 0 0 0-3.7-3.7l-.8.8' }], ['path', { d: 'M9.1 6.9a2.6 2.6 0 0 0-3.7 0L3.2 9.1a2.6 2.6 0 0 0 3.7 3.7l.8-.8' }]],
  external: [['path', { d: 'M9.2 2.5h4.3v4.3M13.4 2.6 7.6 8.4M11.5 9.6v2.9a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h2.9' }]],
  download: [['path', { d: 'M8 2.5v8M4.6 7.4 8 10.8l3.4-3.4M3 13.5h10' }]],
  eye: [['path', { d: 'M1.6 8s2.4-4.4 6.4-4.4S14.4 8 14.4 8s-2.4 4.4-6.4 4.4S1.6 8 1.6 8Z' }], ['circle', { cx: 8, cy: 8, r: 1.9 }]],
  more: [['circle', { cx: 3.4, cy: 8, r: 1.1, fill: 1 }], ['circle', { cx: 8, cy: 8, r: 1.1, fill: 1 }], ['circle', { cx: 12.6, cy: 8, r: 1.1, fill: 1 }]],
  tag: [['path', { d: 'M2.5 3.5a1 1 0 0 1 1-1h4a1 1 0 0 1 .7.3l5 5a1 1 0 0 1 0 1.4l-4 4a1 1 0 0 1-1.4 0l-5-5a1 1 0 0 1-.3-.7Z' }], ['circle', { cx: 5.5, cy: 5.5, r: 0.9, fill: 1 }]],
  file: [['path', { d: 'M4.5 2.5h4.8l3.2 3.2v7.3a.5.5 0 0 1-.5.5h-7.5a.5.5 0 0 1-.5-.5v-10a.5.5 0 0 1 .5-.5Z' }], ['path', { d: 'M9.3 2.7v3h3' }]],
  history: [['path', { d: 'M2.6 8a5.4 5.4 0 1 0 1.7-3.9' }], ['polyline', { points: '2.4,2.6 2.6,5 5,4.8' }], ['polyline', { points: '8,5.2 8,8 10,9.2' }]],
  ended: [['circle', { cx: 8, cy: 8, r: 6 }], ['path', { d: 'M6.5 5.8v4.4M9.5 5.8v4.4' }]],
  release: [['path', { d: 'M9.5 7V5.2a2.5 2.5 0 0 0-4.9-.7' }], ['rect', { x: 3.5, y: 7, width: 9, height: 6.5, rx: 1.5 }]],
  command: [['path', { d: 'M5.8 5.8h4.4v4.4H5.8ZM5.8 5.8V4.3a1.5 1.5 0 1 0-1.5 1.5ZM10.2 5.8V4.3a1.5 1.5 0 1 1 1.5 1.5ZM5.8 10.2v1.5a1.5 1.5 0 1 1-1.5-1.5ZM10.2 10.2v1.5a1.5 1.5 0 1 0 1.5-1.5Z' }]],
  enter: [['path', { d: 'M12.5 3.5v4.2a1.5 1.5 0 0 1-1.5 1.5H3.6M6.2 6.4 3.4 9.2 6.2 12' }]],
  sidebar: [['rect', { x: 2, y: 3, width: 12, height: 10, rx: 2 }], ['path', { d: 'M6 3v10' }]],

  // People and machines
  agent: [['rect', { x: 2.8, y: 4.8, width: 10.4, height: 7.8, rx: 2.2 }], ['path', { d: 'M8 4.6V2.6' }], ['circle', { cx: 8, cy: 2.2, r: 0.7, fill: 1 }], ['circle', { cx: 6, cy: 8.5, r: 1, fill: 1 }], ['circle', { cx: 10, cy: 8.5, r: 1, fill: 1 }]],
  person: [['circle', { cx: 8, cy: 5.4, r: 2.6 }], ['path', { d: 'M3 13.6c.6-2.6 2.6-4 5-4s4.4 1.4 5 4' }]],
  plug: [['path', { d: 'M6 2.5v3M10 2.5v3M4.5 5.5h7v2.3a3.5 3.5 0 0 1-7 0ZM8 11.3v2.2' }]],
  database: [['ellipse', { cx: 8, cy: 4.2, rx: 5, ry: 1.9 }], ['path', { d: 'M3 4.2v7.6c0 1 2.2 1.9 5 1.9s5-.9 5-1.9V4.2M3 8c0 1 2.2 1.9 5 1.9s5-.9 5-1.9' }]],

  // Theme
  sun: [['circle', { cx: 8, cy: 8, r: 2.8 }], ['path', { d: 'M8 1.6v1.6M8 12.8v1.6M1.6 8h1.6M12.8 8h1.6M3.5 3.5l1.1 1.1M11.4 11.4l1.1 1.1M3.5 12.5l1.1-1.1M11.4 4.6l1.1-1.1' }]],
  moon: [['path', { d: 'M13.2 9.6A5.6 5.6 0 0 1 6.4 2.8a5.6 5.6 0 1 0 6.8 6.8Z' }]],
  monitor: [['rect', { x: 2, y: 3, width: 12, height: 8, rx: 1.4 }], ['path', { d: 'M6 13.5h4M8 11v2.5' }]],

  // The mark: a T drawn as three linked points.
  troy: [['path', { d: 'M3.6 4.2h8.8M8 4.2v7.6' }], ['circle', { cx: 3.6, cy: 4.2, r: 1.7, fill: 1 }], ['circle', { cx: 12.4, cy: 4.2, r: 1.7, fill: 1 }], ['circle', { cx: 8, cy: 12, r: 1.7, fill: 1 }]],
};

/**
 * An icon as an SVG element.
 * @param {string} name   a key of the table above
 * @param {{ size?: number, class?: string, label?: string }} options
 *        `label` makes the icon speak for itself; without it the icon is decoration.
 */
export function icon(name, { size = 16, class: className = '', label = '' } = {}) {
  const shapes = SHAPES[name] ?? SHAPES.info;
  return s('svg', {
    class: `icon icon-${name}${className ? ' ' + className : ''}`,
    viewBox: '0 0 16 16', width: size, height: size, fill: 'none', stroke: 'currentColor',
    'stroke-width': 1.5, 'stroke-linecap': 'round', 'stroke-linejoin': 'round',
    role: label ? 'img' : null, 'aria-label': label || null, 'aria-hidden': label ? null : 'true',
    static: `icon:${name}:${size}:${className}:${label}`,
  }, shapes.map(([tag, attributes]) => {
    const { fill, ...rest } = attributes;
    return s(tag, fill ? { ...rest, fill: 'currentColor', stroke: 'none' } : rest);
  }));
}

export function hasIcon(name) {
  return Object.hasOwn(SHAPES, name);
}

// MARK: Relation glyphs

// How each kind of link is drawn, here and in the graph: the same line style and colour.
const LINES = {
  depends_on: { color: 'var(--rel-depends)', dash: null, arrow: true },
  derived_from: { color: 'var(--rel-derived)', dash: '3 2.2', arrow: true },
  supersedes: { color: 'var(--rel-supersedes)', dash: '0.6 2.4', arrow: true },
  relates_to: { color: 'var(--rel-relates)', dash: '0.6 2.6', arrow: false },
  conflicts_with: { color: 'var(--rel-conflict)', dash: null, arrow: false },
  part_of: { color: 'var(--rel-part)', dash: null, arrow: false },
};

/**
 * A tiny picture of a link as it stands in the flow of work: earlier on the left, later on
 * the right, the arrow always pointing right. The filled point is the record being looked
 * at, the ring is the other one.
 *
 * @param {string} relation  a relation name
 * @param {'before'|'after'|'above'|'below'|'beside'} side  where the other record stands
 * @param {{ blocking?: boolean, width?: number }} options   `blocking` draws a wait in amber
 */
export function relationGlyph(relation, side, { blocking = false, width = 30 } = {}) {
  const line = LINES[relation] ?? LINES.relates_to;
  const color = blocking ? 'var(--rel-blocking)' : line.color;
  const height = 14;
  const shapes = [];
  const self = (cx, cy = 7) => s('circle', { cx, cy, r: 2.9, fill: 'var(--text)', stroke: 'none' });
  const other = (cx, cy = 7) => s('circle', { cx, cy, r: 2.4, fill: 'var(--surface)', stroke: color, 'stroke-width': 1.5 });

  if (relation === 'part_of') {
    // Containment: a frame with a point inside. The frame is the parent.
    const parentIsSelf = side === 'below';
    shapes.push(s('rect', {
      x: 4, y: 1.5, width: 22, height: 11, rx: 3.5, fill: 'none',
      stroke: parentIsSelf ? 'var(--text)' : color, 'stroke-width': parentIsSelf ? 1.8 : 1.5,
    }));
    if (parentIsSelf) {
      shapes.push(other(11), other(19));
    } else {
      shapes.push(self(15));
    }
  } else {
    const selfLeft = side === 'after' || side === 'beside';
    const from = 6.5;
    const to = line.arrow ? 20.5 : 23.5;
    if (relation === 'conflicts_with') {
      shapes.push(s('path', { d: `M${from} 7H12M18 7H${to}`, stroke: color, 'stroke-width': 1.5, 'stroke-linecap': 'round', fill: 'none' }));
      shapes.push(s('path', { d: 'M13.2 4.4l3.6 5.2M16.8 4.4l-3.6 5.2', stroke: color, 'stroke-width': 1.6, 'stroke-linecap': 'round', fill: 'none' }));
    } else {
      shapes.push(s('path', {
        d: `M${from} 7H${to}`, stroke: color, 'stroke-width': 1.5, 'stroke-linecap': 'round', fill: 'none',
        'stroke-dasharray': line.dash,
      }));
    }
    if (line.arrow) {
      shapes.push(s('path', { d: 'M18.6 3.9 22.2 7l-3.6 3.1', stroke: color, 'stroke-width': 1.5, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', fill: 'none' }));
    }
    shapes.push(selfLeft ? self(3.5) : other(3.5));
    shapes.push(selfLeft ? other(26.5) : self(26.5));
  }
  return s('svg', {
    class: 'rel-glyph', viewBox: `0 0 30 ${height}`, width, height: Math.round((width / 30) * height), 'aria-hidden': 'true',
    static: `rel:${relation}:${side}:${blocking}:${width}`,
  }, shapes);
}
