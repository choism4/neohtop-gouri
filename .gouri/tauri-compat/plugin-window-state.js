import { invoke } from './core.js';

/**
 * Bitmask flags controlling which window properties are persisted and restored.
 */
export const StateFlags = Object.freeze({
  SIZE: 1 << 0,
  POSITION: 1 << 1,
  MAXIMIZED: 1 << 2,
  VISIBLE: 1 << 3,
  DECORATED: 1 << 4,
  FULLSCREEN: 1 << 5,
  ALL: (1 << 0) | (1 << 1) | (1 << 2) | (1 << 3) | (1 << 4) | (1 << 5),
});

/**
 * Saves the state of all open windows to disk.
 *
 * @param {number} [flags=StateFlags.ALL]
 * @returns {Promise<void>}
 */
export async function saveWindowState(flags = StateFlags.ALL) {
  await invoke('plugin:window-state|save_window_state', { flags });
}

/**
 * Restores persisted state for the window identified by `label`.
 *
 * @param {string} label
 * @param {number} [flags=StateFlags.ALL]
 * @returns {Promise<void>}
 */
export async function restoreState(label, flags = StateFlags.ALL) {
  await invoke('plugin:window-state|restore_state', { label, flags });
}

/**
 * Restores persisted state for the current window.
 *
 * @param {number} [flags=StateFlags.ALL]
 * @returns {Promise<void>}
 */
export async function restoreStateCurrent(flags = StateFlags.ALL) {
  await invoke('plugin:window-state|restore_state_current', { flags });
}

/**
 * Returns the configured window-state filename (defaults to `.window-state.json`).
 *
 * @returns {Promise<string>}
 */
export async function filename() {
  return invoke('plugin:window-state|filename');
}
