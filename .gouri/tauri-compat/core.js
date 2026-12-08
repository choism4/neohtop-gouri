let nextCallbackId = 1;

/**
 * Returns the active window-like global object.
 * Supports browser `window` and mocked `globalThis.window` in tests.
 */
export function getWindow() {
  if (typeof window !== 'undefined' && window !== null) {
    return window;
  }
  return globalThis;
}

/**
 * Returns Gouri's runtime bridge (`window.__GOURI_INTERNALS__`), or throws a
 * deterministic error when running outside the Gouri webview runtime.
 */
export function getGouriInternals() {
  const win = getWindow();
  const internals = win?.__GOURI_INTERNALS__;
  if (!internals || typeof internals.invoke !== 'function') {
    throw new Error(
      'Gouri runtime bridge unavailable: window.__GOURI_INTERNALS__.invoke is not initialized'
    );
  }
  return internals;
}

/**
 * Invokes a backend Gouri command over the IPC bridge.
 * Matches `@tauri-apps/api/core` `invoke(cmd, args, options)`.
 *
 * @template T
 * @param {string} cmd
 * @param {Record<string, unknown>} [args]
 * @param {Record<string, unknown>} [_options]
 * @returns {Promise<T>}
 */
export async function invoke(cmd, args = {}, options) {
  if (typeof cmd !== 'string' || cmd.length === 0) {
    throw new TypeError('invoke: cmd must be a non-empty string');
  }
  const internals = getGouriInternals();
  const payload =
    args instanceof ArrayBuffer || ArrayBuffer.isView(args) ? args : (args ?? {});
  return options !== undefined ? internals.invoke(cmd, payload, options) : internals.invoke(cmd, payload);
}

/**
 * Registers a callback on `window` under a deterministic handle name
 * (`__gouri_cb_<n>`) and returns its numeric callback ID.
 *
 * @template T
 * @param {(response: T) => void} [callback]
 * @param {boolean} [once=false]
 * @returns {number}
 */
export function transformCallback(callback, once = false) {
  const win = getWindow();
  if (win?.__TAURI_INTERNALS__ && typeof win.__TAURI_INTERNALS__.transformCallback === 'function') {
    return win.__TAURI_INTERNALS__.transformCallback(callback, once);
  }

  let id;
  let prop;
  do {
    id = nextCallbackId++;
    prop = `__gouri_cb_${id}`;
  } while (Object.prototype.hasOwnProperty.call(win, prop));

  Object.defineProperty(win, prop, {
    value: (response) => {
      if (once) {
        delete win[prop];
      }
      if (typeof callback === 'function') {
        return callback(response);
      }
      return undefined;
    },
    writable: true,
    configurable: true,
    enumerable: false,
  });

  return id;
}

/**
 * Minimal `@tauri-apps/api/core` `Channel<T>` compatibility class.
 *
 * @template T
 */
export class Channel {
  /**
   * @param {(response: T) => void} [onmessage]
   */
  constructor(onmessage) {
    /** @type {(response: T) => void} */
    this.onmessage = typeof onmessage === 'function' ? onmessage : () => {};
    /** @type {number} */
    this.id = transformCallback((message) => {
      this.onmessage(message);
    }, false);
  }

  /**
   * Serializes the channel in the Tauri v2 IPC wire format.
   * @returns {string}
   */
  toJSON() {
    return `__CHANNEL__:${this.id}`;
  }
}

/**
 * Converts a local file path to a URL handled by Gouri's custom protocol.
 *
 * @param {string} filePath
 * @param {string} [protocol='gouri']
 * @returns {string}
 */
export function convertFileSrc(filePath, protocol = 'gouri') {
  const normalized = String(filePath ?? '').replace(/\\/g, '/').replace(/^\/+/, '');
  const encodedPath = normalized
    .split('/')
    .filter((segment) => segment.length > 0)
    .map((segment) => encodeURIComponent(segment))
    .join('/');
  return `${protocol}://localhost/${encodedPath}`;
}

/**
 * Returns `true` when running inside the Gouri (or Tauri) webview runtime.
 *
 * @returns {boolean}
 */
export function isTauri() {
  const win = getWindow();
  return Boolean(win && (win.__GOURI_INTERNALS__ || win.__TAURI_INTERNALS__));
}
