export declare const TauriEvent: {
  readonly WINDOW_RESIZED: 'tauri://resize';
  readonly WINDOW_MOVED: 'tauri://move';
  readonly WINDOW_CLOSE_REQUESTED: 'tauri://close-requested';
  readonly WINDOW_DESTROYED: 'tauri://destroyed';
  readonly WINDOW_FOCUS: 'tauri://focus';
  readonly WINDOW_BLUR: 'tauri://blur';
  readonly WINDOW_SCALE_FACTOR_CHANGED: 'tauri://scale-change';
  readonly WINDOW_THEME_CHANGED: 'tauri://theme-changed';
  readonly WEBVIEW_CREATED: 'tauri://webview-created';
  readonly DRAG_ENTER: 'tauri://drag-enter';
  readonly DRAG_OVER: 'tauri://drag-over';
  readonly DRAG_DROP: 'tauri://drag-drop';
  readonly DRAG_LEAVE: 'tauri://drag-leave';
};

export type EventName = (typeof TauriEvent)[keyof typeof TauriEvent] | (string & {});

export interface Event<T = unknown> {
  event: EventName;
  id: number;
  payload: T;
}

export type EventCallback<T = unknown> = (event: Event<T>) => void;

export type UnlistenFn = () => void;

export type EventTarget =
  | string
  | { kind: 'Any' }
  | { kind: 'AnyLabel'; label: string }
  | { kind: 'App' }
  | { kind: 'Window'; label: string }
  | { kind: 'Webview'; label: string }
  | { kind: 'WebviewWindow'; label: string };

export interface Options {
  target?: EventTarget;
}

declare global {
  interface Window {
    __TAURI_EVENT_PLUGIN_INTERNALS__?: {
      unregisterListener: (event: string, eventId: number) => void;
    };
  }
}

export function listen<T = unknown>(
  event: EventName,
  handler: EventCallback<T>,
  options?: Options
): Promise<UnlistenFn>;

export function once<T = unknown>(
  event: EventName,
  handler: EventCallback<T>,
  options?: Options
): Promise<UnlistenFn>;

export function emit(event: EventName, payload?: unknown): Promise<void>;

export function emitTo(
  target: EventTarget | string,
  event: EventName,
  payload?: unknown
): Promise<void>;
