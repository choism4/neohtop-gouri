import type { EventCallback, EventName, EventTarget, UnlistenFn } from './event.js';
import {
  PhysicalPosition,
  PhysicalSize,
  type PositionInput,
  type SizeInput,
  type Window,
} from './window.js';

export { PhysicalPosition };

export type DragDropEvent =
  | {
      type: 'enter';
      paths: string[];
      position: PhysicalPosition;
    }
  | {
      type: 'over';
      position: PhysicalPosition;
    }
  | {
      type: 'drop';
      paths: string[];
      position: PhysicalPosition;
    }
  | {
      type: 'leave';
    };

export interface WebviewOptions {
  url?: string;
  x?: number;
  y?: number;
  width?: number;
  height?: number;
  [key: string]: unknown;
}

export declare class Webview {
  readonly label: string;
  readonly window: Window;
  constructor(window: Window, label: string, options?: WebviewOptions);
  static getByLabel(label: string): Promise<Webview | null>;
  static getCurrent(): Webview;
  static getAll(): Promise<Webview[]>;
  listen<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  once<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  emit(event: EventName, payload?: unknown): Promise<void>;
  emitTo(target: EventTarget | string, event: EventName, payload?: unknown): Promise<void>;
  onDragDropEvent(handler: EventCallback<DragDropEvent>): Promise<UnlistenFn>;
  position(): Promise<PhysicalPosition>;
  size(): Promise<PhysicalSize>;
  setPosition(position: PositionInput): Promise<void>;
  setSize(size: SizeInput): Promise<void>;
  close(): Promise<void>;
  clearAllBrowsingData(): Promise<void>;
  setZoom(scaleFactor: number): Promise<void>;
}

export function getCurrentWebview(): Webview;
export function getAllWebviews(): Promise<Webview[]>;
