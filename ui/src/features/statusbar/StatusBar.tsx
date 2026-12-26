import { Moon, Sun } from 'lucide-react'
import { NavLink } from 'react-router-dom'
import { t } from '../../shared/i18n/strings'
import { useTheme } from '../../shared/lib/useTheme'

function ThemeIcon({ theme }: { theme: 'light' | 'dark' }): JSX.Element {
  return theme === 'dark' ? (
    <Moon className="theme-toggle-icon" size={20} strokeWidth={1.5} aria-hidden="true" />
  ) : (
    <Sun className="theme-toggle-icon" size={20} strokeWidth={1.5} aria-hidden="true" />
  )
}

export function StatusBar(): JSX.Element {
  const { theme, toggleTheme } = useTheme()
  const themeToggleLabel = theme === 'dark' ? t('statusBar.theme.switchToLight') : t('statusBar.theme.switchToDark')

  return (
    <div className="status-bar">
      <div className="left" aria-hidden="true">
        <span className="sr-only">YUMMI</span>
      </div>
      <div className="right">
        <nav className="nav-seg" aria-label={t('statusBar.navAriaLabel')}>
          {[
            { to: '/', label: t('statusBar.nav.agent'), end: true },
            { to: '/agent-terminals', label: t('statusBar.nav.terminals'), end: false },
            { to: '/trace', label: t('statusBar.nav.trace'), end: false },
            { divider: true as const },
            { to: '/terminal', label: t('statusBar.nav.bash'), end: false },
            { to: '/desktop', label: t('statusBar.nav.desktop'), end: false },
            { to: '/logs', label: t('statusBar.nav.logs'), end: false },
            { to: '/gateway', label: t('statusBar.nav.gateway'), end: false },
            { to: '/health', label: t('statusBar.nav.health'), end: false }
          ].map((item, index) => ('divider' in item ? (
            <span key={`divider-${index}`} className="nav-divider" aria-hidden="true" />
          ) : (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className={({ isActive }: { isActive: boolean }) =>
                `status-nav-link${isActive ? ' active' : ''}`
              }
            >
              {item.label}
            </NavLink>
          )))}
        </nav>
        <button
          type="button"
          className="theme-toggle-btn"
          onClick={toggleTheme}
          title={themeToggleLabel}
          aria-label={themeToggleLabel}
        >
          <ThemeIcon theme={theme} />
        </button>
      </div>
    </div>
  )
}
