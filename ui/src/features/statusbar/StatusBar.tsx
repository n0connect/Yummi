import { Moon, Sun } from 'lucide-react'
import { Fragment } from 'react'
import { NavLink } from 'react-router-dom'
import { t } from '../../shared/i18n/strings'
import { useTheme } from '../../shared/lib/useTheme'
import { OperatorStatus } from '../operator/OperatorStatus'

// Every page is one click away. The divider separates the agent's pages from
// those of the machine it works on.
const NAV_GROUPS = [
  [
    { to: '/', label: t('statusBar.nav.agent') },
    { to: '/agent-terminals', label: t('statusBar.nav.terminals') },
    { to: '/trace', label: t('statusBar.nav.trace') }
  ],
  [
    { to: '/terminal', label: t('statusBar.nav.bash') },
    { to: '/desktop', label: t('statusBar.nav.desktop') },
    { to: '/logs', label: t('statusBar.nav.logs') },
    { to: '/gateway', label: t('statusBar.nav.gateway') },
    { to: '/health', label: t('statusBar.nav.health') }
  ]
] as const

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
          {NAV_GROUPS.map((pages, index) => (
            <Fragment key={pages[0].to}>
              {index > 0 && <span className="nav-divider" aria-hidden="true" />}
              {pages.map(page => (
                <NavLink
                  key={page.to}
                  to={page.to}
                  end={page.to === '/'}
                  className={({ isActive }) => `status-nav-link${isActive ? ' active' : ''}`}
                >
                  {page.label}
                </NavLink>
              ))}
            </Fragment>
          ))}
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
