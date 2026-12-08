export type PredefinedMenuItemKind =
  | 'Separator'
  | 'Quit'
  | 'Copy'
  | 'Cut'
  | 'Paste'
  | 'SelectAll'
  | 'Undo'
  | 'Redo'
  | 'Minimize'
  | 'Maximize'
  | 'CloseWindow'
  | 'Hide'
  | 'HideOthers'
  | 'ShowAll'
  | 'About'
  | 'Fullscreen'
  | { About: Record<string, unknown> | null };

export interface MenuItemOptions {
  id?: string;
  text: string;
  enabled?: boolean;
  accelerator?: string;
  action?: (id: string, payload?: unknown) => void;
}

export interface CheckMenuItemOptions extends MenuItemOptions {
  checked?: boolean;
}

export interface PredefinedMenuItemOptions {
  id?: string;
  text?: string;
  item: PredefinedMenuItemKind;
}

export type AnyMenuItem =
  | MenuItem
  | CheckMenuItem
  | PredefinedMenuItem
  | Submenu
  | MenuItemOptions
  | CheckMenuItemOptions
  | PredefinedMenuItemOptions
  | SubmenuOptions;

export interface SubmenuOptions {
  id?: string;
  text: string;
  enabled?: boolean;
  items?: AnyMenuItem[];
}

export interface MenuOptions {
  id?: string;
  items?: AnyMenuItem[];
}

export interface PopupPosition {
  x: number;
  y: number;
}

export declare class MenuItem {
  readonly rid: number;
  readonly id: string;
  readonly kind: 'MenuItem';
  constructor(rid: number, id: string);
  static new(options: MenuItemOptions): Promise<MenuItem>;
  text(): Promise<string>;
  setText(text: string): Promise<void>;
  isEnabled(): Promise<boolean>;
  setEnabled(enabled: boolean): Promise<void>;
}

export declare class CheckMenuItem {
  readonly rid: number;
  readonly id: string;
  readonly kind: 'Check';
  constructor(rid: number, id: string);
  static new(options: CheckMenuItemOptions): Promise<CheckMenuItem>;
  text(): Promise<string>;
  setText(text: string): Promise<void>;
  isEnabled(): Promise<boolean>;
  setEnabled(enabled: boolean): Promise<void>;
  isChecked(): Promise<boolean>;
  setChecked(checked: boolean): Promise<void>;
}

export declare class PredefinedMenuItem {
  readonly rid: number;
  readonly id: string;
  readonly kind: 'Predefined';
  constructor(rid: number, id: string);
  static new(options: PredefinedMenuItemOptions): Promise<PredefinedMenuItem>;
  text(): Promise<string>;
  setText(text: string): Promise<void>;
  isEnabled(): Promise<boolean>;
  setEnabled(enabled: boolean): Promise<void>;
}

export declare class Submenu {
  readonly rid: number;
  readonly id: string;
  readonly kind: 'Submenu';
  constructor(rid: number, id: string);
  static new(options: SubmenuOptions): Promise<Submenu>;
  text(): Promise<string>;
  setText(text: string): Promise<void>;
  isEnabled(): Promise<boolean>;
  setEnabled(enabled: boolean): Promise<void>;
  append(items: AnyMenuItem | AnyMenuItem[]): Promise<void>;
  prepend(items: AnyMenuItem | AnyMenuItem[]): Promise<void>;
  insert(items: AnyMenuItem | AnyMenuItem[], position: number): Promise<void>;
  remove(item: AnyMenuItem): Promise<void>;
  removeAt(position: number): Promise<void>;
  items(): Promise<Array<MenuItem | CheckMenuItem | PredefinedMenuItem | Submenu>>;
  get(id: string): Promise<MenuItem | CheckMenuItem | PredefinedMenuItem | Submenu | null>;
  popup(at?: PopupPosition, window?: string | { label: string }): Promise<void>;
}

export declare class Menu {
  readonly rid: number;
  readonly id: string;
  readonly kind: 'Menu';
  constructor(rid: number, id: string);
  static new(options?: MenuOptions): Promise<Menu>;
  static default(): Promise<Menu>;
  append(items: AnyMenuItem | AnyMenuItem[]): Promise<void>;
  prepend(items: AnyMenuItem | AnyMenuItem[]): Promise<void>;
  insert(items: AnyMenuItem | AnyMenuItem[], position: number): Promise<void>;
  remove(item: AnyMenuItem): Promise<void>;
  removeAt(position: number): Promise<void>;
  items(): Promise<Array<MenuItem | CheckMenuItem | PredefinedMenuItem | Submenu>>;
  get(id: string): Promise<MenuItem | CheckMenuItem | PredefinedMenuItem | Submenu | null>;
  popup(at?: PopupPosition, window?: string | { label: string }): Promise<void>;
  setAsAppMenu(): Promise<void>;
  setAsWindowMenu(window?: string | { label: string }): Promise<void>;
}
