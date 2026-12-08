import { getWindow, invoke } from './core.js';

const GOURI_COMPAT_TAURI_VERSION = '2.0.0-gouri';

/**
 * Gets the application version via `plugin:app|version`.
 *
 * @returns {Promise<string>}
 */
export async function getVersion() {
  try {
    return String(await invoke('plugin:app|version'));
  } catch {
    const win = getWindow();
    if (win?.__GOURI_INTERNALS__?.appVersion) {
      return String(win.__GOURI_INTERNALS__.appVersion);
    }
    return '0.1.0';
  }
}

/**
 * Gets the application name via `plugin:app|name`.
 *
 * @returns {Promise<string>}
 */
export async function getName() {
  try {
    return String(await invoke('plugin:app|name'));
  } catch {
    const win = getWindow();
    if (win?.__GOURI_INTERNALS__?.appName) {
      return String(win.__GOURI_INTERNALS__.appName);
    }
    if (typeof document !== 'undefined' && document.title) {
      return document.title;
    }
    return 'Gouri';
  }
}

/**
 * Returns the compatible Tauri API version provided by `@gouri-apps/tauri-compat`.
 *
 * @returns {Promise<string>}
 */
export async function getTauriVersion() {
  return GOURI_COMPAT_TAURI_VERSION;
}
