import { getWindow, invoke } from './core.js';

/**
 * Relaunches the current application via `plugin:process|relaunch`.
 *
 * @returns {Promise<void>}
 */
export async function relaunch() {
  try {
    await invoke('plugin:process|relaunch', {});
  } catch (err) {
    const win = getWindow();
    if (win?.location && typeof win.location.reload === 'function') {
      win.location.reload();
      return;
    }
    throw err;
  }
}

/**
 * Exits the current application with an optional status code via `plugin:process|exit`.
 *
 * @param {number} [code=0]
 * @returns {Promise<void>}
 */
export async function exit(code = 0) {
  await invoke('plugin:process|exit', { code: code ?? 0 });
}
