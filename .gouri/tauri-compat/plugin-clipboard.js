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

/**
 * Writes HTML (with optional plain-text fallback) to the system clipboard.
 *
 * @param {string} html
 * @param {string} [altText]
 * @returns {Promise<void>}
 */
export async function writeHtml(html, altText) {
  return invoke('plugin:clipboard|writeHtml', { html, altText: altText ?? '' });
}
