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

export interface DirEntry {
  name: string;
  isDirectory: boolean;
  isFile: boolean;
  isSymlink: boolean;
}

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
