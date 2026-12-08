export declare class LogicalSize {
  readonly type: 'Logical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  toPhysical(scaleFactor: number): PhysicalSize;
}

export declare class PhysicalSize {
  readonly type: 'Physical';
  width: number;
  height: number;
  constructor(width: number, height: number);
  toLogical(scaleFactor: number): LogicalSize;
}

export declare class LogicalPosition {
  readonly type: 'Logical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  toPhysical(scaleFactor: number): PhysicalPosition;
}

export declare class PhysicalPosition {
  readonly type: 'Physical';
  x: number;
  y: number;
  constructor(x: number, y: number);
  toLogical(scaleFactor: number): LogicalPosition;
}

export declare class Size {
  size: LogicalSize | PhysicalSize;
  constructor(size: LogicalSize | PhysicalSize);
  toLogical(scaleFactor: number): LogicalSize;
  toPhysical(scaleFactor: number): PhysicalSize;
}

export declare class Position {
  position: LogicalPosition | PhysicalPosition;
  constructor(position: LogicalPosition | PhysicalPosition);
  toLogical(scaleFactor: number): LogicalPosition;
  toPhysical(scaleFactor: number): PhysicalPosition;
}
