import { useState } from 'react'
import { TerminalPanel } from '../../features/terminal/TerminalPanel'
import { BriefingPanel } from '../../features/operator/BriefingPanel'
import { SessionContextBadge } from '../../shared/lib/SessionContextBadge'
import './TerminalPage.css'
import { t } from '../../shared/i18n/strings'
import { readStored, writeStored } from '../../shared/lib/storage'
import { Button } from '../../shared/components/Button'

const BRIEFING_KEY = 'yummi:terminal:briefing'

// The operator's manual workbench: they drive on the left (a real shell into
// the sandbox), and Yummi's accumulated knowledge serves them on the right
// (the operator briefing). This is the surface where "operator drives, AI
// assists" is literal — the human runs commands by hand and pulls what Yummi
// already knows on demand, rather than asking an agent to act for them.
export function TerminalPage(): JSX.Element {
  const [briefingOpen, setBriefingOpen] = useState(() => readStored(BRIEFING_KEY) !== 'hidden')
  const toggleBriefing = () => {
    const next = !briefingOpen
    setBriefingOpen(next)
    writeStored(BRIEFING_KEY, next ? 'shown' : 'hidden')
  }
  return (
    <main className={`page-wrap workbench ${briefingOpen ? '' : 'workbench-wide'}`}>
      <div className="page-card workbench-terminal">
        <div className="workbench-session-strip">
          <span className="workbench-session-context"><SessionContextBadge /><span>{t('terminal.sharedSession')}</span></span>
          <Button aria-expanded={briefingOpen} aria-controls="operator-briefing" onClick={toggleBriefing}>{briefingOpen ? t('terminal.hideBriefing') : t('terminal.showBriefing')}</Button>
        </div>
        <TerminalPanel />
      </div>
      <div className="workbench-briefing" id="operator-briefing" hidden={!briefingOpen}>
        <BriefingPanel />
      </div>
    </main>
  )
}
