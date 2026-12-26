import type { ITheme } from '@xterm/xterm'

export const XTERM_FONT_FAMILY =
  '"Geist Mono Variable", "Geist Mono", Menlo, Monaco, "Cascadia Code", monospace'

export const XTERM_THEME: ITheme = {
  background: '#0a0c0e',
  foreground: '#d2e4de',
  cursor: '#2dd4bf',
  cursorAccent: '#0a0c0e',
  selectionBackground: 'rgba(45, 212, 191, 0.25)',
  black: '#14181b',
  brightBlack: '#3a474c',
  green: '#30d158',
  brightGreen: '#5eead4',
  cyan: '#38bdf8',
  red: '#ff453a',
}

export const XTERM_READONLY_THEME: ITheme = {
  ...XTERM_THEME,
  cursor: '#0a0c0e',
}
