import { invoke } from './core.js';
import { listen } from './event.js';

const handlersByShortcut = new Map();
let globalUnlisten = null;

async function ensureShortcutListener() {
  if (globalUnlisten !== null) {
    return;
  }
  try {
    globalUnlisten = await listen('tauri://global-shortcut', (ev) => {
      const payload = ev?.payload;
      if (!payload || typeof payload.shortcut !== 'string') {
        return;
      }
      const key = payload.shortcut.toLowerCase();
      const handler = handlersByShortcut.get(key);
      if (typeof handler === 'function') {
        handler(payload);
      }
    });
  } catch {
    // Event bridge may be absent in minimal test environments.
  }
}

function cleanupListenerIfEmpty() {
  if (handlersByShortcut.size === 0 && typeof globalUnlisten === 'function') {
    globalUnlisten();
    globalUnlisten = null;
  }
}

/**
 * Registers a global shortcut (or list of shortcuts) and attaches a handler.
 *
 * @param {string | string[]} shortcuts
 * @param {(event: { id: number; shortcut: string; state: 'Pressed' | 'Released' }) => void} handler
 * @returns {Promise<void>}
 */
export async function register(shortcuts, handler) {
  if (Array.isArray(shortcuts)) {
    return registerAll(shortcuts, handler);
  }
  if (typeof handler === 'function') {
    handlersByShortcut.set(String(shortcuts).toLowerCase(), handler);
    await ensureShortcutListener();
  }
  await invoke('plugin:global-shortcut|register', { shortcut: shortcuts });
}

/**
 * Registers multiple global shortcuts sharing a single handler.
 *
 * @param {string[]} shortcuts
 * @param {(event: { id: number; shortcut: string; state: 'Pressed' | 'Released' }) => void} handler
 * @returns {Promise<void>}
 */
export async function registerAll(shortcuts, handler) {
  const list = Array.isArray(shortcuts) ? shortcuts : [shortcuts];
  if (typeof handler === 'function') {
    for (const sc of list) {
      handlersByShortcut.set(String(sc).toLowerCase(), handler);
    }
    await ensureShortcutListener();
  }
  await invoke('plugin:global-shortcut|register_all', { shortcuts: list });
}

/**
 * Unregisters one or more previously registered global shortcuts.
 *
 * @param {string | string[]} shortcuts
 * @returns {Promise<void>}
 */
export async function unregister(shortcuts) {
  if (Array.isArray(shortcuts)) {
    for (const sc of shortcuts) {
      handlersByShortcut.delete(String(sc).toLowerCase());
    }
    cleanupListenerIfEmpty();
    await invoke('plugin:global-shortcut|unregister', { shortcuts });
    return;
  }
  handlersByShortcut.delete(String(shortcuts).toLowerCase());
  cleanupListenerIfEmpty();
  await invoke('plugin:global-shortcut|unregister', { shortcut: shortcuts });
}

/**
 * Unregisters all registered global shortcuts.
 *
 * @returns {Promise<void>}
 */
export async function unregisterAll() {
  handlersByShortcut.clear();
  cleanupListenerIfEmpty();
  await invoke('plugin:global-shortcut|unregister_all');
}

/**
 * Checks whether the given shortcut is currently registered.
 *
 * @param {string} shortcut
 * @returns {Promise<boolean>}
 */
export async function isRegistered(shortcut) {
  return Boolean(await invoke('plugin:global-shortcut|is_registered', { shortcut }));
}
