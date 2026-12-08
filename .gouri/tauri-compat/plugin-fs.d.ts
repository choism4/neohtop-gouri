export declare const BaseDirectory: {
  readonly Audio: 1;
  readonly Cache: 2;
  readonly Config: 3;
  readonly Data: 4;
  readonly LocalData: 5;
  readonly Document: 6;
  readonly Download: 7;
  readonly Picture: 8;
  readonly Public: 9;
  readonly Video: 10;
  readonly Resource: 11;
  readonly Temp: 12;
  readonly AppConfig: 13;
  readonly AppData: 14;
  readonly AppLocalData: 15;
  readonly AppCache: 16;
  readonly AppLog: 17;
  readonly Desktop: 18;
  readonly Executable: 19;
  readonly Font: 20;
  readonly Home: 21;
  readonly Runtime: 22;
  readonly Template: 23;
};

export type BaseDirectoryValue = (typeof BaseDirectory)[keyof typeof BaseDirectory];

export interface ReadFileOptions {
  baseDir?: BaseDirectoryValue;
}

export interface WriteFileOptions {
  baseDir?: BaseDirectoryValue;
  append?: boolean;
  create?: boolean;
  createNew?: boolean;
  mode?: number;
}

export interface ExistsOptions {
  baseDir?: BaseDirectoryValue;
}

export interface MkdirOptions {
  baseDir?: BaseDirectoryValue;
  recursive?: boolean;
  mode?: number;
}

export interface RemoveOptions {
  baseDir?: BaseDirectoryValue;
  recursive?: boolean;
}

export interface ReadDirOptions {
  baseDir?: BaseDirectoryValue;
}

export interface CopyFileOptions {
  fromPathBaseDir?: BaseDirectoryValue;
  toPathBaseDir?: BaseDirectoryValue;
}

export interface WatchOptions {
  baseDir?: BaseDirectoryValue;
  recursive?: boolean;
  delayMs?: number;
}

export interface WatchImmediateOptions {
  baseDir?: BaseDirectoryValue;
  recursive?: boolean;
}

export type WatchEventKind =
  | 'any'
  | 'other'
  | { create: { kind: 'any' | 'file' | 'folder' | 'other' } }
  | { modify: { kind: 'any' | 'data' | 'metadata' | 'name' | 'other' } }
  | { remove: { kind: 'any' | 'file' | 'folder' | 'other' } };

export interface WatchEvent {
  id?: number;
  type: WatchEventKind;
  paths: string[];
  attrs?: Record<string, unknown>;
}

export type UnwatchFn = () => Promise<void>;

export interface DirEntry {
  name: string;
  isDirectory: boolean;
  isFile: boolean;
  isSymlink: boolean;
}

export declare const SeekMode: {
  readonly Start: 0;
  readonly Current: 1;
  readonly End: 2;
};

export type SeekModeValue = (typeof SeekMode)[keyof typeof SeekMode];

export interface FileInfo {
  isFile: boolean;
  isDirectory: boolean;
  isSymlink: boolean;
  size: number;
  mtime: Date | null;
  atime: Date | null;
  birthtime: Date | null;
  readonly: boolean;
  mode: number | null;
}

export interface RenameOptions {
  oldPathBaseDir?: BaseDirectoryValue;
  newPathBaseDir?: BaseDirectoryValue;
}

export interface StatOptions {
  baseDir?: BaseDirectoryValue;
}

export interface OpenOptions {
  read?: boolean;
  write?: boolean;
  append?: boolean;
  truncate?: boolean;
  create?: boolean;
  createNew?: boolean;
  mode?: number;
  baseDir?: BaseDirectoryValue;
}

export declare class FileHandle {
  readonly rid: number;
  constructor(rid: number);
  read(buffer: Uint8Array): Promise<number | null>;
  write(data: Uint8Array): Promise<number>;
  seek(offset: number, whence: SeekModeValue): Promise<number>;
  stat(): Promise<FileInfo>;
  close(): Promise<void>;
}

export function readFile(path: string, options?: ReadFileOptions): Promise<Uint8Array<ArrayBuffer>>;
export function writeFile(
  path: string,
  data: Uint8Array | ArrayBuffer,
  options?: WriteFileOptions
): Promise<void>;
export function rename(oldPath: string, newPath: string, options?: RenameOptions): Promise<void>;
export function stat(path: string, options?: StatOptions): Promise<FileInfo>;
export function lstat(path: string, options?: StatOptions): Promise<FileInfo>;
export function open(path: string, options?: OpenOptions): Promise<FileHandle>;

export function readTextFile(path: string, options?: ReadFileOptions): Promise<string>;

export function writeTextFile(
  path: string,
  contents: string,
  options?: WriteFileOptions
): Promise<void>;

export function exists(path: string, options?: ExistsOptions): Promise<boolean>;

export function mkdir(path: string, options?: MkdirOptions): Promise<void>;

export function remove(path: string, options?: RemoveOptions): Promise<void>;

export function readDir(path: string, options?: ReadDirOptions): Promise<DirEntry[]>;

export function copyFile(
  fromPath: string,
  toPath: string,
  options?: CopyFileOptions
): Promise<void>;

export function watch(
  paths: string | string[],
  cb: (event: WatchEvent) => void,
  options?: WatchOptions
): Promise<UnwatchFn>;

export function watchImmediate(
  paths: string | string[],
  cb: (event: WatchEvent) => void,
  options?: WatchImmediateOptions
): Promise<UnwatchFn>;
