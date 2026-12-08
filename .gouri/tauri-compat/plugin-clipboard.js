import { invoke } from './core.js';

/**
 * Writes plain text to the system clipboard via Gouri's clipboard plugin.
 *
 * @param {string} text
 * @returns {Promise<void>}
 */
export async function writeText(text) {
  return invoke('plugin:clipboard|writeText', { text });
}

/**
 * Reads plain text from the system clipboard via Gouri's clipboard plugin.
 *
 * @returns {Promise<string>}
 */
export async function readText() {
  return invoke('plugin:clipboard|readText', {});
}
