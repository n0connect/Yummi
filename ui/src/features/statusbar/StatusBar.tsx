import { Moon, Sun } from 'lucide-react'
import { Link, useLocation } from 'react-router-dom'
import { t } from '../../shared/i18n/strings'
import { useTheme } from '../../shared/lib/useTheme'
import { groupOf, NAV_GROUPS } from './navigation'
import { OperatorStatus } from '../operator/OperatorStatus'

function ThemeIcon({ theme }: { theme: 'light' | 'dark' }): JSX.Element {
  return theme === 'dark' ? (
    <Moon className="theme-toggle-icon" size={20} strokeWidth={1.5} aria-hidden="true" />
  ) : (
    <Sun className="theme-toggle-icon" size={20} strokeWidth={1.5} aria-hidden="true" />
  )
}

export function StatusBar(): JSX.Element {
  const { theme, toggleTheme } = useTheme()
  const { pathname } = useLocation()
  const current = groupOf(pathname)
  const themeToggleLabel = theme === 'dark' ? t('statusBar.theme.switchToLight') : t('statusBar.theme.switchToDark')

  return (
    <div className="status-bar">
      <div className="left" aria-hidden="true">
        <span className="sr-only">YUMMI</span>
      </div>
      <div className="right">
        <nav className="nav-seg" aria-label={t('statusBar.navAriaLabel')}>
          {NAV_GROUPS.map(group => {
            const active = group === current
            const [home] = group.pages
            return (
              <Link
                key={group.id}
                to={home.to}
                className={`status-nav-link${active ? ' active' : ''}`}
                aria-current={!active ? undefined : pathname === home.to ? 'page' : 'true'}
              >
                {group.label}
              </Link>
            )
          })}
        </nav>
        <OperatorStatus />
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
