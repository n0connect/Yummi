import { useCallback, useEffect, useState } from 'react'
import { readStored, writeStored } from './storage'

export type Theme = 'light' | 'dark'

const STORAGE_KEY = 'yummi.theme'

function isTheme(value: unknown): value is Theme {
  return value === 'light' || value === 'dark'
}

/** null follows the system. */
function readStoredTheme(): Theme | null {
  const stored = readStored(STORAGE_KEY)
  return isTheme(stored) ? stored : null
}

function systemTheme(): Theme {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: light)').matches
    ? 'light'
    : 'dark'
}

function applyThemeAttribute(theme: Theme | null): void {
  const root = document.documentElement
  if (theme) root.setAttribute('data-theme', theme)
  else root.removeAttribute('data-theme')
}

/**
 * Tracks the app's effective color theme: an explicit operator override
 * (persisted in localStorage, wins once set) layered over the OS
 * `prefers-color-scheme` as the default. The CSS half of this lives in
 * app.css — `:root` declares `color-scheme: light dark` with `light-dark()`
 * tokens for the auto case, and `:root[data-theme="dark"|"light"]` (set here)
 * pins `color-scheme` in either direction once the operator picks explicitly.
 *
 * Deliberately runtime-toggleable rather than build-time like strings.ts's
 * language dictionary: theme has no server-rendered surface to keep in sync,
 * and following the operator's OS preference by default is the whole point
 * — a build-time choice can't do that.
 */
export function useTheme(): { theme: Theme; toggleTheme: () => void } {
  const [override, setOverride] = useState<Theme | null>(() => readStoredTheme())
  const [system, setSystem] = useState<Theme>(() => systemTheme())

  // Keeps the "no override" (auto) case live if the OS preference changes
  // while the app is open.
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const mql = window.matchMedia('(prefers-color-scheme: light)')
    const onChange = (): void => setSystem(mql.matches ? 'light' : 'dark')
    mql.addEventListener('change', onChange)
    return () => mql.removeEventListener('change', onChange)
  }, [])

  useEffect(() => {
    applyThemeAttribute(override)
  }, [override])

  const theme = override ?? system

  const toggleTheme = useCallback(() => {
    const next: Theme = theme === 'light' ? 'dark' : 'light'
    setOverride(next)
    writeStored(STORAGE_KEY, next)
  }, [theme])

  return { theme, toggleTheme }
}
