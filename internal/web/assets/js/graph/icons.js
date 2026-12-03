// Small monochrome icons, drawn here so the module needs no font and no image.
// Every icon is a 16 by 16 SVG that takes its colour from the text around it.

const SVG = 'http://www.w3.org/2000/svg';

// Each shape: [path data, 'stroke' | 'fill']
const SHAPES = {
  // Kinds
  task: [
    ['M4.2 2.5h7.6a1.7 1.7 0 0 1 1.7 1.7v7.6a1.7 1.7 0 0 1-1.7 1.7H4.2a1.7 1.7 0 0 1-1.7-1.7V4.2a1.7 1.7 0 0 1 1.7-1.7z', 'stroke'],
    ['M5.3 8.3l1.9 1.9 3.6-4.2', 'stroke'],
  ],
  decision: [
    ['M8 1.7l6.3 6.3L8 14.3 1.7 8z', 'stroke'],
    ['M8 6.2a1.8 1.8 0 1 0 0 3.6 1.8 1.8 0 0 0 0-3.6z', 'fill'],
  ],
  note: [
    ['M4 2.5h5.2l2.8 2.8v8.2H4z', 'stroke'],
    ['M9.2 2.5v2.8H12', 'stroke'],
    ['M6 8.4h4M6 10.8h2.8', 'stroke'],
  ],
  result: [
    ['M8 1.8l5.4 3v6.4L8 14.2l-5.4-3V4.8z', 'stroke'],
    ['M2.6 4.8L8 7.9l5.4-3.1M8 7.9v6.3', 'stroke'],
  ],
  prompt: [
    ['M2.5 3h11v8H8.4L5.2 13.6V11H2.5z', 'stroke'],
    ['M5.2 5.8l1.7 1.3-1.7 1.3M8.4 8.6h2.4', 'stroke'],
  ],

  // Statuses
  doing: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M8 2.2a5.8 5.8 0 0 1 0 11.6z', 'fill'],
  ],
  // Claimed, but the session behind the claim has ended: paused.
  stopped: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M6.4 5.7v4.6M9.6 5.7v4.6', 'stroke'],
  ],
  ready: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M6.7 5.4l4 2.6-4 2.6z', 'fill'],
  ],
  blocked: [
    ['M4.3 2.5h7.4M4.3 13.5h7.4', 'stroke'],
    ['M5.2 2.5c0 3.2 2.8 3.5 2.8 5.5s-2.8 2.3-2.8 5.5M10.8 2.5c0 3.2-2.8 3.5-2.8 5.5s2.8 2.3 2.8 5.5', 'stroke'],
  ],
  open: [['M8 2.7a5.3 5.3 0 1 0 0 10.6A5.3 5.3 0 0 0 8 2.7z', 'stroke']],
  done: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M5.3 8.2l1.9 1.9 3.6-4', 'stroke'],
  ],
  dropped: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M5.9 5.9l4.2 4.2M10.1 5.9l-4.2 4.2', 'stroke'],
  ],
  superseded: [
    ['M3 6.6a5.2 5.2 0 0 1 9.3-1.8M12.8 2.4v2.8H10', 'stroke'],
    ['M13 9.4a5.2 5.2 0 0 1-9.3 1.8M3.2 13.6v-2.8H6', 'stroke'],
  ],

  // Signals
  warning: [
    ['M8 2l6.4 11.2H1.6z', 'stroke'],
    ['M8 6.3v3.3M8 11.4v.3', 'stroke'],
  ],
  stale: [
    ['M8 2.2a5.8 5.8 0 1 0 0 11.6A5.8 5.8 0 0 0 8 2.2z', 'stroke'],
    ['M8 4.8V8l2.1 1.5', 'stroke'],
  ],
  parts: [
    ['M2.5 2.5h7v7h-7z', 'stroke'],
    ['M11.5 6.5h2v7h-7v-2', 'stroke'],
  ],
  folder: [['M2 4.2h4.2l1.4 1.6H14v7H2z', 'stroke']],

  // Controls
  plus: [['M8 3.2v9.6M3.2 8h9.6', 'stroke']],
  minus: [['M3.2 8h9.6', 'stroke']],
  fit: [['M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10', 'stroke']],
  back: [['M9.8 3.2L5 8l4.8 4.8', 'stroke']],
  flow: [
    ['M1.8 5.2h3.6v3.6H1.8zM10.6 2.2h3.6v3.6h-3.6zM10.6 10.2h3.6v3.6h-3.6z', 'stroke'],
    ['M5.4 7c2.6 0 2.6-3 5.2-3M5.4 7c2.6 0 2.6 5 5.2 5', 'stroke'],
  ],
  focus: [
    ['M8 5.2a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6z', 'stroke'],
    ['M8 1.5v2.2M8 12.3v2.2M1.5 8h2.2M12.3 8h2.2', 'stroke'],
  ],
  eye: [
    ['M1.6 8c1.6-2.9 3.8-4.3 6.4-4.3S12.8 5.1 14.4 8c-1.6 2.9-3.8 4.3-6.4 4.3S3.2 10.9 1.6 8z', 'stroke'],
    ['M8 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z', 'stroke'],
  ],
  eyeOff: [
    ['M3.3 5.6C2.6 6.3 2 7.1 1.6 8c1.6 2.9 3.8 4.3 6.4 4.3 1 0 1.9-.2 2.8-.6M6.4 3.9c.5-.1 1-.2 1.6-.2 2.6 0 4.8 1.4 6.4 4.3-.4.8-.9 1.5-1.5 2.1', 'stroke'],
    ['M2.5 2.5l11 11', 'stroke'],
  ],
  check: [['M3.4 8.4l3 3 6.2-6.8', 'stroke']],
  chevronDown: [['M3.6 6l4.4 4.4L12.4 6', 'stroke']],
  chevronRight: [['M6 3.6l4.4 4.4L6 12.4', 'stroke']],
};

/** An icon element. `name` is a kind, a status or one of the control names above. */
export function icon(name, className = '') {
  const svg = document.createElementNS(SVG, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('width', '16');
  svg.setAttribute('height', '16');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');
  svg.setAttribute('class', `tg-icon tg-icon--${name}${className ? ' ' + className : ''}`);
  for (const [d, paint] of SHAPES[name] ?? SHAPES.open) {
    const path = document.createElementNS(SVG, 'path');
    path.setAttribute('d', d);
    if (paint === 'fill') {
      path.setAttribute('fill', 'currentColor');
      path.setAttribute('stroke', 'none');
    } else {
      path.setAttribute('fill', 'none');
      path.setAttribute('stroke', 'currentColor');
      path.setAttribute('stroke-width', '1.5');
      path.setAttribute('stroke-linecap', 'round');
      path.setAttribute('stroke-linejoin', 'round');
    }
    svg.appendChild(path);
  }
  return svg;
}

export function svgElement(tag, attributes = {}) {
  const el = document.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attributes)) el.setAttribute(name, value);
  return el;
}
