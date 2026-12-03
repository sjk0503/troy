// The layer above the page: dialogs, menus and toasts.
//
// A dialog is a function that returns its content; it is drawn again whenever
// `invalidateLayer()` is called, so what is typed in it lives in plain variables of the
// module that opened it. While a dialog is open the page behind it is inert.

import { h, patch, cx } from './dom.js';
import { icon } from './icons.js';
import { L, withParticle } from './i18n.js';
import { invalidateLayer } from './render.js';

// MARK: Toasts

let toasts = [];
let nextToast = 1;

/**
 * A short message at the bottom of the window. `kind` is 'info', 'ok' or 'error'.
 * An error stays longer, and can be dismissed.
 */
export function toast(message, kind = 'info') {
  const id = nextToast++;
  toasts.push({ id, message, kind });
  if (toasts.length > 4) toasts.shift();
  invalidateLayer();
  setTimeout(() => dismissToast(id), kind === 'error' ? 9000 : 3200);
}

function dismissToast(id) {
  const before = toasts.length;
  toasts = toasts.filter((item) => item.id !== id);
  if (toasts.length !== before) invalidateLayer();
}

function Toasts() {
  // A dialog keeps its buttons at its foot: while one is open, toasts show at the top of the
  // window instead, in the margin above the dialog, where they cover nothing to press.
  return h('div', { class: cx('toasts', dialogs.length > 0 && 'is-top'), role: 'status', 'aria-live': 'polite' }, toasts.map((item) =>
    h('div', { class: cx('toast', `toast-${item.kind}`), key: item.id },
      item.kind === 'error' ? icon('warning') : item.kind === 'ok' ? icon('check') : null,
      h('span', { class: 'toast-text' }, item.message),
      item.kind === 'error' && h('button', {
        class: 'icon-btn small', type: 'button', title: L('Dismiss', '닫기'), 'aria-label': L('Dismiss', '닫기'),
        onClick: () => dismissToast(item.id),
      }, icon('close', { size: 14 })))));
}

// MARK: Menus

let menu = null;

/**
 * Opens a small menu next to `anchor`.
 * @param {Element} anchor
 * @param {({ label: string, icon?: string, onSelect: () => void, danger?: boolean, checked?: boolean, hint?: string } | 'divider' | { heading: string } | null | false)[]} items
 * @param {{ align?: 'start' | 'end', width?: number }} options
 */
export function openMenu(anchor, items, { align = 'start', width = 0 } = {}) {
  const box = anchor.getBoundingClientRect();
  menu = { items: items.filter(Boolean), box, align, width, anchor, active: -1 };
  invalidateLayer();
}

export function closeMenu({ restoreFocus = false } = {}) {
  if (!menu) return;
  const anchor = menu.anchor;
  menu = null;
  invalidateLayer();
  if (restoreFocus && anchor?.isConnected) anchor.focus();
}

export function menuIsOpen() {
  return menu != null;
}

function choices() {
  return menu.items.filter((item) => item !== 'divider' && !item.heading);
}

