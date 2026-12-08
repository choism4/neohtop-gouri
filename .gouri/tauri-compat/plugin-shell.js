import { invoke } from './core.js';

/**
 * Opens a URL or file path with the system default handler (or `openWith`).
 *
 * @param {string} path
 * @param {string} [openWith]
 * @returns {Promise<void>}
 */
export async function open(path, openWith) {
  const args = openWith !== undefined ? { path, openWith } : { path };
  await invoke('plugin:shell|open', args);
}

/**
 * Minimal `@tauri-apps/plugin-shell` `Child` stub.
 */
export class Child {
  /**
   * @param {number} pid
   */
  constructor(pid = 0) {
    this.pid = pid;
  }

  async write(data) {
    await invoke('plugin:shell|stdin_write', { pid: this.pid, data });
  }

  async kill() {
    await invoke('plugin:shell|kill', { pid: this.pid });
  }
}

/**
 * Minimal `@tauri-apps/plugin-shell` `Command` stub.
 */
export class Command {
  /**
   * @param {string} program
   * @param {string | string[]} [args]
   * @param {Record<string, unknown>} [options]
   */
  constructor(program, args = [], options = {}) {
    this.program = program;
    this.args = Array.isArray(args) ? args : args !== undefined ? [args] : [];
    this.options = options ?? {};
  }

  static create(program, args = [], options = {}) {
    return new Command(program, args, options);
  }

  async execute() {
    return invoke('plugin:shell|execute', {
      program: this.program,
      args: this.args,
      options: this.options,
    });
  }

  async spawn() {
    const pid = await invoke('plugin:shell|spawn', {
      program: this.program,
      args: this.args,
      options: this.options,
    });
    return new Child(typeof pid === 'number' ? pid : 0);
  }
}
