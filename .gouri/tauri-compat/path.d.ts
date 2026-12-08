export function sep(): string;
export function delimiter(): string;

export function resolveResource(resourcePath: string): Promise<string>;
export function videoDir(): Promise<string>;
export function homeDir(): Promise<string>;
export function tempDir(): Promise<string>;
export function appDataDir(): Promise<string>;
export function appConfigDir(): Promise<string>;
export function appCacheDir(): Promise<string>;
export function appLocalDataDir(): Promise<string>;
export function desktopDir(): Promise<string>;
export function documentDir(): Promise<string>;
export function downloadDir(): Promise<string>;
export function runtimeDir(): Promise<string>;

export function join(...paths: string[]): Promise<string>;
export function dirname(path: string): Promise<string>;
export function basename(path: string, ext?: string): Promise<string>;
export function extname(path: string): Promise<string>;
export function normalize(path: string): Promise<string>;
