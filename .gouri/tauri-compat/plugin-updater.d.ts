export interface CheckOptions {
  headers?: HeadersInit | Record<string, string>;
  timeout?: number;
  proxy?: string;
  target?: string;
  allowDowngrades?: boolean;
  [key: string]: unknown;
}

export type DownloadEvent =
  | {
      event: 'Started';
      data: {
        contentLength?: number;
      };
    }
  | {
      event: 'Progress';
      data: {
        chunkLength: number;
      };
    }
  | {
      event: 'Finished';
    };

export declare class Update {
  readonly available: boolean;
  readonly currentVersion: string;
  readonly version: string;
  readonly date?: string;
  readonly body?: string;
  readonly rawJson: Record<string, unknown>;
  constructor(data?: Record<string, unknown>);
  download(onEvent?: (event: DownloadEvent) => void, options?: CheckOptions): Promise<void>;
  install(): Promise<void>;
  downloadAndInstall(
    onEvent?: (event: DownloadEvent) => void,
    options?: CheckOptions
  ): Promise<void>;
  close(): Promise<void>;
}

export function check(options?: CheckOptions): Promise<Update | null>;
