import { invoke } from './core.js';

/**
 * Checks whether notification permission is granted.
 *
 * @returns {Promise<boolean>}
 */
export async function isPermissionGranted() {
  try {
    return Boolean(await invoke('plugin:notification|is_permission_granted'));
  } catch {
    return false;
  }
}

/**
 * Requests notification permission from the operating system.
 *
 * @returns {Promise<'granted' | 'denied' | 'default'>}
 */
export async function requestPermission() {
  try {
    const state = await invoke('plugin:notification|request_permission');
    if (state === 'granted' || state === 'denied' || state === 'default') {
      return state;
    }
    return 'default';
  } catch {
    return 'denied';
  }
}

/**
 * Sends a desktop notification.
 *
 * @param {string | { title: string; body?: string; subtitle?: string; sound?: string; icon?: string; id?: number }} options
 * @returns {Promise<void>}
 */
export async function sendNotification(options) {
  const payload = typeof options === 'string' ? { title: options } : { ...(options ?? {}) };
  await invoke('plugin:notification|notify', payload);
}
