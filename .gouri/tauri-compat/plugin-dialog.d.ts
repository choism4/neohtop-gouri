export interface DialogFilter {
  name: string;
  extensions: string[];
}

export interface OpenDialogOptions {
  title?: string;
  filters?: DialogFilter[];
  defaultPath?: string;
  multiple?: boolean;
  directory?: boolean;
  recursive?: boolean;
  canCreateDirectories?: boolean;
}

export interface SaveDialogOptions {
  title?: string;
  filters?: DialogFilter[];
  defaultPath?: string;
  canCreateDirectories?: boolean;
}

export interface MessageDialogOptions {
  title?: string;
  kind?: 'info' | 'warning' | 'error';
  okLabel?: string;
  cancelLabel?: string;
  buttons?: unknown;
}

export interface ConfirmDialogOptions extends MessageDialogOptions {}

export function open<T extends OpenDialogOptions>(
  options?: T
): Promise<T['multiple'] extends true ? string[] | null : string | null>;
export function open(options?: OpenDialogOptions): Promise<string | string[] | null>;

export function save(options?: SaveDialogOptions): Promise<string | null>;

export function ask(
  message: string,
  options?: string | MessageDialogOptions
): Promise<boolean>;

export type MessageDialogResult = 'Yes' | 'No' | 'Ok' | 'Cancel' | (string & {});

export function message(
  message: string,
  options?: string | MessageDialogOptions
): Promise<MessageDialogResult>;

export function confirm(
  message: string,
  options?: string | ConfirmDialogOptions
): Promise<boolean>;
