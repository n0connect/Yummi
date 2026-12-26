import { useState, useEffect } from 'react'
import { useGatewayRules, useGatewayAudit, addGatewayRule, removeGatewayRule, useEgressMode, useHostnamePolicy, useGatewayStatus, type HostnameList } from '../../features/gateway/useGatewayData'
import type { GatewayEgressMode } from '../../entities/types'
import { fetchJSON } from '../../shared/api/http'
import { t } from '../../shared/i18n/strings'
import './GatewayPage.css'
import { describeError } from '../../shared/errors/errors'
import { logger } from '../../shared/logging/logger'
import { Button } from '../../shared/components/Button'

function normalizeEgressMode(mode: GatewayEgressMode | string | null | undefined): GatewayEgressMode {
  if (mode === 'block') return 'block_all'
  if (mode === 'allow') return 'allow_all'
  if (mode === 'block_all' || mode === 'block_except_rules' || mode === 'allow_all' || mode === 'ask') {
    return mode
  }
  return 'block_all'
}

const EGRESS_MODES: { mode: GatewayEgressMode; label: string; hint: string }[] = [
  { mode: 'block_all', label: t('gateway.egress.blockAll.label'), hint: t('gateway.egress.blockAll.hint') },
  { mode: 'block_except_rules', label: t('gateway.egress.blockExceptRules.label'), hint: t('gateway.egress.blockExceptRules.hint') },
  { mode: 'allow_all', label: t('gateway.egress.allowAll.label'), hint: t('gateway.egress.allowAll.hint') },
  { mode: 'ask', label: t('gateway.egress.ask.label'), hint: t('gateway.egress.ask.hint') }
]

// HostnameColumn renders one allow/block pattern list with per-item remove
// buttons — GatewayPage previously duplicated this JSX once per list with
// only the label/CSS-modifier/data differing.
function HostnameColumn({
  list,
  labelKey,
  patterns,
  onRemove
}: {
  list: HostnameList
  labelKey: 'gateway.allowListLabel' | 'gateway.blockListLabel'
  patterns: string[]
  onRemove: (list: HostnameList, pattern: string) => void
}): JSX.Element {
  return (
    <div className="gateway-hostname-col">
      <span className={`gateway-hostname-label gateway-hostname-${list}`}>{t(labelKey)} ({list})</span>
      {patterns.length === 0 && <span className="gateway-empty">{t('gateway.emptyDash')}</span>}
      {patterns.map(p => (
        <div key={`${list}-${p}`} className="gateway-hostname-item">
          <code>{p}</code>
          <button onClick={() => onRemove(list, p)} title={t('common.remove')} aria-label={`${t('common.remove')} ${p}`}>✕</button>
        </div>
      ))}
    </div>
  )
}

