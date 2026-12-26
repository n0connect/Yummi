import { describe, expect, it } from 'vitest'
import { deriveTrustState, trustReport } from './operatorTrust'

describe('deriveTrustState', () => {
  it('marks the control plane healthy only when events and kernel enforcement agree', () => {
    expect(deriveTrustState('live', { status: 'connected', rules_active: true, policy_kernel_consistent: true })).toBe('trusted')
    expect(deriveTrustState('recovering', { status: 'connected', rules_active: true, policy_kernel_consistent: true })).toBe('recovering')
    expect(deriveTrustState('live', { status: 'connected', rules_active: true, policy_kernel_consistent: false })).toBe('attention')
    expect(deriveTrustState('live', { status: 'disconnected', rules_active: false, policy_kernel_consistent: false })).toBe('offline')
  })
})

describe('trustReport', () => {
  const sound = { status: 'connected' as const, rules_active: true, policy_kernel_consistent: true }

  it('is trusted only when everything is known and sound', () => {
    expect(trustReport('live', sound, 'known')).toEqual({ state: 'trusted', problems: [] })
    expect(trustReport('connecting', sound, 'known').state).toBe('checking')
    expect(trustReport('live', null, 'known').state).toBe('checking')
    expect(trustReport('live', sound, 'loading').state).toBe('checking')
  })

  it('names every reason against it', () => {
    expect(trustReport('stale', sound, 'known')).toEqual({ state: 'recovering', problems: ['eventsDown'] })
    expect(trustReport('live', sound, 'failed')).toEqual({ state: 'attention', problems: ['agentUnknown'] })
    expect(trustReport('live', { ...sound, rules_active: false, policy_kernel_consistent: false }, 'known').problems)
      .toEqual(['rulesInactive', 'policyMismatch'])
    expect(trustReport('live', { ...sound, status: 'disconnected' }, 'known').state).toBe('offline')
  })
})
