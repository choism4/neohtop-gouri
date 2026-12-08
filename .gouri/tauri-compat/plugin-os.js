import { getWindow, invoke } from './core.js';

function detectFromNavigator() {
  const nav = typeof navigator !== 'undefined' ? navigator : undefined;
  const ua = String(nav?.userAgent ?? '').toLowerCase();
  const plat = String(nav?.platform ?? '').toLowerCase();

  let osPlatform = 'linux';
  if (plat.includes('mac') || ua.includes('mac os') || ua.includes('macintosh')) {
    osPlatform = 'macos';
  } else if (plat.includes('win') || ua.includes('windows')) {
    osPlatform = 'windows';
  } else if (ua.includes('android')) {
    osPlatform = 'android';
  } else if (ua.includes('iphone') || ua.includes('ipad')) {
    osPlatform = 'ios';
  }

  const isWindows = osPlatform === 'windows';
  const osArch =
    ua.includes('arm64') || ua.includes('aarch64') || plat.includes('arm')
      ? 'aarch64'
      : 'x86_64';

  return {
    eol: isWindows ? '\r\n' : '\n',
    os_type: osPlatform,
    platform: osPlatform,
    family: isWindows ? 'windows' : 'unix',
    version: '',
    arch: osArch,
    exe_extension: isWindows ? 'exe' : '',
  };
}

function getOSInternals() {
  const win = getWindow();
  const injected = win?.__TAURI_OS_PLUGIN_INTERNALS__;
  if (injected && typeof injected === 'object') {
    return injected;
  }
  return detectFromNavigator();
}

export function eol() {
  return String(getOSInternals().eol ?? '\n');
}

export function platform() {
  return String(getOSInternals().platform ?? 'linux');
}

export function version() {
  return String(getOSInternals().version ?? '');
}

export function family() {
  return String(getOSInternals().family ?? 'unix');
}

export function type() {
  const info = getOSInternals();
  return String(info.os_type ?? info.platform ?? 'linux');
}

export function arch() {
  return String(getOSInternals().arch ?? 'x86_64');
}

export function exeExtension() {
  return String(getOSInternals().exe_extension ?? '');
}

export async function locale() {
  try {
    const res = await invoke('plugin:os|locale');
    return typeof res === 'string' && res.length > 0 ? res : null;
  } catch {
    const lang = typeof navigator !== 'undefined' ? navigator.language : null;
    return lang || null;
  }
}

export async function hostname() {
  try {
    const res = await invoke('plugin:os|hostname');
    return typeof res === 'string' && res.length > 0 ? res : null;
  } catch {
    return null;
  }
}
