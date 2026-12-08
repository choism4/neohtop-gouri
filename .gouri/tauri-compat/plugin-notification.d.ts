export type PermissionState = 'granted' | 'denied' | 'default';

export interface NotificationOptions {
  id?: number;
  title: string;
  body?: string;
  subtitle?: string;
  sound?: string;
  icon?: string;
}

export interface PluginListener {
  unregister(): Promise<void>;
}

export interface ActionPerformedEvent {
  actionId: string;
  inputValue?: string;
  notification?: NotificationOptions;
}

export function isPermissionGranted(): Promise<boolean>;
export function requestPermission(): Promise<PermissionState>;
export function sendNotification(options: string | NotificationOptions): Promise<void>;
export function onAction(cb: (event: ActionPerformedEvent) => void): Promise<PluginListener>;
