import { invoke } from './core.js';

/**
 * Represents an available application update returned by `check()`.
 */
export class Update {
  constructor(data = {}) {
    this.available = data.available !== undefined ? Boolean(data.available) : true;
    this.currentVersion = String(data.currentVersion ?? '0.0.0');
    this.version = String(data.version ?? '0.0.0');
    this.date = data.date;
    this.body = data.body;
    this.rawJson = data.rawJson ?? data;
    this._rid = data.rid;
  }

  async download(onEvent, options) {
    try {
      await invoke('plugin:updater|download', {
        rid: this._rid,
        ...(options ?? {}),
      });
      if (typeof onEvent === 'function') {
        onEvent({ event: 'Started', data: { contentLength: 0 } });
        onEvent({ event: 'Finished' });
      }
    } catch {
      // Graceful no-op when updater plugin isn't registered
    }
  }

  async install() {
    try {
      await invoke('plugin:updater|install', { rid: this._rid });
    } catch {
      // Graceful no-op when updater plugin isn't registered
    }
  }

  async downloadAndInstall(onEvent, options) {
    try {
      await invoke('plugin:updater|download_and_install', {
        rid: this._rid,
        ...(options ?? {}),
      });
      if (typeof onEvent === 'function') {
        onEvent({ event: 'Started', data: { contentLength: 0 } });
        onEvent({ event: 'Finished' });
      }
    } catch {
      // Graceful no-op when updater plugin isn't registered
    }
  }

  async close() {
    if (this._rid === undefined) return;
    try {
      await invoke('plugin:updater|close', { rid: this._rid });
    } catch {
      // Graceful no-op
    }
  }
}

/**
 * Checks for application updates via `plugin:updater|check`, returning `null`
 * gracefully when no update is available or the updater plugin is not registered.
 *
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<Update | null>}
 */
export async function check(options) {
  try {
    const result = await invoke('plugin:updater|check', options ?? {});
    if (!result || result.available === false) {
      return null;
    }
    return result instanceof Update ? result : new Update(result);
  } catch {
    return null;
  }
}
