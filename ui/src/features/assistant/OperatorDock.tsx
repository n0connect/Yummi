import { useEffect, useRef } from 'react'
import { t } from '../../shared/i18n/strings'
import { DecisionCard } from '../decisions/DecisionCard'
import type { DecisionsState } from '../decisions/useDecisions'

type OperatorDockProps = {
  decisions: DecisionsState
}

/** One decision card at a time above the input line, backed by useDecisions. */
export function OperatorDock({ decisions }: OperatorDockProps): JSX.Element {
  const { index, current, count, prev, next, resolving, error, clearError, resolve, copy } = decisions
  const lastShownID = useRef<string | null>(null)
  const replaced = current !== null && lastShownID.current !== null && lastShownID.current !== current.id

  useEffect(() => {
    lastShownID.current = current?.id ?? null
  }, [current?.id])

  return (
    <section
      className="operator-actions-dock"
      aria-label={t('assistant.operatorActions')}
      hidden={!current && !error}
    >
      {error && (
        <div className="operator-actions-error" role="alert">
          <span>{error}</span>
          <button
            type="button"
            className="small-button"
            onClick={clearError}
            aria-label={t('common.close')}
          >
            ×
          </button>
        </div>
      )}
      {current && (
        <DecisionCard
          key={current.id}
          decision={current}
          position={index + 1}
          total={count}
          busy={resolving}
          replaced={replaced}
          onPrev={prev}
          onNext={next}
          onResolve={(choice, reason) => resolve(current, choice, reason)}
          onCopy={() => copy(current)}
        />
      )}
    </section>
  )
}
