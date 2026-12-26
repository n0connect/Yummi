import { t } from '../../shared/i18n/strings'
import { DecisionCard } from '../decisions/DecisionCard'
import type { DecisionsState } from '../decisions/useDecisions'

type OperatorDockProps = {
  decisions: DecisionsState
}

/** One decision card at a time above the input line, backed by useDecisions. */
export function OperatorDock({ decisions }: OperatorDockProps): JSX.Element {
  const { current, count, resolving, error, clearError, resolve, copy } = decisions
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
          decision={current}
          total={count}
          busy={resolving}
          onResolve={(choice, reason) => resolve(current, choice, reason)}
          onCopy={() => copy(current)}
        />
      )}
    </section>
  )
}
