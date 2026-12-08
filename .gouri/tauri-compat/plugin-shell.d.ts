export interface SpawnOptions {
  cwd?: string;
  env?: Record<string, string>;
  encoding?: string;
  [key: string]: unknown;
}

export interface ChildProcess<O extends string | Uint8Array = string> {
  code: number | null;
  signal: number | null;
  stdout: O;
  stderr: O;
}

export declare class Child {
  readonly pid: number;
  constructor(pid: number);
  write(data: string | Uint8Array): Promise<void>;
  kill(): Promise<void>;
}

export declare class Command<O extends string | Uint8Array = string> {
  readonly program: string;
  readonly args: string[];
  readonly options: SpawnOptions;
  constructor(program: string, args?: string | string[], options?: SpawnOptions);
  static create(program: string, args?: string | string[], options?: SpawnOptions): Command<string>;
  execute(): Promise<ChildProcess<O>>;
  spawn(): Promise<Child>;
}

export function open(path: string, openWith?: string): Promise<void>;
