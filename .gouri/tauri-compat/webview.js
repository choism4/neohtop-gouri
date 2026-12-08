import { invoke } from './core.js';
import { PhysicalPosition, PhysicalSize, Window, getAllWindows, getCurrentWindow } from './window.js';

export { PhysicalPosition };

const webviewRegistry = new Map();

export class Webview {
  constructor(windowRef, label, _options = {}) {
    this.window = windowRef ?? getCurrentWindow();
    this.label = label || this.window.label || 'main';
    webviewRegistry.set(this.label, this);
  }

  static getCurrent() {
    const win = getCurrentWindow();
    return webviewRegistry.get(win.label) ?? new Webview(win, win.label);
  }

  static async getByLabel(label) {
    if (webviewRegistry.has(label)) {
      return webviewRegistry.get(label);
    }
    const win = await Window.getByLabel(label);
    if (!win) return null;
    return new Webview(win, win.label);
  }

  static async getAll() {
    const wins = await getAllWindows();
    return wins.map((w) => webviewRegistry.get(w.label) ?? new Webview(w, w.label));
  }

  async listen(event, handler) {
    return this.window.listen(event, handler);
  }

  async once(event, handler) {
    return this.window.once(event, handler);
  }

  async emit(event, payload) {
    return this.window.emit(event, payload);
  }

  async emitTo(target, event, payload) {
    return this.window.emitTo(target, event, payload);
  }

  async onDragDropEvent(handler) {
    return this.window.onDragDropEvent(handler);
  }

  async position() {
    return this.window.innerPosition();
  }

  async size() {
    return this.window.innerSize();
  }

  async setPosition(position) {
    return this.window.setPosition(position);
  }

  async setSize(size) {
    return this.window.setSize(size);
  }

  async close() {
    webviewRegistry.delete(this.label);
    return this.window.close();
  }

  async clearAllBrowsingData() {
    try {
      await invoke('plugin:webview|clear_all_browsing_data', { label: this.label });
    } catch {
      // No-op fallback
    }
  }

  async setZoom(scaleFactor) {
    await invoke('plugin:webview|set_webview_zoom', {
      label: this.label,
      value: Number(scaleFactor),
      scaleFactor: Number(scaleFactor),
    });
  }
}

export function getCurrentWebview() {
  return Webview.getCurrent();
}

export async function getAllWebviews() {
  return Webview.getAll();
}
