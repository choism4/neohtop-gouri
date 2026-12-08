import type { UnlistenFn } from './event.js';

export function getCurrent(): Promise<string[] | null>;
export function onOpenUrl(handler: (urls: string[]) => void): Promise<UnlistenFn>;
export function register(protocol: string): Promise<void>;
export function isRegistered(protocol: string): Promise<boolean>;
