// When to draw. Screens call `invalidate()` after anything they show has changed; the page
// is then drawn once, on the next frame, however many changes asked for it. Dialogs, menus
// and toasts live in their own layer with their own drawing, so typing in a dialog does not
// redraw the list behind it.

let drawPage = () => {};
let drawLayer = () => {};
let pagePending = false;
let layerPending = false;

const soon = (work) => {
  // A hidden tab gets no animation frames; a timer still runs there.
  if (document.visibilityState === 'visible') requestAnimationFrame(work);
  else setTimeout(work, 50);
};

export function setDrawing(page, layer) {
  drawPage = page;
  drawLayer = layer;
}

/** Draw the page again soon. */
export function invalidate() {
  if (pagePending) return;
  pagePending = true;
  soon(() => {
    pagePending = false;
    drawPage();
  });
}

/** Draw the layer of dialogs, menus and toasts again soon. */
export function invalidateLayer() {
  if (layerPending) return;
  layerPending = true;
  soon(() => {
    layerPending = false;
    drawLayer();
  });
}

/** Draw both now: after a language change every string on screen is different. */
export function drawNow() {
  drawPage();
  drawLayer();
}
