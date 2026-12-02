// A tiny element builder and an in-place updater. No framework, no innerHTML.
//
// Screens are functions that build fresh DOM nodes from the current state. `patch` then
// changes the nodes already on the page until they match, instead of replacing them: an
// element that stays keeps its identity, so focus, scroll position, half-typed text and
// running animations survive a refresh, and nothing flickers.
//
//   h('button', { class: 'btn', onClick: save, disabled: busy }, icon('check'), L('Save', '저장'))
//
// Text always goes in as text nodes. Record titles and bodies are written by AI agents and
// are untrusted; there is deliberately no way to pass markup through here.

const SVG = 'http://www.w3.org/2000/svg';

function dispatch(event) {
  const handler = this._on?.[event.type];
  if (handler) handler.call(this, event);
}

function listen(node, handlers) {
  node._on = handlers;
  if (!handlers) return;
  node._types ??= new Set();
  for (const type of Object.keys(handlers)) {
    if (node._types.has(type)) continue;
    node._types.add(type);
    node.addEventListener(type, dispatch);
  }
}

function append(parent, child) {
  if (child == null || child === false || child === true || child === '') return;
  if (Array.isArray(child)) {
    for (const item of child) append(parent, item);
  } else if (child instanceof Node) {
    parent.appendChild(child);
  } else {
    parent.appendChild(document.createTextNode(String(child)));
  }
}

function build(node, props, children) {
  let handlers = null;
  let hooks = null;
  let value;
  if (props) {
    for (const [name, given] of Object.entries(props)) {
      if (given == null || given === false) continue;
      if (name === 'class') {
        const text = Array.isArray(given) ? given.filter(Boolean).join(' ') : String(given);
        if (text) node.setAttribute('class', text);
      } else if (name === 'style') {
        // Set through the style object, never as an attribute string: a strict
        // Content-Security-Policy allows the first and blocks the second.
        for (const [property, amount] of Object.entries(given)) {
          if (amount != null && amount !== false) node.style.setProperty(property, String(amount));
        }
      } else if (name === 'dataset') {
        for (const [key, text] of Object.entries(given)) {
          if (text != null) node.dataset[key] = String(text);
        }
      } else if (name === 'key') {
        node._key = given;
      } else if (name === 'static') {
        node._static = given;
      } else if (name === 'opaque') {
        node._opaque = true;
      } else if (name === 'keep') {
        node._keep = given;
      } else if (name === 'mounted' || name === 'unmounted' || name === 'updated') {
        (hooks ??= {})[name] = given;
      } else if (name === 'value') {
        value = given;
      } else if (name === 'checked' || name === 'indeterminate') {
        node[name] = !!given;
        (node._props ??= {})[name] = true;
      } else if (name.startsWith('on') && typeof given === 'function') {
        (handlers ??= {})[name.slice(2).toLowerCase()] = given;
      } else if (name === 'html' || name === 'innerHTML') {
        throw new Error('Markup strings are not accepted. Build elements instead.');
      } else if (given === true) {
        node.setAttribute(name, '');
      } else {
        node.setAttribute(name, String(given));
      }
    }
  }
  for (const child of children) append(node, child);
  // After the children: a select only takes a value one of its options has.
  if (value !== undefined) {
    node.value = String(value);
    (node._props ??= {}).value = true;
  }
  if (props?.checked === false) {
    node.checked = false;
    (node._props ??= {}).checked = true;
  }
  if (handlers) listen(node, handlers);
  if (hooks) node._hooks = hooks;
  return node;
}

/** An HTML element. Props: attributes, `class`, `style` (object), `key`, `on<Event>`, `value`, `checked`. */
export function h(tag, props, ...children) {
  return build(document.createElement(tag), props, children);
}

/** An SVG element. */
export function s(tag, props, ...children) {
  return build(document.createElementNS(SVG, tag), props, children);
}

/** A text node, for the rare place one is needed on its own. */
export function text(value) {
  return document.createTextNode(String(value));
}

// MARK: Updating in place

function sameKind(a, b) {
  if (a.nodeType !== b.nodeType) return false;
  if (a.nodeType !== 1) return true;
  if (a.localName !== b.localName || a.namespaceURI !== b.namespaceURI) return false;
  // An element whose inside belongs to someone else (the graph) is never reused for another.
  if (Boolean(a._opaque) !== Boolean(b._opaque)) return false;
  return a.localName !== 'input' || a.type === b.type;
}

// `mounted` and `updated` hooks wait here until the whole draw is in the page. A hook that
// measures (the graph, the live strip) then sees the layout as it will be shown, and not one
// where a panel that comes later in the same draw is still missing.
let waiting = null;

function later(node, hook) {
  const run = node._hooks?.[hook];
  if (!run) return;
  if (waiting) waiting.push([run, node]);
  else run(node);
}

