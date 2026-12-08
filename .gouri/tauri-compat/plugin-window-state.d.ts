export declare const StateFlags: Readonly<{
  SIZE: 1;
  POSITION: 2;
  MAXIMIZED: 4;
  VISIBLE: 8;
  DECORATED: 16;
  FULLSCREEN: 32;
  ALL: 63;
}>;

export function saveWindowState(flags?: number): Promise<void>;
export function restoreState(label: string, flags?: number): Promise<void>;
export function restoreStateCurrent(flags?: number): Promise<void>;
export function filename(): Promise<string>;
