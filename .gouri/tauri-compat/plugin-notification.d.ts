export type PermissionState = 'granted' | 'denied' | 'default';

export interface NotificationOptions {
  id?: number;
  title: string;
  body?: string;
  subtitle?: string;
  sound?: string;
  icon?: string;
}

export function isPermissionGranted(): Promise<boolean>;
export function requestPermission(): Promise<PermissionState>;
export function sendNotification(options: string | NotificationOptions): Promise<void>;
