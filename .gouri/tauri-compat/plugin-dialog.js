import { getWindow, invoke } from './core.js';

function normalizeMessageArgs(messageText, options) {
  const extra = typeof options === 'string' ? { title: options } : (options ?? {});
  return { message: messageText, ...extra };
}

/**
 * Opens a file/directory selection dialog via Gouri's dialog plugin.
 *
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<string | string[] | null>}
 */
export async function open(options) {
  return invoke('plugin:dialog|open', options ?? {});
}

/**
 * Opens a save-file dialog via Gouri's dialog plugin.
 *
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<string | null>}
 */
export async function save(options) {
  return invoke('plugin:dialog|save', options ?? {});
}

/**
 * Displays a question dialog with Yes/No buttons via Gouri's dialog plugin.
 *
 * @param {string} messageText
 * @param {string | Record<string, unknown>} [options]
 * @returns {Promise<boolean>}
 */
export async function ask(messageText, options) {
  try {
    return Boolean(await invoke('plugin:dialog|ask', normalizeMessageArgs(messageText, options)));
  } catch (err) {
    const win = getWindow();
    if (win && typeof win.confirm === 'function') {
      return Boolean(win.confirm(String(messageText ?? '')));
    }
    throw err;
  }
}

/**
 * Displays a message dialog via Gouri's dialog plugin.
 *
 * @param {string} messageText
 * @param {string | Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function message(messageText, options) {
  try {
    const res = await invoke('plugin:dialog|message', normalizeMessageArgs(messageText, options));
    return typeof res === 'string' ? res : 'Ok';
  } catch (err) {
    const win = getWindow();
    if (win && typeof win.alert === 'function') {
      win.alert(String(messageText ?? ''));
      return 'Ok';
    }
    throw err;
  }
}

/**
 * Displays a confirmation dialog with Ok/Cancel buttons via Gouri's dialog plugin.
 *
 * @param {string} messageText
 * @param {string | Record<string, unknown>} [options]
 * @returns {Promise<boolean>}
 */
export async function confirm(messageText, options) {
  try {
    return Boolean(await invoke('plugin:dialog|confirm', normalizeMessageArgs(messageText, options)));
  } catch (err) {
    const win = getWindow();
    if (win && typeof win.confirm === 'function') {
      return Boolean(win.confirm(String(messageText ?? '')));
    }
    throw err;
  }
}