function Menu() {
  if (!menu) return null;
  const { box, align } = menu;
  const below = window.innerHeight - box.bottom;
  const style = { 'min-width': `${Math.max(menu.width, 168)}px` };
  if (below < 260 && box.top > below) style.bottom = `${window.innerHeight - box.top + 4}px`;
  else style.top = `${box.bottom + 4}px`;
  if (align === 'end') style.right = `${Math.max(8, window.innerWidth - box.right)}px`;
  else style.left = `${Math.max(8, Math.min(box.left, window.innerWidth - 260))}px`;
  const selectable = choices();
  const run = (item) => {
    // Focus goes back to the button that opened the menu first, so a dialog the item opens
    // returns focus there when it closes (the menu item itself is gone by then).
    closeMenu({ restoreFocus: true });
    item.onSelect();
  };
  return h('div', { class: 'menu-scrim', onMousedown: (event) => { if (event.target === event.currentTarget) closeMenu(); } },
    h('div', {
      class: 'menu', role: 'menu', tabindex: -1, style,
      mounted: (node) => node.focus(),
      onKeydown: (event) => {
        if (event.key === 'Escape') {
          event.preventDefault();
          event.stopPropagation();
          closeMenu({ restoreFocus: true });
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault();
          const step = event.key === 'ArrowDown' ? 1 : -1;
          menu.active = (menu.active + step + selectable.length) % selectable.length;
          invalidateLayer();
        } else if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          if (selectable[menu.active]) run(selectable[menu.active]);
        } else if (event.key === 'Tab') {
          event.preventDefault();
          closeMenu({ restoreFocus: true });
        }
      },
    }, menu.items.map((item, index) => {
      if (item === 'divider') return h('div', { class: 'menu-divider', role: 'separator', key: `d${index}` });
      if (item.heading) return h('div', { class: 'menu-heading', key: `h${index}` }, item.heading);
      const active = selectable[menu.active] === item;
      return h('button', {
        class: cx('menu-item', item.danger && 'is-danger', active && 'is-active'), type: 'button', role: 'menuitem', key: `i${index}`,
        tabindex: -1, onClick: () => run(item),
        onMouseenter: () => {
          const at = selectable.indexOf(item);
          if (menu && menu.active !== at) {
            menu.active = at;
            invalidateLayer();
          }
        },
      },
      h('span', { class: 'menu-icon' }, item.checked ? icon('check', { size: 14 }) : item.icon ? icon(item.icon, { size: 14 }) : null),
      h('span', { class: 'menu-label' }, item.label),
      item.hint && h('span', { class: 'menu-hint' }, item.hint));
    })));
}

// MARK: Dialogs

/** @type {{ id: number, render: () => Node, onClose: () => void, size: string, label: string }[]} */
let dialogs = [];
let nextDialog = 1;
let returnFocus = null;

/**
 * Opens a dialog.
 * @param {{ render: () => Node|Node[], label: string, size?: 'small'|'medium'|'large', onRequestClose?: () => void }} dialog
 *        `render` returns the content; `onRequestClose` is asked when the person presses
 *        Escape or clicks beside the dialog (default: close).
 * @returns {number} an id for closeDialog
 */
export function openDialog({ render, label, size = 'medium', onRequestClose }) {
  if (dialogs.length === 0) returnFocus = document.activeElement;
  const id = nextDialog++;
  dialogs.push({ id, render, label, size, onRequestClose: onRequestClose ?? (() => closeDialog(id)) });
  menu = null;
  invalidateLayer();
  return id;
}

export function closeDialog(id) {
  const before = dialogs.length;
  dialogs = id == null ? dialogs.slice(0, -1) : dialogs.filter((dialog) => dialog.id !== id);
  if (dialogs.length === before) return;
  invalidateLayer();
  if (dialogs.length === 0 && returnFocus?.isConnected) {
    const target = returnFocus;
    returnFocus = null;
    // After the page is no longer inert.
    setTimeout(() => target.focus?.(), 0);
  }
}

export function dialogIsOpen() {
  return dialogs.length > 0;
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])';

function trapFocus(event, node) {
  if (event.key !== 'Tab') return;
  const items = Array.from(node.querySelectorAll(FOCUSABLE)).filter((item) => item.offsetParent !== null);
  if (items.length === 0) return;
  const first = items[0];
  const last = items[items.length - 1];
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault();
    first.focus();
  }
}

function Dialogs() {
  return dialogs.map((dialog, index) => {
    const top = index === dialogs.length - 1;
    return h('div', {
      class: cx('dialog-scrim', !top && 'is-under'), key: `dialog-${dialog.id}`, inert: !top,
      onMousedown: (event) => {
        if (event.target === event.currentTarget) dialog.onRequestClose();
      },
    },
    h('div', {
      class: cx('dialog', `dialog-${dialog.size}`), role: 'dialog', 'aria-modal': 'true', 'aria-label': dialog.label, tabindex: -1,
      mounted: (node) => {
        // The first field that asks for focus, else the dialog itself.
        const wanted = node.querySelector('[data-autofocus]') ?? node;
        wanted.focus();
        if (wanted.select && wanted.tagName === 'INPUT') wanted.select();
      },
      onKeydown: (event) => {
        if (event.key === 'Escape' && !event.defaultPrevented) {
          event.preventDefault();
          event.stopPropagation();
          dialog.onRequestClose();
          return;
        }
        trapFocus(event, event.currentTarget);
      },
    }, dialog.render()));
  });
}