function walk(node, hook) {
  if (node.nodeType !== 1) return;
  // Leaving is not put off: what is torn down must be gone before its successor starts.
  if (hook === 'unmounted') node._hooks?.unmounted?.(node);
  else later(node, hook);
  if (node._static != null && hook === 'mounted') return;
  for (let child = node.firstElementChild; child; child = child.nextElementSibling) walk(child, hook);
}

function patchNode(old, fresh) {
  if (old.nodeType !== 1) {
    if (old.nodeValue !== fresh.nodeValue) old.nodeValue = fresh.nodeValue;
    return;
  }
  // The same static content (an icon, a rendered body) needs no look inside.
  if (fresh._static != null && old._static === fresh._static) return;
  old._static = fresh._static;

  const keep = fresh._keep;
  for (const attribute of Array.from(old.attributes)) {
    if (!fresh.hasAttribute(attribute.name) && !(keep && keep.includes(attribute.name))) old.removeAttribute(attribute.name);
  }
  for (const attribute of Array.from(fresh.attributes)) {
    if (old.getAttribute(attribute.name) !== attribute.value) old.setAttribute(attribute.name, attribute.value);
  }
  listen(old, fresh._on ?? null);
  old._hooks = fresh._hooks;
  old._keep = keep;
  old._opaque = fresh._opaque;
  if (!fresh._opaque) syncChildren(old, Array.from(fresh.childNodes));

  // Form state last, and only where the screen said what it should be. An unchanged value
  // is not assigned again, so the caret of a field someone is typing in stays put.
  const props = fresh._props;
  if (props) {
    if (props.value && old.value !== fresh.value) old.value = fresh.value;
    if (props.checked && old.checked !== fresh.checked) old.checked = fresh.checked;
    if (props.indeterminate && old.indeterminate !== fresh.indeterminate) old.indeterminate = fresh.indeterminate;
  }
  old._props = props;
  later(old, 'updated');
}

function syncChildren(parent, fresh) {
  let keyed = null;
  for (let child = parent.firstChild; child; child = child.nextSibling) {
    if (child._key != null) (keyed ??= new Map()).set(child._key, child);
  }
  let cursor = parent.firstChild;
  for (const node of fresh) {
    let match = null;
    if (node._key != null) {
      const candidate = keyed?.get(node._key);
      if (candidate && sameKind(candidate, node)) {
        match = candidate;
        keyed.delete(node._key);
      }
    } else {
      // Keyed nodes are matched by key only; an unkeyed node pairs with the next unkeyed one.
      let probe = cursor;
      while (probe && probe._key != null) probe = probe.nextSibling;
      if (probe && sameKind(probe, node)) match = probe;
    }
    if (match) {
      if (match === cursor) cursor = cursor.nextSibling;
      else parent.insertBefore(match, cursor);
      patchNode(match, node);
    } else {
      parent.insertBefore(node, cursor);
      walk(node, 'mounted');
    }
  }
  while (cursor) {
    const next = cursor.nextSibling;
    walk(cursor, 'unmounted');
    parent.removeChild(cursor);
    cursor = next;
  }
}

/**
 * Makes the children of `parent` match `next` (a node, or nodes), changing as little as
 * possible. Hooks given as props run here: `unmounted(el)` when an element leaves, and, once
 * everything is in place, `mounted(el)` for an element that entered the page and `updated(el)`
 * for one that stayed and was brought up to date.
 */
export function patch(parent, next) {
  const fresh = [];
  const collect = (item) => {
    if (item == null || item === false || item === true || item === '') return;
    if (Array.isArray(item)) item.forEach(collect);
    else fresh.push(item instanceof Node ? item : document.createTextNode(String(item)));
  };
  collect(next);
  if (waiting) {
    // A hook that draws something itself: its hooks join the ones already waiting.
    syncChildren(parent, fresh);
    return;
  }
  waiting = [];
  try {
    syncChildren(parent, fresh);
  } finally {
    const hooks = waiting;
    waiting = null;
    for (const [run, node] of hooks) {
      try {
        run(node);
      } catch (error) {
        console.error(error);
      }
    }
  }
}

// MARK: Small helpers the screens share

/** `class` values joined, skipping the false ones: cx('row', selected && 'is-selected'). */
export function cx(...names) {
  return names.flat().filter(Boolean).join(' ');
}

/** Copies text to the clipboard. Resolves to true when it worked. */
export async function copyText(value) {
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch {
    // Older browsers, or a page that is not focused: the hidden field way.
    const field = document.createElement('textarea');
    field.value = value;
    field.setAttribute('readonly', '');
    field.style.setProperty('position', 'fixed');
    field.style.setProperty('opacity', '0');
    document.body.appendChild(field);
    field.select();
    let copied = false;
    try {
      copied = document.execCommand('copy');
    } catch {
      copied = false;
    }
    field.remove();
    return copied;
  }
}
