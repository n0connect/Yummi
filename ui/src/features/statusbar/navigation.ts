import { t } from '../../shared/i18n/strings'

export type NavPage = { to: string; label: string }
export type NavGroup = { id: 'agent' | 'terminal' | 'trace' | 'system'; label: string; pages: readonly [NavPage, ...NavPage[]] }

/** The top menu. A group opens its first page; the others are in its sub-navigation. */
export const NAV_GROUPS: readonly NavGroup[] = [
  { id: 'agent', label: t('statusBar.nav.agent'), pages: [{ to: '/', label: t('statusBar.nav.agent') }] },
  {
    id: 'terminal',
    label: t('statusBar.group.terminal'),
    pages: [
      { to: '/agent-terminals', label: t('statusBar.nav.terminals') },
      { to: '/terminal', label: t('statusBar.nav.bash') },
      { to: '/desktop', label: t('statusBar.nav.desktop') }
    ]
  },
  { id: 'trace', label: t('statusBar.nav.trace'), pages: [{ to: '/trace', label: t('statusBar.nav.trace') }] },
  {
    id: 'system',
    label: t('statusBar.group.system'),
    pages: [
      { to: '/gateway', label: t('statusBar.nav.gateway') },
      { to: '/health', label: t('statusBar.nav.health') },
      { to: '/logs', label: t('statusBar.nav.logs') }
    ]
  }
]

export function groupOf(pathname: string): NavGroup | undefined {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname
  return NAV_GROUPS.find(group => group.pages.some(page => page.to === path))
}
