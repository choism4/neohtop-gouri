import { Window, type WindowOptions } from './window.js';

export declare class WebviewWindow extends Window {
  constructor(label: string, options?: WindowOptions);
  static getByLabel(label: string): Promise<WebviewWindow | null>;
  static getCurrent(): WebviewWindow;
  static getAll(): Promise<WebviewWindow[]>;
}

export function getCurrentWebviewWindow(): WebviewWindow;
export function getAllWebviewWindows(): Promise<WebviewWindow[]>;
