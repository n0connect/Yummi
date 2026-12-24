import type { AgentTask } from '../../entities/types'
import { t } from '../../shared/i18n/strings'
import { TaskTracker } from '../tasks/TaskTracker'
import { EgressCard, ThreatCard } from './HoldCards'
import { ProposalList } from './ProposalList'
import type { useExecutionHolds } from './useExecutionHolds'
import type { useOperatorActions } from './useOperatorActions'
import type { Proposals } from './useProposals'
import type { useTasks } from './useTasks'

type OperatorDockProps = {
  actionCount: number
  pendingTasks: AgentTask[]
  tasks: ReturnType<typeof useTasks>
  holds: ReturnType<typeof useExecutionHolds>
  proposals: Proposals
  actions: ReturnType<typeof useOperatorActions>
  isLoading: boolean
}

/** Everything that waits for a decision, in one place above the input line. */
export function OperatorDock({
  actionCount, pendingTasks, tasks, holds, proposals, actions, isLoading
}: OperatorDockProps): JSX.Element {
  return (
    <section className="operator-actions-dock" aria-label={t('assistant.operatorActions')} hidden={actionCount === 0 && !actions.error}>
      {actionCount > 1 && <header className="operator-actions-header" role="status" aria-live="polite">
        <strong>{t('assistant.operatorActions')} <span className="operator-actions-count">{actionCount}</span></strong>
      </header>}
      {actions.error && <div className="operator-actions-error" role="alert">
        <span>{actions.error}</span>
        <button type="button" className="small-button" onClick={actions.clearError} aria-label={t('common.close')}>×</button>
      </div>}
      <div className="operator-actions-list">
        {pendingTasks.map(task => (
          <TaskTracker
            key={`${task.id}:${task.pending_proposal_id ?? task.question ?? task.status}`}
            liveTask={task}
            attentionOnly
            busy={actions.isBusy(task.id)}
            onClose={() => {}}
            onApprove={(pid, approved) => actions.perform(task.id, () => tasks.decide(task.id, pid, approved))}
            onToggleAutoApprove={enable => actions.perform(task.id, () => tasks.autoApprove(task.id, enable))}
            onResume={message => actions.run(task.id, () => tasks.resume(task.id, message))}
            onStop={() => actions.run(task.id, () => tasks.stop(task.id))}
          />
        ))}

        {/* Held commands block the agent, so they are announced at once: assertive. */}
        {holds.egress.length > 0 && (
          <div className="egress-bar" role="alert">
            {holds.egress.map(record => (
              <EgressCard
                key={record.id}
                record={record}
                busy={actions.isBusy(record.id)}
                onDecide={approved => actions.run(record.id, () => holds.resolveEgress(record, approved))}
              />
            ))}
          </div>
        )}
        {holds.threat.length > 0 && (
          <div className="threat-bar" role="alert">
            {holds.threat.map(record => (
              <ThreatCard
                key={record.id}
                record={record}
                busy={actions.isBusy(record.id)}
                onDecide={approved => actions.run(record.id, () => holds.resolveThreat(record, approved))}
              />
            ))}
          </div>
        )}

        {proposals.items.length > 0 && <ProposalList proposals={proposals} isLoading={isLoading} />}
      </div>
    </section>
  )
}
