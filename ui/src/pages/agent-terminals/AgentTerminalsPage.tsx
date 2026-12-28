import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowDown, Check, Copy, Eye, Lock, Terminal as TerminalIcon, X } from 'lucide-react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { fetchJSON } from '../../shared/api/http'
import { t } from '../../shared/i18n/strings'
import { XTERM_FONT_FAMILY, XTERM_READONLY_THEME } from '../../shared/lib/xtermTheme'
import './AgentTerminalsPage.css'
import { describeError } from '../../shared/errors/errors'
import { logger } from '../../shared/logging/logger'
import { syncTerminalOutput, watchViewport, type RenderedTerminalState } from './terminalSync'

// Watch-only view of the terminals the AGENT opened in the sandbox. The
// operator cannot type into these — xterm runs with disableStdin: true and the
// backend only exposes the read verbs for everything else. Control over what
// RUNS in a session stays with the agent. The one exception is ending a
// session outright (the × below, gated behind a two-click confirm mirroring
// SessionRail's delete pattern) — cleanup, not steering.
//
// Security invariant: WebLinksAddon is deliberately NOT loaded here because
// agent terminal output comes from untrusted pentest targets.

type AgentTerminal = {
  id: string
  label?: string
  windows: string
  size: string
  created: string
}

type TerminalOutput = { id: string; output: string; flagged: boolean; flag_reason?: string }

