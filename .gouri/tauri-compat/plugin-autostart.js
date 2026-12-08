import { invoke } from './core.js';

/**
 * Enables automatic launch on user login.
 *
 * @returns {Promise<void>}
 */
export async function enable() {
  await invoke('plugin:autostart|enable');
}

/**
 * Disables automatic launch on user login.
 *
 * @returns {Promise<void>}
 */
export async function disable() {
  await invoke('plugin:autostart|disable');
}

/**
 * Reports whether automatic launch on user login is enabled.
 *
 * @returns {Promise<boolean>}
 */
export async function isEnabled() {
  return Boolean(await invoke('plugin:autostart|is_enabled'));
}
