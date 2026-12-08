import { invoke } from './core.js';

/**
 * `@tauri-apps/plugin-sql` compatible database handle backed by Gouri's
 * Zero-Cgo `database/sql` plugin (`plugin:sql|*`).
 */
export class Database {
  /**
   * @param {string} path
   */
  constructor(path) {
    /** @type {string} */
    this.path = String(path ?? '');
  }

  /**
   * Loads (opens or reuses) a database connection pool on the Go backend.
   *
   * @param {string} path
   * @returns {Promise<Database>}
   */
  static async load(path) {
    const alias = await invoke('plugin:sql|load', { db: path });
    return new Database(typeof alias === 'string' && alias.length > 0 ? alias : path);
  }

  /**
   * Returns a synchronous handle for an already-loaded database connection string.
   *
   * @param {string} path
   * @returns {Database}
   */
  static get(path) {
    return new Database(path);
  }

  /**
   * Executes a DDL/DML SQL statement with optional bound values.
   *
   * @param {string} query
   * @param {unknown[]} [bindValues]
   * @returns {Promise<{ rowsAffected: number, lastInsertId: number }>}
   */
  async execute(query, bindValues = []) {
    const res = await invoke('plugin:sql|execute', {
      db: this.path,
      query,
      values: Array.isArray(bindValues) ? bindValues : [],
    });
    if (Array.isArray(res)) {
      return {
        rowsAffected: Number(res[0] ?? 0),
        lastInsertId: Number(res[1] ?? 0),
      };
    }
    return {
      rowsAffected: Number(res?.rowsAffected ?? 0),
      lastInsertId: Number(res?.lastInsertId ?? 0),
    };
  }

  /**
   * Executes a SELECT query and returns matching rows as an array of objects.
   *
   * @template [T=Record<string, unknown>[]]
   * @param {string} query
   * @param {unknown[]} [bindValues]
   * @returns {Promise<T>}
   */
  async select(query, bindValues = []) {
    const rows = await invoke('plugin:sql|select', {
      db: this.path,
      query,
      values: Array.isArray(bindValues) ? bindValues : [],
    });
    return /** @type {T} */ (Array.isArray(rows) ? rows : []);
  }

  /**
   * Closes this database pool (or a specific db alias / all pools if empty string).
   *
   * @param {string} [db]
   * @returns {Promise<boolean>}
   */
  async close(db) {
    const target = db === undefined ? this.path : db;
    return Boolean(await invoke('plugin:sql|close', { db: target }));
  }
}

export default Database;
