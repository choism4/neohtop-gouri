export type Platform =
  | 'linux'
  | 'macos'
  | 'ios'
  | 'freebsd'
  | 'dragonfly'
  | 'netbsd'
  | 'openbsd'
  | 'solaris'
  | 'android'
  | 'windows';

export type OsType = 'linux' | 'windows' | 'macos' | 'ios' | 'android';

export type Arch =
  | 'x86'
  | 'x86_64'
  | 'arm'
  | 'aarch64'
  | 'mips'
  | 'mips64'
  | 'powerpc'
  | 'powerpc64'
  | 'riscv64'
  | 's390x'
  | 'sparc64';

export type Family = 'unix' | 'windows';

export declare function eol(): string;
export declare function platform(): Platform;
export declare function version(): string;
export declare function family(): Family;
export declare function type(): OsType;
export declare function arch(): Arch;
export declare function exeExtension(): string;
export declare function locale(): Promise<string | null>;
export declare function hostname(): Promise<string | null>;
