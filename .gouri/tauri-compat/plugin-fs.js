import { invoke } from './core.js';

export const BaseDirectory = Object.freeze({
  Audio: 1,
  Cache: 2,
  Config: 3,
  Data: 4,
  LocalData: 5,
  Document: 6,
  Download: 7,
  Picture: 8,
  Public: 9,
  Video: 10,
  Resource: 11,
  Temp: 12,
  AppConfig: 13,
  AppData: 14,
  AppLocalData: 15,
  AppCache: 16,
  AppLog: 17,
  Desktop: 18,
  Executable: 19,
  Font: 20,
  Home: 21,
  Runtime: 22,
  Template: 23,
});

/**
 * Reads a UTF-8 text file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<string>}
 */
export async function readTextFile(path, options) {
  return invoke('plugin:fs|readTextFile', { path, ...(options ?? {}) });
}

/**
 * Writes UTF-8 text to a file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {string} contents
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function writeTextFile(path, contents, options) {
  return invoke('plugin:fs|writeTextFile', { path, contents, ...(options ?? {}) });
}

/**
 * Checks whether a path exists via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<boolean>}
 */
export async function exists(path, options) {
  return invoke('plugin:fs|exists', { path, ...(options ?? {}) });
}

/**
 * Creates a directory via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function mkdir(path, options) {
  return invoke('plugin:fs|mkdir', { path, ...(options ?? {}) });
}

/**
 * Removes a file or directory via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function remove(path, options) {
  return invoke('plugin:fs|remove', { path, ...(options ?? {}) });
}

/**
 * Lists directory entries via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<Array<{ name: string, isDirectory: boolean, isFile: boolean, isSymlink: boolean }>>}
 */
export async function readDir(path, options) {
  return invoke('plugin:fs|readDir', { path, ...(options ?? {}) });
}

/**
 * Copies a file from `fromPath` to `toPath` via Gouri's filesystem plugin.
 *
 * @param {string} fromPath
 * @param {string} toPath
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function copyFile(fromPath, toPath, options) {
  return invoke('plugin:fs|copyFile', { fromPath, toPath, ...(options ?? {}) });
}
