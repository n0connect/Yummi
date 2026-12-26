import { NavLink, useLocation } from 'react-router-dom'
import { t } from '../../shared/i18n/strings'
import { groupOf } from './navigation'

/** The pages of the current group; nothing for a group of one. */
export function SubNav(): JSX.Element | null {
  const group = groupOf(useLocation().pathname)
  if (!group || group.pages.length < 2) return null
  return (
    <nav className="sub-nav" aria-label={`${group.label}: ${t('statusBar.subNavAriaLabel')}`}>
      {group.pages.map(page => (
        <NavLink key={page.to} to={page.to} className={({ isActive }) => `status-nav-link${isActive ? ' active' : ''}`}>
          {page.label}
        </NavLink>
      ))}
    </nav>
  )
}
