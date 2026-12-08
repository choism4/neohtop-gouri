export interface QueryResult {
  rowsAffected: number;
  lastInsertId: number;
}

export declare class Database {
  readonly path: string;
  constructor(path: string);
  static load(path: string): Promise<Database>;
  static get(path: string): Database;
  execute(query: string, bindValues?: unknown[]): Promise<QueryResult>;
  select<T = Record<string, unknown>[]>(query: string, bindValues?: unknown[]): Promise<T>;
  close(db?: string): Promise<boolean>;
}

export default Database;
