import { Globe } from 'lucide-react'
import { t } from '../../shared/i18n/strings'
import type { WebSearch } from './useAgentSettings'

/** The operator's switch for web research, at the foot of the chat. */
export function WebSearchToggle({ webSearch, disabled }: { webSearch: WebSearch; disabled: boolean }): JSX.Element {
  const label = webSearch.enabled ? t('assistant.webSearchActive') : t('assistant.webSearchInactive')
  return (
    <button
      type="button"
      className={`btn-web-search ${webSearch.enabled ? 'active' : ''}`}
      disabled={webSearch.updating || disabled}
      aria-busy={webSearch.updating}
      onClick={() => void webSearch.toggle()}
      title={label}
      aria-label={label}
      aria-pressed={webSearch.enabled}
    >
      <Globe size={12} strokeWidth={2} aria-hidden="true" />
      <span className="btn-web-search-badge">{t('assistant.webSearchBadge')}</span>
    </button>
  )
}
