export interface ShortcutEvent {
  id: number;
  shortcut: string;
  state: 'Pressed' | 'Released';
}

export type ShortcutHandler = (event: ShortcutEvent) => void;

export function register(shortcuts: string | string[], handler: ShortcutHandler): Promise<void>;
export function registerAll(shortcuts: string[], handler: ShortcutHandler): Promise<void>;
export function unregister(shortcuts: string | string[]): Promise<void>;
export function unregisterAll(): Promise<void>;
export function isRegistered(shortcut: string): Promise<boolean>;
