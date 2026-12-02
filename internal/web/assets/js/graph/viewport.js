// Pan and zoom for one element (the "world") inside another (the viewport).
//
// - Drag anywhere to pan. A drag never ends in a click.
// - Two-finger scroll or the wheel pans; with Ctrl or Cmd it zooms around the pointer, which
//   is also what a trackpad pinch sends. When the view cannot move any further in the
//   direction of a scroll, the event is left alone so the page around the graph scrolls.
// - Two touch points pinch.

export const MIN_SCALE = 0.12;
export const MAX_SCALE = 2;

const DRAG_THRESHOLD = 4;

export function createViewport(element, world, hooks = {}) {
  const view = { x: 0, y: 0, k: 1 };
  const content = { w: 0, h: 0 };
  let tween = 0;
  let drag = null;
  let suppressClick = false;
  const pointers = new Map();
  let pinch = null;
  const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

  const size = () => ({ w: element.clientWidth, h: element.clientHeight });

  function clamp(next) {
    const { w, h } = size();
    const k = Math.max(MIN_SCALE, Math.min(MAX_SCALE, next.k));
    // Some of the content always stays in view.
    const keepX = Math.min(140, w / 3);
    const keepY = Math.min(110, h / 3);
    const x = Math.max(keepX - content.w * k, Math.min(w - keepX, next.x));
    const y = Math.max(keepY - content.h * k, Math.min(h - keepY, next.y));
    return { x, y, k };
  }

  function apply(next, reason) {
    const c = clamp(next);
    const moved = c.x !== view.x || c.y !== view.y || c.k !== view.k;
    view.x = c.x;
    view.y = c.y;
    view.k = c.k;
    world.style.transform = `translate(${Math.round(view.x * 100) / 100}px, ${Math.round(view.y * 100) / 100}px) scale(${Math.round(view.k * 10000) / 10000})`;
    if (moved && hooks.onChange) hooks.onChange(view, reason);
    return moved;
  }

  function stopTween() {
    if (tween) cancelAnimationFrame(tween);
    tween = 0;
  }

  function moveTo(next, animate) {
    stopTween();
    const target = clamp(next);
    if (!animate || reducedMotion()) {
      apply(target, 'jump');
      return;
    }
    const from = { ...view };
    const started = performance.now();
    const duration = 280;
    const step = (now) => {
      const t = Math.min(1, (now - started) / duration);
      const e = 1 - Math.pow(1 - t, 3);
      apply({ x: from.x + (target.x - from.x) * e, y: from.y + (target.y - from.y) * e, k: from.k + (target.k - from.k) * e }, 'tween');
      tween = t < 1 ? requestAnimationFrame(step) : 0;
    };
    tween = requestAnimationFrame(step);
  }

  function zoomAt(factor, px, py, animate = false) {
    const { w, h } = size();
    const cx = px ?? w / 2;
    const cy = py ?? h / 2;
    const k = Math.max(MIN_SCALE, Math.min(MAX_SCALE, view.k * factor));
    const ratio = k / view.k;
    moveTo({ x: cx - (cx - view.x) * ratio, y: cy - (cy - view.y) * ratio, k }, animate);
  }

  /** The scale at which a rectangle of world units fits the viewport. */
  function scaleFor(rect, pad = 24) {
    const { w, h } = size();
    if (rect.w <= 0 || rect.h <= 0 || w <= 0 || h <= 0) return 1;
    return Math.min((w - 2 * pad) / rect.w, (h - 2 * pad) / rect.h);
  }

  /** Shows a rectangle of world units, centred, at the largest scale within the limits given. */
  function frame(rect, { min = MIN_SCALE, max = 1, pad = 24, animate = false, alignTop = false } = {}) {
    const { w, h } = size();
    const k = Math.max(min, Math.min(max, scaleFor(rect, pad)));
    const x = (w - rect.w * k) / 2 - rect.x * k;
    let y = (h - rect.h * k) / 2 - rect.y * k;
    if (alignTop && rect.h * k > h - 2 * pad) y = pad - rect.y * k;
    moveTo({ x, y, k }, animate);
  }

  function centerOn(point, { scale = null, animate = true } = {}) {
    const { w, h } = size();
    const k = scale ?? view.k;
    moveTo({ x: w / 2 - point.x * k, y: h / 2 - point.y * k, k }, animate);
  }

  /** Pans just enough to bring a rectangle of world units into view. */
  function reveal(rect, { margin = 48, animate = true } = {}) {
    const { w, h } = size();
    const left = rect.x * view.k + view.x;
    const top = rect.y * view.k + view.y;
    const right = left + rect.w * view.k;
    const bottom = top + rect.h * view.k;
    let dx = 0;
    let dy = 0;
    if (left < margin) dx = margin - left;
    else if (right > w - margin) dx = Math.max(w - margin - right, margin - left);
    if (top < margin) dy = margin - top;
    else if (bottom > h - margin) dy = Math.max(h - margin - bottom, margin - top);
    if (dx || dy) moveTo({ x: view.x + dx, y: view.y + dy, k: view.k }, animate);
  }

  /** The part of the world that is on screen, in world units. */
  function visibleRect(margin = 0) {
    const { w, h } = size();
    return {
      x0: (-view.x - margin) / view.k,
      y0: (-view.y - margin) / view.k,
      x1: (w - view.x + margin) / view.k,
      y1: (h - view.y + margin) / view.k,
    };
  }

  // ---- Input ---------------------------------------------------------------------------------

  const local = (event) => {
    const box = element.getBoundingClientRect();
    return { x: event.clientX - box.left, y: event.clientY - box.top };
  };

  function onPointerDown(event) {
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    stopTween();
    pointers.set(event.pointerId, local(event));
    if (pointers.size === 2) {
      const [a, b] = [...pointers.values()];
      pinch = { distance: Math.hypot(a.x - b.x, a.y - b.y) || 1, k: view.k };
      drag = null;
      return;
    }
    drag = { id: event.pointerId, startX: event.clientX, startY: event.clientY, viewX: view.x, viewY: view.y, moving: false };
  }

  function onPointerMove(event) {
    if (!pointers.has(event.pointerId)) return;
    pointers.set(event.pointerId, local(event));
    if (pinch && pointers.size === 2) {
      const [a, b] = [...pointers.values()];
      const distance = Math.hypot(a.x - b.x, a.y - b.y) || 1;
      const k = Math.max(MIN_SCALE, Math.min(MAX_SCALE, pinch.k * (distance / pinch.distance)));
      const cx = (a.x + b.x) / 2;
      const cy = (a.y + b.y) / 2;
      const ratio = k / view.k;
      apply({ x: cx - (cx - view.x) * ratio, y: cy - (cy - view.y) * ratio, k }, 'zoom');
      suppressClick = true;
      return;
    }
    if (!drag || drag.id !== event.pointerId) return;
    const dx = event.clientX - drag.startX;
    const dy = event.clientY - drag.startY;
    if (!drag.moving) {
      if (Math.hypot(dx, dy) < DRAG_THRESHOLD) return;
      drag.moving = true;
      element.classList.add('is-panning');
      try {
        element.setPointerCapture(event.pointerId);
      } catch {
        // The pointer is already gone; the drag simply ends on the next event.
      }
    }
    apply({ x: drag.viewX + dx, y: drag.viewY + dy, k: view.k }, 'pan');
  }

  function onPointerEnd(event) {
    pointers.delete(event.pointerId);
    if (pointers.size < 2) pinch = null;
    if (drag && drag.id === event.pointerId) {
      if (drag.moving) {
        suppressClick = true;
        // The click that follows a drag arrives right after this event; forget it afterwards.
        setTimeout(() => (suppressClick = false), 0);
        element.classList.remove('is-panning');
        if (hooks.onSettle) hooks.onSettle(view);
      }
      drag = null;
    }
  }

  function onClickCapture(event) {
    if (!suppressClick) return;
    suppressClick = false;
    event.stopPropagation();
    event.preventDefault();
  }

  function onWheel(event) {
    const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? size().h : 1;
    if (event.ctrlKey || event.metaKey) {
      event.preventDefault();
      stopTween();
      const point = local(event);
      // A pinch sends small deltas, a wheel notch large ones: bound the step either way.
      const dy = Math.max(-60, Math.min(60, event.deltaY * unit));
      const k = Math.max(MIN_SCALE, Math.min(MAX_SCALE, view.k * Math.exp(-dy * 0.01)));
      const ratio = k / view.k;
      apply({ x: point.x - (point.x - view.x) * ratio, y: point.y - (point.y - view.y) * ratio, k }, 'zoom');
      return;
    }
    stopTween();
    let dx = event.deltaX * unit;
    let dy = event.deltaY * unit;
    if (event.shiftKey && !dx) {
      dx = dy;
      dy = 0;
    }
    const moved = apply({ x: view.x - dx, y: view.y - dy, k: view.k }, 'pan');
    // At the edge the scroll belongs to the page.
    if (moved) event.preventDefault();
  }

  // Safari reports a trackpad pinch as gesture events.
  let gestureScale = 1;
  function onGestureStart(event) {
    event.preventDefault();
    gestureScale = view.k;
  }
  function onGestureChange(event) {
    event.preventDefault();
    const point = local(event);
    const k = Math.max(MIN_SCALE, Math.min(MAX_SCALE, gestureScale * event.scale));
    const ratio = k / view.k;
    apply({ x: point.x - (point.x - view.x) * ratio, y: point.y - (point.y - view.y) * ratio, k }, 'zoom');
  }

  element.addEventListener('pointerdown', onPointerDown);
  element.addEventListener('pointermove', onPointerMove);
  element.addEventListener('pointerup', onPointerEnd);
  element.addEventListener('pointercancel', onPointerEnd);
  element.addEventListener('click', onClickCapture, true);
  element.addEventListener('wheel', onWheel, { passive: false });
  element.addEventListener('gesturestart', onGestureStart);
  element.addEventListener('gesturechange', onGestureChange);

  apply(view, 'init');

  return {
    get state() {
      return view;
    },
    size,
    setContent(w, h) {
      content.w = w;
      content.h = h;
    },
    set(next, animate = false) {
      moveTo(next, animate);
    },
    zoomAt,
    scaleFor,
    frame,
    centerOn,
    reveal,
    visibleRect,
    destroy() {
      stopTween();
      element.removeEventListener('pointerdown', onPointerDown);
      element.removeEventListener('pointermove', onPointerMove);
      element.removeEventListener('pointerup', onPointerEnd);
      element.removeEventListener('pointercancel', onPointerEnd);
      element.removeEventListener('click', onClickCapture, true);
      element.removeEventListener('wheel', onWheel);
      element.removeEventListener('gesturestart', onGestureStart);
      element.removeEventListener('gesturechange', onGestureChange);
    },
  };
}
