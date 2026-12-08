import { invoke } from './core.js';

function isWindowsHost() {
  const navPlatform = typeof navigator !== 'undefined' ? String(navigator.platform ?? '') : '';
  return /^win/i.test(navPlatform);
}

/**
 * Returns the platform-specific path segment separator.
 *
 * @returns {string}
 */
export function sep() {
  return isWindowsHost() ? '\\' : '/';
}

/**
 * Returns the platform-specific PATH delimiter.
 *
 * @returns {string}
 */
export function delimiter() {
  return isWindowsHost() ? ';' : ':';
}

async function tryPathDir(cmd, fallback) {
  try {
    return String(await invoke(cmd));
  } catch {
    return fallback;
  }
}

/**
 * Resolves a bundled resource path via `plugin:path|resolve_resource`.
 *
 * @param {string} resourcePath
 * @returns {Promise<string>}
 */
export async function resolveResource(resourcePath) {
  try {
    return String(await invoke('plugin:path|resolve_resource', { path: resourcePath }));
  } catch {
    return `./resources/${String(resourcePath ?? '').replace(/^\/+/, '')}`;
  }
}

export async function videoDir() {
  return tryPathDir('plugin:path|video_dir', '/tmp');
}

export async function homeDir() {
  return tryPathDir('plugin:path|home_dir', '/');
}

export async function tempDir() {
  return tryPathDir('plugin:path|temp_dir', '/tmp');
}

export async function appDataDir() {
  return tryPathDir('plugin:path|app_data_dir', '/tmp/app-data');
}

export async function appConfigDir() {
  return tryPathDir('plugin:path|app_config_dir', '/tmp/app-config');
}

export async function appCacheDir() {
  return tryPathDir('plugin:path|app_cache_dir', '/tmp/app-cache');
}

export async function appLocalDataDir() {
  return tryPathDir('plugin:path|app_local_data_dir', '/tmp/app-local-data');
}

export async function desktopDir() {
  return tryPathDir('plugin:path|desktop_dir', '/tmp');
}

export async function documentDir() {
  return tryPathDir('plugin:path|document_dir', '/tmp');
}

export async function downloadDir() {
  return tryPathDir('plugin:path|download_dir', '/tmp');
}

export async function runtimeDir() {
  return tryPathDir('plugin:path|runtime_dir', '/tmp');
}

function normalizePosix(rawPath) {
  const input = String(rawPath ?? '').replace(/\\/g, '/');
  if (input.length === 0) return '.';

  const isAbsolute = input.startsWith('/');
  const trailingSlash = input.length > 1 && input.endsWith('/');
  const parts = input.split('/');
  const resolved = [];

  for (const part of parts) {
    if (!part || part === '.') continue;
    if (part === '..') {
      if (resolved.length > 0 && resolved[resolved.length - 1] !== '..') {
        resolved.pop();
      } else if (!isAbsolute) {
        resolved.push('..');
      }
    } else {
      resolved.push(part);
    }
  }

  let out = (isAbsolute ? '/' : '') + resolved.join('/');
  if (out.length === 0) out = isAbsolute ? '/' : '.';
  if (trailingSlash && !out.endsWith('/')) out += '/';
  return out;
}

/**
 * Joins path segments together and normalizes the result.
 *
 * @param {...string} paths
 * @returns {Promise<string>}
 */
export async function join(...paths) {
  const nonEmpty = paths.filter((p) => typeof p === 'string' && p.length > 0);
  if (nonEmpty.length === 0) return '.';
  return normalizePosix(nonEmpty.join('/'));
}

/**
 * Normalizes the given path, resolving `..` and `.` segments.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function normalize(targetPath) {
  return normalizePosix(targetPath);
}

/**
 * Returns the parent directory of a path.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function dirname(targetPath) {
  const raw = String(targetPath ?? '').replace(/\\/g, '/');
  if (raw.length === 0) return '.';
  const trimmed = raw.length > 1 ? raw.replace(/\/+$/, '') : raw;
  const idx = trimmed.lastIndexOf('/');
  if (idx === -1) return '.';
  if (idx === 0) return '/';
  return trimmed.slice(0, idx);
}

/**
 * Returns the last portion of a path, optionally stripping a trailing extension.
 *
 * @param {string} targetPath
 * @param {string} [ext]
 * @returns {Promise<string>}
 */
export async function basename(targetPath, ext) {
  const raw = String(targetPath ?? '').replace(/\\/g, '/');
  if (raw.length === 0) return '';
  const trimmed = raw.length > 1 ? raw.replace(/\/+$/, '') : raw;
  if (trimmed === '/') return '';
  const idx = trimmed.lastIndexOf('/');
  const base = idx === -1 ? trimmed : trimmed.slice(idx + 1);
  if (ext && base.endsWith(ext)) {
    return base.slice(0, base.length - ext.length);
  }
  return base;
}

/**
 * Returns the extension of a path, including the leading `.`.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function extname(targetPath) {
  const base = await basename(targetPath);
  const dot = base.lastIndexOf('.');
  if (dot <= 0) return '';
  return base.slice(dot);
}