export function GatewayPage(): JSX.Element {
  const { rules, status, refresh: refreshRules } = useGatewayRules()
  const { rows, chainVerified } = useGatewayAudit(50)
  const { mode: egressMode, status: egressStatus, setMode: setEgress } = useEgressMode()
  const { gateway } = useGatewayStatus()
  const hostnamePolicy = useHostnamePolicy()
  const [hnPattern, setHnPattern] = useState('')
  const [hnList, setHnList] = useState<HostnameList>('block')
  const [hnError, setHnError] = useState<string | null>(null)

  async function handleAddHostname() {
    const p = hnPattern.trim()
    if (!p) return
    setHnError(null)
    try {
      await hostnamePolicy.add(hnList, p)
      setHnPattern('')
    } catch (err) {
      logger.failure('add hostname pattern', err)
      setHnError(describeError(err))
    }
  }
  async function handleRemoveHostname(list: HostnameList, pattern: string) {
    setHnError(null)
    try {
      await hostnamePolicy.remove(list, pattern)
    } catch (err) {
      logger.failure('remove hostname pattern', err)
      setHnError(describeError(err))
    }
  }
  const [egressBusy, setEgressBusy] = useState(false)
  const [egressError, setEgressError] = useState<string | null>(null)
  const egressReachable = egressStatus === 'connected'

  const normalizedEgressMode = normalizeEgressMode(egressMode)

  async function handleEgressChange(m: GatewayEgressMode) {
    if (m === normalizedEgressMode || egressBusy) return
    setEgressBusy(true)
    setEgressError(null)
    try {
      await setEgress(m)
    } catch (err) {
      logger.failure('set egress mode', err)
      setEgressError(describeError(err))
    } finally {
      setEgressBusy(false)
    }
  }
  const [network, setNetwork] = useState('')
  const [ttl, setTtl] = useState('600')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [fingerprint, setFingerprint] = useState<{ ttl_normalize: number | null; mac_randomization: boolean } | null>(null)

  useEffect(() => {
    fetchJSON<{ ttl_normalize: number | null; mac_randomization: boolean }>('/api/v1/gateway/fingerprint')
      .then(data => { if (data) setFingerprint(data) })
      .catch(logger.tolerate('read fingerprint settings'))
  }, [])

  const canSubmit = network.trim() !== '' && reason.trim() !== '' && !submitting

  async function handleAddRule() {
    setSubmitting(true)
    setFormError(null)
    try {
      await addGatewayRule(network.trim(), Number(ttl), reason.trim())
      setNetwork('')
      setReason('')
      await refreshRules()
    } catch (err) {
      logger.failure('add gateway rule', err)
      setFormError(describeError(err))
    } finally {
      setSubmitting(false)
    }
  }

  async function handleRemove(id: string) {
    setFormError(null)
    try {
      await removeGatewayRule(id)
    } catch (err) {
      logger.failure('remove gateway rule', err)
      setFormError(describeError(err)) // the rule is still in force
    }
    await refreshRules()
  }

  if (status === 'disconnected') {
    return (
      <main className="gateway-page">
        <div className="gateway-card gateway-unreachable">
          <span className="gateway-unreachable-mark" aria-hidden="true">⌁</span>
          <div>
            <h2>{t('gateway.unreachableTitle')}</h2>
            <p>{t('gateway.unreachableBody')}</p>
          </div>
          <Button onClick={() => void refreshRules()}>{t('common.retry')}</Button>
        </div>
      </main>
    )
  }

  return (
    <main className="gateway-page">
      <div className="gateway-header">
        <h2 className="gateway-title">{t('gateway.title')}</h2>
        <span className={`gateway-status-badge ${status}`} role="status" aria-live="polite">{status}</span>
      </div>

      {gateway && (
        <section className={`gateway-card gateway-enforcement-card ${gateway.policy_kernel_consistent ? '' : 'mismatch'}`} aria-labelledby="gateway-enforcement-title">
          <div className="gateway-enforcement-state">
            <h3 id="gateway-enforcement-title">{t('gateway.enforcementTitle')}</h3>
            <strong>{gateway.policy_kernel_consistent ? t('gateway.policyKernelSynced') : t('gateway.policyKernelMismatch')}</strong>
          </div>
          <div className="gateway-enforcement-metric">
            <span>{t('gateway.generation')}</span>
            <strong>{gateway.enforcement_generation}</strong>
          </div>
          <div className="gateway-enforcement-metric">
            <span>{t('gateway.rulesActive')}</span>
            <strong>{gateway.rules_active ? t('gateway.on') : t('gateway.off')}</strong>
          </div>
          {gateway.last_reconcile_error && (
            <div className="gateway-reconcile-error" role="alert">
              {t('gateway.lastReconcileError')}: {gateway.last_reconcile_error}
            </div>
          )}
        </section>
      )}

      <div className="gateway-card gateway-egress-card">
        <h3>{t('gateway.egressModeTitle')}</h3>
        <div className="gateway-egress-selector" role="group" aria-label={t('gateway.egressModeGroupAriaLabel')}>
          {EGRESS_MODES.map(({ mode, label }) => (
            <button
              key={mode}
              type="button"
              className={`gateway-egress-btn ${normalizedEgressMode === mode ? 'active' : ''}`}
              disabled={!egressReachable || egressBusy}
              aria-pressed={normalizedEgressMode === mode}
              onClick={() => handleEgressChange(mode)}
            >
              {label}
            </button>
          ))}
        </div>
        {egressReachable ? (
          <p className="gateway-egress-hint">
            {EGRESS_MODES.find(m => m.mode === normalizedEgressMode)?.hint}
          </p>
        ) : (
          <p className="gateway-egress-status">
            {egressStatus === 'not_configured' ? t('gateway.notConfigured') : t('gateway.unreachableShort')}
          </p>
        )}
        {egressError && <div className="gateway-form-error" role="alert">{egressError}</div>}
      </div>

      <div className="gateway-card">
        <h3>{t('gateway.hostnamePolicyTitle')}</h3>
        <p className="gateway-egress-hint">
          {t('gateway.hostnamePolicyDesc')}
        </p>
        <div className="gateway-hostname-lists">
          <HostnameColumn list="allow" labelKey="gateway.allowListLabel" patterns={hostnamePolicy.allow} onRemove={handleRemoveHostname} />
          <HostnameColumn list="block" labelKey="gateway.blockListLabel" patterns={hostnamePolicy.block} onRemove={handleRemoveHostname} />
        </div>
        <div className="gateway-add-form">
          <select value={hnList} onChange={e => setHnList(e.target.value as HostnameList)} aria-label={t('gateway.hostnameListSelectAriaLabel')}>
            <option value="block">{t('gateway.selectBlock')}</option>
            <option value="allow">{t('gateway.selectAllow')}</option>
          </select>
          <input
            placeholder={t('gateway.hostnamePlaceholder')}
            aria-label={t('gateway.hostnamePlaceholder')}
            value={hnPattern}
            onChange={e => setHnPattern(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter') void handleAddHostname() }}
          />
          <Button kind="primary" disabled={hnPattern.trim() === ''} onClick={() => void handleAddHostname()}>{t('common.add')}</Button>
        </div>
        {hnError && <div className="gateway-form-error" role="alert">{hnError}</div>}
      </div>

      <div className="gateway-card">
        <h3>{t('gateway.activeRulesTitle')}</h3>
        <table className="gateway-rules-table">
          <thead>
            <tr><th>{t('gateway.table.network')}</th><th>{t('gateway.table.action')}</th><th>{t('gateway.table.source')}</th><th>{t('gateway.table.reason')}</th><th>{t('gateway.table.expires')}</th><th aria-label={t('gateway.table.actions')}></th></tr>
          </thead>
          <tbody>
            {rules.map(rule => (
              <tr key={rule.id}>
                <td>{rule.network}</td>
                <td>{rule.action}</td>
                <td><span className={`source-badge ${rule.source}`}>{rule.source}</span></td>
                <td>{rule.description}</td>
                <td>{rule.expires_at ? new Date(rule.expires_at * 1000).toLocaleTimeString() : t('gateway.permanent')}</td>
                <td><Button kind="danger" onClick={() => handleRemove(rule.id)} aria-label={`${t('common.remove')} ${rule.network}`}>{t('common.remove')}</Button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="gateway-card">
        <h3>{t('gateway.fingerprintTitle')}</h3>
        {fingerprint ? (
          <ul className="gateway-fingerprint-list">
            <li>{t('gateway.ttlNormalization')}: {fingerprint.ttl_normalize ?? t('gateway.off')}</li>
            <li>{t('gateway.macRandomization')}: {fingerprint.mac_randomization ? t('gateway.on') : t('gateway.off')}</li>
          </ul>
        ) : (
          <span className="gateway-empty">{t('gateway.unavailable')}</span>
        )}
      </div>

      <div className="gateway-card">
        <h3>{t('gateway.addManualRuleTitle')}</h3>
        <div className="gateway-add-form">
          <input placeholder={t('gateway.cidrPlaceholder')} aria-label={t('gateway.cidrPlaceholder')} value={network} onChange={e => setNetwork(e.target.value)} />
          <input placeholder={t('gateway.ttlPlaceholder')} aria-label={t('gateway.ttlPlaceholder')} value={ttl} onChange={e => setTtl(e.target.value)} type="number" min="1" />
          <input placeholder={t('gateway.reasonPlaceholder')} aria-label={t('gateway.reasonPlaceholder')} value={reason} onChange={e => setReason(e.target.value)} />
          <Button kind="primary" disabled={!canSubmit} onClick={handleAddRule}>{t('gateway.addRuleButton')}</Button>
        </div>
        {formError && <div className="gateway-form-error" role="alert">{formError}</div>}
      </div>

      <div className="gateway-card">
        <h3>{t('gateway.auditLogTitle')} <span className={`chain-badge ${chainVerified ? 'verified' : 'broken'}`}>{chainVerified ? t('gateway.verified') : t('gateway.broken')}</span></h3>
        <table className="gateway-audit-table">
          <thead>
            <tr><th>{t('gateway.table.time')}</th><th>{t('gateway.table.decision')}</th><th>{t('gateway.table.target')}</th><th>{t('gateway.table.reason')}</th></tr>
          </thead>
          <tbody>
            {rows.map(row => (
              <tr key={row.id}>
                <td>{new Date(row.timestamp / 1_000_000).toLocaleTimeString()}</td>
                <td>{row.decision}</td>
                <td>{row.dst_ip}</td>
                <td>{row.reason}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </main>
  )
}
