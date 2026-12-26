import { describe, expect, it } from 'vitest'
import { groupOf, NAV_GROUPS } from './navigation'

describe('navigation', () => {
  it('keeps every page URL reachable in exactly one of four groups', () => {
    const urls = NAV_GROUPS.flatMap(group => group.pages.map(page => page.to))
    expect(NAV_GROUPS.length).toBe(4)
    expect([...urls].sort()).toEqual(['/', '/agent-terminals', '/desktop', '/gateway', '/health', '/logs', '/terminal', '/trace'])
  })

  it('finds the group of a page, also with a trailing slash', () => {
    expect(groupOf('/desktop')?.id).toBe('terminal')
    expect(groupOf('/logs/')?.id).toBe('system')
    expect(groupOf('/nowhere')).toBeUndefined()
  })
})
