import { invoke } from './core.js';

/**
 * Opens an external URL (e.g. `https://`, `http://`, `mailto:`) via `plugin:opener|open_url`.
 *
 * @param {string | URL} url
 * @param {string} [openWith]
 * @returns {Promise<void>}
 */
export async function openUrl(url, openWith) {
  const normalizedUrl = url instanceof URL ? url.toString() : String(url ?? '');
  const args = { url: normalizedUrl };
  if (openWith !== undefined && openWith !== null && String(openWith) !== '') {
    args.openWith = String(openWith);
  }
  await invoke('plugin:opener|open_url', args);
}

/**
 * Opens a local file or directory path via `plugin:opener|open_path`.
 *
 * @param {string} path
 * @param {string} [openWith]
 * @returns {Promise<void>}
 */
export async function openPath(path, openWith) {
  const args = { path: String(path ?? '') };
  if (openWith !== undefined && openWith !== null && String(openWith) !== '') {
    args.openWith = String(openWith);
  }
  await invoke('plugin:opener|open_path', args);
}

/**
 * Reveals a file or directory (or multiple paths) in the OS file manager via `plugin:opener|reveal_item_in_dir`.
 *
 * @param {string | string[]} path
 * @returns {Promise<void>}
 */
export async function revealItemInDir(path) {
  if (Array.isArray(path)) {
    await invoke('plugin:opener|reveal_item_in_dir', { paths: path.map((p) => String(p ?? '')) });
    return;
  }
  await invoke('plugin:opener|reveal_item_in_dir', { path: String(path ?? '') });
}