/**
 * Asks before something that cannot be undone.
 * @param {{ title: string, message: string|Node, confirm: string, danger?: boolean, typed?: string, onConfirm: () => (void|Promise<void>) }} options
 *        With `typed`, the confirm button works only once that text has been typed.
 */
export function confirmDialog({ title, message, confirm, danger = false, typed = '', onConfirm }) {
  let entered = '';
  let busy = false;
  let failure = '';
  const ready = () => typed === '' || entered.trim() === typed.trim();
  const id = openDialog({
    label: title,
    size: 'small',
    render: () => {
      const go = async () => {
        if (!ready() || busy) return;
        busy = true;
        failure = '';
        invalidateLayer();
        try {
          await onConfirm();
          closeDialog(id);
        } catch (error) {
          busy = false;
          failure = error?.message ?? String(error);
          invalidateLayer();
        }
      };
      return h('form', { class: 'dialog-body confirm', onSubmit: (event) => { event.preventDefault(); go(); } },
        h('h2', { class: 'dialog-title' }, title),
        h('div', { class: 'confirm-message' }, message),
        typed !== '' && h('label', { class: 'field' },
          h('span', { class: 'field-label' }, L(`Type "${typed}" to confirm`, `확인하려면 ${withParticle(`"${typed}"`, '을', '를')} 입력하세요`)),
          h('input', {
            class: 'input', type: 'text', value: entered, autocomplete: 'off', spellcheck: 'false', 'data-autofocus': true,
            onInput: (event) => {
              entered = event.target.value;
              invalidateLayer();
            },
          })),
        failure && h('p', { class: 'form-error', role: 'alert' }, failure),
        h('div', { class: 'dialog-actions' },
          h('button', { class: 'btn', type: 'button', onClick: () => closeDialog(id), 'data-autofocus': typed === '' && danger ? true : null }, L('Cancel', '취소')),
          h('button', {
            class: cx('btn', danger ? 'danger-solid' : 'primary'), type: 'submit', disabled: !ready() || busy,
            'data-autofocus': typed === '' && !danger ? true : null,
          }, confirm)));
    },
  });
  return id;
}

// MARK: Drawing the layer

/** Extra content the layer shows above everything else (the command palette registers itself here). */
const extras = [];
export function addLayerPart(render) {
  extras.push(render);
}

export function drawLayer(root, pageRoot) {
  const parts = [Dialogs(), extras.map((render) => render()), Menu(), Toasts()];
  patch(root, parts);
  const modal = dialogs.length > 0 || root.querySelector('[data-modal]') != null;
  if (pageRoot.inert !== modal) pageRoot.inert = modal;
  // Focus belongs inside the open dialog. If it fell out (the focused control went away),
  // put it back, so Escape and Tab keep working.
  if (dialogs.length > 0 && !root.contains(document.activeElement)) {
    const top = root.querySelectorAll('.dialog');
    top[top.length - 1]?.focus();
  }
}

if (typeof window !== 'undefined') {
  // A menu belongs to where it was opened: it closes when the window changes under it.
  window.addEventListener('resize', () => closeMenu());
  window.addEventListener('blur', () => closeMenu());
  // Escape closes the top dialog wherever the focus is.
  window.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || event.defaultPrevented || dialogs.length === 0 || menu) return;
    if (event.target instanceof Element && event.target.closest('.dialog, .palette, .menu')) return;
    event.preventDefault();
    dialogs[dialogs.length - 1].onRequestClose();
  });
}