const LIST_MS = 2500
const READ_MS = 1000
const READ_LINES = 1000
// eslint-disable-next-line no-control-regex -- strips ANSI SGR escapes before copying plain text
const ANSI_SGR_RE = /\x1b\[[0-9;:]*m/g

// Formats tmux's ctime string ("Sat Dec 26 22:06:37 2026") to a compact time
// ("22:06:37") for the sidebar card while preserving the full value in title.
function formatCompactTime(created: string): string {
  const match = /\b(\d{2}:\d{2}:\d{2})\b/.exec(created)
  return match ? match[1] : created
}

function isTypingAttempt(e: React.KeyboardEvent): boolean {
  if (e.metaKey || e.ctrlKey || e.altKey) return false
  if (e.key === 'Enter' || e.key === 'Backspace') return true
  return e.key.length === 1
}

export function AgentTerminalsPage() {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<string>('')
  const [closeError, setCloseError] = useState<string>('')
  const [follow, setFollow] = useState(true)
  const [confirmCloseId, setConfirmCloseId] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [readOnlyNotice, setReadOnlyNotice] = useState(false)

  const paneRef = useRef<HTMLDivElement | null>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitAddonRef = useRef<FitAddon | null>(null)
  const lastRenderedRef = useRef<RenderedTerminalState | null>(null)
  const followRef = useRef(follow)
  const syncingRef = useRef(false)
  const syncFrameRef = useRef<number | null>(null)
  const confirmTimerRef = useRef<number | undefined>(undefined)
  const copyTimerRef = useRef<number | undefined>(undefined)
  const noticeTimerRef = useRef<number | undefined>(undefined)

  followRef.current = follow

  const listQuery = useQuery({
    queryKey: ['agent-terminals'],
    queryFn: async ({ signal }) => {
      try {
        const res = await fetchJSON<{ terminals: AgentTerminal[] }>('/api/v1/agent-terminals', { signal })
        return res.terminals
      } catch (err) {
        logger.failure('load agent terminals', err, 'warn')
        throw err
      }
    },
    refetchInterval: LIST_MS,
  })

  const terminals = useMemo(() => listQuery.data ?? [], [listQuery.data])

  useEffect(() => {
    setSelected(cur => (cur && terminals.some(x => x.id === cur) ? cur : terminals[0]?.id ?? ''))
  }, [terminals])

  const selectedTerminal = useMemo(
    () => terminals.find(x => x.id === selected) ?? null,
    [terminals, selected]
  )

  const outputQuery = useQuery({
    queryKey: ['agent-terminals', 'output', selected],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<TerminalOutput>(
          `/api/v1/agent-terminals/${encodeURIComponent(selected)}?lines=${READ_LINES}`,
          { signal }
        )
      } catch (err) {
        logger.failure('load agent terminals', err, 'warn')
        throw err
      }
    },
    enabled: Boolean(selected),
    refetchInterval: READ_MS,
  })

  const output = selected ? (outputQuery.data ?? null) : null
  const loadError = listQuery.error ?? outputQuery.error
  const error = closeError || (loadError ? `${t('agentTerm.loadError')} ${describeError(loadError)}` : '')

  const refitTerminal = useCallback(() => {
    const fitAddon = fitAddonRef.current
    const term = termRef.current
    if (!fitAddon || !term) return
    try {
      fitAddon.fit()
      if (followRef.current) term.scrollToBottom()
    } catch {
      // Container may not be laid out yet (zero-sized in tests or while hidden).
    }
  }, [])

  // Mount the single read-only xterm instance when there is at least one session.
  const hasTerminals = terminals.length > 0
  useEffect(() => {
    if (!hasTerminals) return
    const container = paneRef.current
    if (!container) return

    const term = new Terminal({
      disableStdin: true,
      convertEol: true,
      cursorBlink: false,
      cursorInactiveStyle: 'none',
      fontFamily: XTERM_FONT_FAMILY,
      fontSize: 12.5,
      lineHeight: 1.38,
      scrollback: 5000,
      theme: XTERM_READONLY_THEME,
    })

    const fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(container)
    termRef.current = term
    fitAddonRef.current = fitAddon
    lastRenderedRef.current = null
    refitTerminal()

    // Re-fit once webfonts (Geist Mono Variable) finish loading so column
    // width matches rendered glyphs and never clips under the scrollbar.
    let disposed = false
    if (typeof document !== 'undefined' && 'fonts' in document) {
      void document.fonts.ready.then(() => {
        if (!disposed) refitTerminal()
      })
    }

    // Automatically disengage follow when the operator scrolls up into history,
    // and re-engage once they scroll back down to the bottom.
    const stopWatching = watchViewport(term, atEnd => {
      if (syncingRef.current || atEnd === followRef.current) return
      followRef.current = atEnd
      setFollow(atEnd)
    })

    const resizeObserver = new ResizeObserver(() => {
      if (!disposed) refitTerminal()
    })
    resizeObserver.observe(container)

    return () => {
      disposed = true
      stopWatching()
      resizeObserver.disconnect()
      if (syncFrameRef.current !== null) {
        cancelAnimationFrame(syncFrameRef.current)
        syncFrameRef.current = null
      }
      termRef.current = null
      fitAddonRef.current = null
      lastRenderedRef.current = null
      term.dispose()
    }
  }, [hasTerminals, refitTerminal])

  // Re-engage follow when switching to another agent session.
  const selectTerminal = useCallback((id: string) => {
    setSelected(id)
    setFollow(true)
    setReadOnlyNotice(false)
  }, [])

  // Sync polled snapshot into xterm only once data for the selected session exists
  // (avoids flashing blank while a newly selected session's initial fetch is in flight).
  const hasOutputPayload = output !== null
  const outputText = output?.output ?? ''
  useEffect(() => {
    const term = termRef.current
    if (!term || !selected || !hasOutputPayload) return
    syncingRef.current = true
    lastRenderedRef.current = syncTerminalOutput(
      term,
      lastRenderedRef.current,
      selected,
      outputText,
      followRef.current,
      () => {
        if (syncFrameRef.current !== null) cancelAnimationFrame(syncFrameRef.current)
        syncFrameRef.current = requestAnimationFrame(() => {
          syncingRef.current = false
          syncFrameRef.current = null
        })
      }
    )
  }, [selected, hasOutputPayload, outputText])

  const resumeFollow = useCallback(() => {
    followRef.current = true
    setFollow(true)
    const term = termRef.current
    if (!term) return
    syncingRef.current = true
    term.scrollToBottom()
    if (syncFrameRef.current !== null) cancelAnimationFrame(syncFrameRef.current)
    syncFrameRef.current = requestAnimationFrame(() => {
      syncingRef.current = false
      syncFrameRef.current = null
    })
  }, [])

  const toggleFollow = useCallback(() => {
    if (followRef.current) {
      followRef.current = false
      setFollow(false)
    } else {
      resumeFollow()
    }
  }, [resumeFollow])

  const handleCopyOutput = useCallback(() => {
    const plain = outputText.replace(ANSI_SGR_RE, '')
    if (!plain || typeof navigator === 'undefined' || !navigator.clipboard?.writeText) return
    void navigator.clipboard.writeText(plain).then(() => {
      setCopied(true)
      if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current)
      copyTimerRef.current = window.setTimeout(() => setCopied(false), 1800)
    })
  }, [outputText])

  const handlePaneKeyDown = useCallback((e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!isTypingAttempt(e)) return
    setReadOnlyNotice(true)
    if (noticeTimerRef.current) window.clearTimeout(noticeTimerRef.current)
    noticeTimerRef.current = window.setTimeout(() => setReadOnlyNotice(false), 4500)
  }, [])

  useEffect(() => () => {
    if (confirmTimerRef.current) window.clearTimeout(confirmTimerRef.current)
    if (copyTimerRef.current) window.clearTimeout(copyTimerRef.current)
    if (noticeTimerRef.current) window.clearTimeout(noticeTimerRef.current)
  }, [])

  const handleClose = useCallback(async (id: string, e: React.MouseEvent) => {
    e.stopPropagation()
    if (confirmCloseId !== id) {
      setConfirmCloseId(id)
      if (confirmTimerRef.current) window.clearTimeout(confirmTimerRef.current)
      confirmTimerRef.current = window.setTimeout(() => setConfirmCloseId(null), 3500)
      return
    }
    if (confirmTimerRef.current) window.clearTimeout(confirmTimerRef.current)
    setConfirmCloseId(null)
    setCloseError('')
    try {
      await fetchJSON(`/api/v1/agent-terminals/${encodeURIComponent(id)}`, { method: 'DELETE' })
      queryClient.setQueryData<AgentTerminal[]>(['agent-terminals'], prev => (prev ?? []).filter(x => x.id !== id))
      setSelected(cur => (cur === id ? '' : cur))
    } catch (err) {
      logger.failure('close agent terminal', err)
      setCloseError(`${t('agentTerm.closeError')} ${describeError(err)}`)
    }
  }, [confirmCloseId, queryClient])

  const isLoadingInitialOutput = Boolean(selected) && !hasOutputPayload && outputQuery.isPending

  return (
    <main className="page-wrap agent-terminals-page">
      <div className="page-card agent-terminals-card">
        <header className="agent-terminals-header">
          <div className="agent-terminals-heading">
            <Eye size={15} strokeWidth={1.8} className="agent-terminals-heading-icon" aria-hidden="true" />
            <h1 className="agent-terminals-title">{t('agentTerm.title')}</h1>
            <span className="agent-terminals-count">{terminals.length}</span>
          </div>
          <div className="agent-terminals-header-right">
            <span className="agent-terminals-readonly">
              <Lock size={11} strokeWidth={2} aria-hidden="true" />
              {t('agentTerm.readOnlyNote')}
            </span>
          </div>
        </header>

        {error && <p className="agent-terminals-error" role="alert">{error}</p>}

        {!hasTerminals ? (
          <div className="agent-terminals-empty-state">
            <div className="agent-terminals-empty-icon" aria-hidden="true">
              <TerminalIcon size={24} strokeWidth={1.6} />
            </div>
            <p className="agent-terminals-empty-title">{t('agentTerm.empty')}</p>
            <p className="agent-terminals-empty-hint">{t('agentTerm.emptyHint')}</p>
          </div>
        ) : (
          <div className="agent-terminals-body">
            <aside className="agent-terminals-sidebar">
              <div className="agent-terminals-sidebar-head">
                <span>{t('agentTerm.sessionsHeading')}</span>
                <span className="agent-terminals-sidebar-count">{terminals.length}</span>
              </div>
              <ul className="agent-terminals-list" aria-label={t('agentTerm.listAriaLabel')}>
                {terminals.map(term => {
                  const active = term.id === selected
                  const confirming = confirmCloseId === term.id
                  return (
                    <li key={term.id} className="agent-terminals-row">
                      <button
                        type="button"
                        className={`agent-terminals-item${active ? ' active' : ''}`}
                        onClick={() => selectTerminal(term.id)}
                        aria-pressed={active}
                      >
                        <span className="agent-terminals-item-head">
                          <span className={`dot ${active ? 'dot-ok' : 'dot-dim'}`} aria-hidden="true" />
                          <span className="agent-terminals-item-id">{term.label || term.id}</span>
                        </span>
                        <span className="agent-terminals-item-meta" title={term.created}>
                          {term.size} · {formatCompactTime(term.created)}
                        </span>
                      </button>
                      <button
                        type="button"
                        className={`agent-terminals-close${confirming ? ' confirming' : ''}`}
                        onClick={e => void handleClose(term.id, e)}
                        title={confirming ? t('agentTerm.confirmClose') : t('agentTerm.close')}
                        aria-label={confirming ? t('agentTerm.confirmClose') : t('agentTerm.close')}
                      >
                        {confirming
                          ? <span className="agent-terminals-confirm-label">{t('agentTerm.confirmCloseShort')}</span>
                          : <X size={12} strokeWidth={1.8} aria-hidden="true" />}
                      </button>
                    </li>
                  )
                })}
              </ul>
            </aside>

            <div className="agent-terminals-pane-wrap">
              <div className="agent-terminals-pane-bar">
                <div className="agent-terminals-pane-identity">
                  <span
                    className={`dot ${follow ? 'dot-ok' : 'dot-warn'}`}
                    aria-hidden="true"
                  />
                  <span className="agent-terminals-pane-name">
                    {selectedTerminal?.label || selected || t('agentTerm.selectHint')}
                  </span>
                  {selectedTerminal?.size && (
                    <span className="agent-terminals-pane-size">{selectedTerminal.size}</span>
                  )}
                  <span className="agent-terminals-pane-ro-badge">
                    <Lock size={10} strokeWidth={2.2} aria-hidden="true" />
                    {t('agentTerm.readOnlyBadge')}
                  </span>
                </div>

                <div className="agent-terminals-pane-actions">
                  <button
                    type="button"
                    className={`agent-terminals-action-btn${follow ? ' is-active' : ''}`}
                    onClick={toggleFollow}
                    aria-pressed={follow}
                  >
                    <span className={`agent-terminals-follow-dot${follow ? ' is-live' : ''}`} aria-hidden="true" />
                    {follow ? t('agentTerm.following') : t('agentTerm.follow')}
                  </button>
                  <button
                    type="button"
                    className="agent-terminals-action-btn"
                    onClick={handleCopyOutput}
                    disabled={!outputText}
                    title={t('agentTerm.copyOutput')}
                  >
                    {copied
                      ? <Check size={12} strokeWidth={2} aria-hidden="true" />
                      : <Copy size={12} strokeWidth={1.8} aria-hidden="true" />}
                    {copied ? t('agentTerm.copied') : t('agentTerm.copyOutput')}
                  </button>
                </div>
              </div>

              {output?.flagged && (
                <p className="agent-terminals-flag" role="status">{t('agentTerm.flagged')}</p>
              )}

              <div className="agent-terminals-stage" onKeyDownCapture={handlePaneKeyDown}>
                <div ref={paneRef} className="agent-terminals-pane" />
                {isLoadingInitialOutput && (
                  <div className="agent-terminals-overlay-status" role="status">
                    {t('agentTerm.loading')}
                  </div>
                )}
                {!isLoadingInitialOutput && hasOutputPayload && !outputText && (
                  <div className="agent-terminals-overlay-status" role="status">
                    {t('agentTerm.noOutputYet')}
                  </div>
                )}
                {!follow && (
                  <button
                    type="button"
                    className="agent-terminals-jump-btn"
                    onClick={resumeFollow}
                  >
                    <ArrowDown size={12} strokeWidth={2} aria-hidden="true" />
                    {t('agentTerm.jumpToBottom')}
                  </button>
                )}
              </div>

              <footer className={`agent-terminals-footer${readOnlyNotice ? ' is-alert' : ''}`} role="status" aria-live="polite">
                <Lock size={11} strokeWidth={2} aria-hidden="true" />
                <span>{readOnlyNotice ? t('agentTerm.readOnlyKeyHint') : t('agentTerm.footerHint')}</span>
              </footer>
            </div>
          </div>
        )}
      </div>
    </main>
  )
}
