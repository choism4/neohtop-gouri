import { invoke } from './core.js';
import { listen } from './event.js';

/**
 * Returns the deep-link URLs that launched or were most recently delivered to the app.
 *
 * @returns {Promise<string[] | null>}
 */
export async function getCurrent() {
  const res = await invoke('plugin:deep-link|get_current');
  if (res === null || res === undefined) {
    return null;
  }
  return Array.isArray(res) ? res : [String(res)];
}

/**
 * Registers a listener for incoming deep-link URLs (`deep-link://new-url`).
 *
 * @param {(urls: string[]) => void} handler
 * @returns {Promise<() => void>}
 */
export async function onOpenUrl(handler) {
  if (typeof handler !== 'function') {
    throw new TypeError('onOpenUrl: handler must be a function');
  }
  return listen('deep-link://new-url', (ev) => {
    const payload = ev?.payload;
    if (Array.isArray(payload)) {
      handler(payload);
    } else if (typeof payload === 'string' && payload.length > 0) {
      handler([payload]);
    }
  });
}

/**
 * Registers the application as the OS handler for the given custom URL scheme.
 *
 * @param {string} protocol
 * @returns {Promise<void>}
 */
export async function register(protocol) {
  await invoke('plugin:deep-link|register', { protocol });
}

/**
 * Checks whether the application is registered as the OS handler for the given URL scheme.
 *
 * @param {string} protocol
 * @returns {Promise<boolean>}
 */
export async function isRegistered(protocol) {
  return Boolean(await invoke('plugin:deep-link|is_registered', { protocol }));
}
