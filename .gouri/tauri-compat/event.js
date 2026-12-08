import { getWindow } from './core.js';

export const TauriEvent = Object.freeze({
  WINDOW_RESIZED: 'tauri://resize',
  WINDOW_MOVED: 'tauri://move',
  WINDOW_CLOSE_REQUESTED: 'tauri://close-requested',
  WINDOW_DESTROYED: 'tauri://destroyed',
  WINDOW_FOCUS: 'tauri://focus',
  WINDOW_BLUR: 'tauri://blur',
  WINDOW_SCALE_FACTOR_CHANGED: 'tauri://scale-change',
  WINDOW_THEME_CHANGED: 'tauri://theme-changed',
  WEBVIEW_CREATED: 'tauri://webview-created',
  DRAG_ENTER: 'tauri://drag-enter',
  DRAG_OVER: 'tauri://drag-over',
  DRAG_DROP: 'tauri://drag-drop',
  DRAG_LEAVE: 'tauri://drag-leave',
});

let nextListenerId = 1;

function toChannelName(event) {
  if (typeof event !== 'string' || event.length === 0) {
    throw new TypeError('event name must be a non-empty string');
  }
  return `gouri://${event}`;
}

function getEventTarget() {
  const win = getWindow();
  if (
    !win ||
    typeof win.addEventListener !== 'function' ||
    typeof win.removeEventListener !== 'function'
  ) {
    throw new Error(
      'Gouri event bridge unavailable: window.addEventListener/removeEventListener is not defined'
    );
  }
  return win;
}

function createCustomEvent(name, payload) {
  if (typeof CustomEvent === 'function') {
    return new CustomEvent(name, { detail: payload });
  }
  const ev = new Event(name);
  ev.detail = payload;
  return ev;
}

/**
 * Listens to a Gouri event (`CustomEvent("gouri://" + event)` on `window`) and
 * invokes `handler` with a Tauri-compatible `{ event, id, payload }` object.
 *
 * @template T
 * @param {string} event
 * @param {(event: { event: string, id: number, payload: T }) => void} handler
 * @param {Record<string, unknown>} [_options]
 * @returns {Promise<() => void>}
 */
export async function listen(event, handler, _options) {
  if (typeof handler !== 'function') {
    throw new TypeError('listen: handler must be a function');
  }
  const target = getEventTarget();
  const channel = toChannelName(event);
  const id = nextListenerId++;

  let active = true;
  const listener = (domEvent) => {
    if (!active) return;
    handler({
      event,
      id,
      payload: domEvent?.detail,
    });
  };

  target.addEventListener(channel, listener);

  return () => {
    if (!active) return;
    active = false;
    target.removeEventListener(channel, listener);
  };
}

/**
 * Listens to a single occurrence of a Gouri event, then automatically unlistens.
 *
 * @template T
 * @param {string} event
 * @param {(event: { event: string, id: number, payload: T }) => void} handler
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<() => void>}
 */
export async function once(event, handler, options) {
  if (typeof handler !== 'function') {
    throw new TypeError('once: handler must be a function');
  }
  let unlisten = () => {};
  unlisten = await listen(
    event,
    (payload) => {
      unlisten();
      handler(payload);
    },
    options
  );
  return unlisten;
}

/**
 * Broadcasts an event to all windows via Go IPC (`plugin:event|emit`), or
 * `window.__GOURI_INTERNALS__.emit` when present. Falls back to local
 * `CustomEvent("gouri://" + event, { detail: payload })` dispatch only when
 * running outside a WebView/test harness without `__GOURI_INTERNALS__`.
 *
 * @param {string} event
 * @param {unknown} [payload]
 * @returns {Promise<void>}
 */
export async function emit(event, payload) {
  const channel = toChannelName(event);
  const win = getWindow();
  const internals = win?.__GOURI_INTERNALS__;

  if (typeof internals?.emit === 'function') {
    await internals.emit(event, payload);
    return;
  }

  if (typeof internals?.invoke === 'function') {
    await internals.invoke('plugin:event|emit', {
      event,
      payload: payload === undefined ? null : payload,
    });
    return;
  }

  if (typeof win?.dispatchEvent === 'function') {
    win.dispatchEvent(createCustomEvent(channel, payload));
    return;
  }

  throw new Error(
    'Gouri event bridge unavailable: neither window.__GOURI_INTERNALS__.emit, window.__GOURI_INTERNALS__.invoke, nor window.dispatchEvent is available'
  );
}

function extractTargetLabel(target) {
  if (typeof target === 'string') {
    return target;
  }
  if (target && typeof target === 'object' && typeof target.label === 'string') {
    return target.label;
  }
  return undefined;
}

/**
 * Emits an event to a specific target window/label via Go IPC (`plugin:event|emit_to`),
 * delegating to `window.__GOURI_INTERNALS__.emitTo` or `window.__GOURI_INTERNALS__.invoke`.
 * Falls back to local `CustomEvent` dispatch only when `__GOURI_INTERNALS__` is absent.
 *
 * @param {string | Record<string, unknown>} target
 * @param {string} event
 * @param {unknown} [payload]
 * @returns {Promise<void>}
 */
export async function emitTo(target, event, payload) {
  toChannelName(event);
  const win = getWindow();
  const internals = win?.__GOURI_INTERNALS__;

  if (typeof internals?.emitTo === 'function') {
    await internals.emitTo(target, event, payload);
    return;
  }

  const targetLabel = extractTargetLabel(target);
  if (typeof internals?.invoke === 'function') {
    const resolvedLabel = targetLabel ?? (typeof target === 'string' ? target : '');
    await internals.invoke('plugin:event|emit_to', {
      label: resolvedLabel,
      target: resolvedLabel,
      event,
      payload: payload === undefined ? null : payload,
    });
    return;
  }

  await emit(event, payload);
}
