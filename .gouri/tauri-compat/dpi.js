export class LogicalSize {
  constructor(width, height) {
    this.type = 'Logical';
    this.width = Number(width);
    this.height = Number(height);
  }
  toPhysical(scaleFactor) {
    return new PhysicalSize(this.width * scaleFactor, this.height * scaleFactor);
  }
}

export class PhysicalSize {
  constructor(width, height) {
    this.type = 'Physical';
    this.width = Math.round(Number(width));
    this.height = Math.round(Number(height));
  }
  toLogical(scaleFactor) {
    return new LogicalSize(this.width / scaleFactor, this.height / scaleFactor);
  }
}

export class LogicalPosition {
  constructor(x, y) {
    this.type = 'Logical';
    this.x = Number(x);
    this.y = Number(y);
  }
  toPhysical(scaleFactor) {
    return new PhysicalPosition(this.x * scaleFactor, this.y * scaleFactor);
  }
}

export class PhysicalPosition {
  constructor(x, y) {
    this.type = 'Physical';
    this.x = Math.round(Number(x));
    this.y = Math.round(Number(y));
  }
  toLogical(scaleFactor) {
    return new LogicalPosition(this.x / scaleFactor, this.y / scaleFactor);
  }
}

export class Size {
  constructor(size) {
    this.size = size;
  }
  toLogical(scaleFactor) {
    return this.size instanceof LogicalSize ? this.size : this.size.toLogical(scaleFactor);
  }
  toPhysical(scaleFactor) {
    return this.size instanceof PhysicalSize ? this.size : this.size.toPhysical(scaleFactor);
  }
}

export class Position {
  constructor(position) {
    this.position = position;
  }
  toLogical(scaleFactor) {
    return this.position instanceof LogicalPosition ? this.position : this.position.toLogical(scaleFactor);
  }
  toPhysical(scaleFactor) {
    return this.position instanceof PhysicalPosition ? this.position : this.position.toPhysical(scaleFactor);
  }
}
