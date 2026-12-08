import type { UnlistenFn } from './event.js';

export declare enum LogLevel {
  Trace = 1,
  Debug = 2,
  Info = 3,
  Warn = 4,
  Error = 5,
}

export interface LogOptions {
  file?: string;
  line?: number;
  keyValues?: Record<string, string | undefined>;
}

export interface RecordPayload {
  level: LogLevel;
  message: string;
}

export type LoggerFn = (fn: RecordPayload) => void;

export function trace(message: string, options?: LogOptions): Promise<void>;
export function debug(message: string, options?: LogOptions): Promise<void>;
export function info(message: string, options?: LogOptions): Promise<void>;
export function warn(message: string, options?: LogOptions): Promise<void>;
export function error(message: string, options?: LogOptions): Promise<void>;
export function attachLogger(fn: LoggerFn): Promise<UnlistenFn>;
export function attachConsole(): Promise<UnlistenFn>;
