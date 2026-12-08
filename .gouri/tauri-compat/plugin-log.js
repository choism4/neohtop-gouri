import { invoke } from './core.js';
import { listen } from './event.js';

export const LogLevel = Object.freeze({
  Trace: 1,
  Debug: 2,
  Info: 3,
  Warn: 4,
  Error: 5,
});

async function log(level, message, options = {}) {
  const payload = {
    level,
    message: String(message ?? ''),
  };
  if (options && typeof options === 'object') {
    if (options.file !== undefined) payload.file = String(options.file);
    if (options.line !== undefined) payload.line = Number(options.line);
    if (options.keyValues !== undefined) payload.keyValues = options.keyValues;
  }
  await invoke('plugin:log|log', payload);
}

export function trace(message, options) {
  return log(LogLevel.Trace, message, options);
}

export function debug(message, options) {
  return log(LogLevel.Debug, message, options);
}

export function info(message, options) {
  return log(LogLevel.Info, message, options);
}

export function warn(message, options) {
  return log(LogLevel.Warn, message, options);
}

export function error(message, options) {
  return log(LogLevel.Error, message, options);
}

export async function attachLogger(fn) {
  return listen('log://log', (event) => {
    const p = event?.payload;
    if (p && typeof fn === 'function') {
      fn({ level: p.level, message: p.message });
    }
  });
}

export async function attachConsole() {
  return attachLogger(({ level, message }) => {
    switch (level) {
      case LogLevel.Trace:
      case LogLevel.Debug:
        console.debug(message);
        break;
      case LogLevel.Info:
        console.info(message);
        break;
      case LogLevel.Warn:
        console.warn(message);
        break;
      case LogLevel.Error:
        console.error(message);
        break;
      default:
        console.log(message);
        break;
    }
  });
}
