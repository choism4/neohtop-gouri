import type { Event, EventCallback, EventName, EventTarget, UnlistenFn } from './event.js';
import type { DragDropEvent } from './webview.js';

export type Theme = 'light' | 'dark';

export interface WindowOptions {
  title?: string;
  width?: number;
  height?: number;
  minWidth?: number;
  minHeight?: number;
  x?: number;
  y?: number;
  center?: boolean;
  resizable?: boolean;
  fullscreen?: boolean;
  focus?: boolean;
  transparent?: boolean;
  decorations?: boolean;
  alwaysOnTop?: boolean;
  visible?: boolean;
  theme?: Theme;
  titleBarStyle?: string;
  hiddenTitle?: boolean;
  url?: string;
  [key: string]: unknown;
}

declare global {
  interface Window {
    __GOURI_WINDOW_LABEL__?: string;
  }
}

export interface ScaleFactorChanged {
  scaleFactor: number;
  size: PhysicalSize;
}

export interface CloseRequestedEvent extends Event<unknown> {
  preventDefault(): void;
  isPreventDefault(): boolean;
}

export declare class LogicalPosition {
  readonly type: 'Logical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  toPhysical(scaleFactor: number): PhysicalPosition;
}

export declare class PhysicalPosition {
  readonly type: 'Physical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  toLogical(scaleFactor: number): LogicalPosition;
}

export declare class LogicalSize {
  readonly type: 'Logical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  toPhysical(scaleFactor: number): PhysicalSize;
}

export declare class PhysicalSize {
  readonly type: 'Physical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  toLogical(scaleFactor: number): LogicalSize;
}

export type PositionInput = PhysicalPosition | LogicalPosition | { x: number; y: number };
export type SizeInput = PhysicalSize | LogicalSize | { width: number; height: number };

export declare class Window {
  readonly label: string;
  constructor(label: string, options?: WindowOptions);
  static getByLabel(label: string): Promise<Window | null>;
  static getCurrent(): Window;
  static getAll(): Promise<Window[]>;
  listen<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  once<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  emit(event: EventName, payload?: unknown): Promise<void>;
  emitTo(target: EventTarget | string, event: EventName, payload?: unknown): Promise<void>;
  title(): Promise<string>;
  setTitle(title: string): Promise<void>;
  show(): Promise<void>;
  hide(): Promise<void>;
  close(): Promise<void>;
  destroy(): Promise<void>;
  minimize(): Promise<void>;
  unminimize(): Promise<void>;
  maximize(): Promise<void>;
  unmaximize(): Promise<void>;
  toggleMaximize(): Promise<void>;
  isVisible(): Promise<boolean>;
  isMinimized(): Promise<boolean>;
  isMaximized(): Promise<boolean>;
  isFullscreen(): Promise<boolean>;
  isFocused(): Promise<boolean>;
  setFullscreen(fullscreen: boolean): Promise<void>;
  setFocus(): Promise<void>;
  setSize(size: SizeInput): Promise<void>;
  setMinSize(size: SizeInput | null | undefined): Promise<void>;
  setPosition(position: PositionInput): Promise<void>;
  center(): Promise<void>;
  outerPosition(): Promise<PhysicalPosition>;
  innerPosition(): Promise<PhysicalPosition>;
  outerSize(): Promise<PhysicalSize>;
  innerSize(): Promise<PhysicalSize>;
  scaleFactor(): Promise<number>;
  setTheme(theme?: Theme | null): Promise<void>;
  setResizable(resizable: boolean): Promise<void>;
  setAlwaysOnTop(alwaysOnTop: boolean): Promise<void>;
  setDecorations(decorations: boolean): Promise<void>;
  startDragging(): Promise<void>;
  onMoved(handler: EventCallback<PhysicalPosition>): Promise<UnlistenFn>;
  onResized(handler: EventCallback<PhysicalSize>): Promise<UnlistenFn>;
  onCloseRequested(handler: (event: CloseRequestedEvent) => void | Promise<void>): Promise<UnlistenFn>;
  onFocusChanged(handler: EventCallback<boolean>): Promise<UnlistenFn>;
  onScaleChanged(handler: EventCallback<ScaleFactorChanged>): Promise<UnlistenFn>;
  onDragDropEvent(handler: EventCallback<DragDropEvent>): Promise<UnlistenFn>;
}

export function getCurrentWindow(): Window;
export function getAllWindows(): Promise<Window[]>;
export function cursorPosition(): Promise<PhysicalPosition>;
