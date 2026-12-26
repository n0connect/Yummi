import type {
  ActivityEvent,
  AgentTask,
  PlanStep,
  TaskStatus
} from '../../entities/types'
import { presentActivity } from '../../shared/lib/activityPresentation'
import { sanitizeOperatorText } from '../../shared/lib/operatorText'
import { t } from '../../shared/i18n/strings'
import './TaskTracker.css'
import { Button } from '../../shared/components/Button'

const STATUS_LABEL: Record<string, string> = {
  planning: t('taskTracker.status.planning'),
  planned: t('taskTracker.status.planned'),
  running: t('taskTracker.status.running'),
  awaiting_approval: t('taskTracker.status.awaiting_approval'),
  paused: t('taskTracker.status.paused'),
  completed: t('taskTracker.status.completed'),
  failed: t('taskTracker.status.failed'),
  stopped: t('taskTracker.status.stopped'),
  interrupted: t('taskTracker.status.interrupted')
}

const isTerminal = (s: TaskStatus) =>
  ['completed', 'failed', 'stopped', 'interrupted'].includes(s)

// A finding's verdict is computed server-side against the plan step's real
// recorded output (see FindingRecord in entities/types.ts) — never a bare
// model assertion, so the badge text says so rather than echoing "found".
const VERDICT_LABEL: Record<string, string> = {
  verified: t('taskTracker.verdict.verified'),
  unsupported: t('taskTracker.verdict.unsupported'),
  candidate: t('taskTracker.verdict.candidate')
}

function stepGlyph(status: string): { icon: string; cls: string } {
  switch (status) {
    case 'done':
      return { icon: '✓', cls: 'done' }
    case 'running':
      return { icon: '◆', cls: 'running' }
    case 'failed':
      return { icon: '✕', cls: 'failed' }
    case 'skipped':
      return { icon: '–', cls: 'skipped' }
    default:
      return { icon: '○', cls: 'pending' }
  }
}

const STEP_STATUS_LABEL: Record<string, string> = {
  done: t('taskTracker.stepStatus.done'),
  running: t('taskTracker.stepStatus.running'),
  failed: t('taskTracker.stepStatus.failed'),
  skipped: t('taskTracker.stepStatus.skipped'),
  pending: t('taskTracker.stepStatus.pending')
}

function PlanTimeline({ plan }: { plan: PlanStep[] }): JSX.Element {
  return (
    <ol className="tt-timeline">
      {plan.map((step) => {
        const g = stepGlyph(step.status)
        return (
          <li key={step.id} className={`tt-step tt-step-${g.cls}`}>
            <span
              className={`tt-step-marker ${g.cls === 'running' ? 'pulse' : ''}`}
              aria-label={STEP_STATUS_LABEL[g.cls] ?? g.cls}
            >
              {g.icon}
            </span>
            <div className="tt-step-body">
              <span className="tt-step-desc">
                {sanitizeOperatorText(step.description, t('taskTracker.defaultStepDesc'))}
              </span>
              {step.status === 'failed' ? (
                <span className="tt-step-error">{t('taskTracker.stepFailed')}</span>
              ) : (
                step.result && (
                  <span className="tt-step-result">{t('taskTracker.stepResultSaved')}</span>
                )
              )}
            </div>
          </li>
        )
      })}
    </ol>
  )
}

function LiveActivityFeed({
  activities
}: {
  activities: ActivityEvent[]
}): JSX.Element | null {
  if (activities.length === 0) return null
  return (
    <section className="tt-live-feed" aria-label={t('taskTracker.liveFeedAriaLabel')}>
      <div className="tt-live-head">
        <span>{t('taskTracker.liveFeedTitle')}</span>
        <span>{activities.length} {t('taskTracker.eventCountSuffix')}</span>
      </div>
      <ol className="tt-live-list" aria-live="polite" aria-relevant="additions">
        {activities.slice(-8).map((ev) => {
          const visible = presentActivity(ev)
          return (
            <li key={ev.id} className={`tt-live-event tt-live-${ev.kind}`}>
              <span className="tt-live-dot" aria-hidden="true" />
              <div>
                <span className="tt-live-label">{visible.label}</span>
                <span className="tt-live-summary">{visible.summary}</span>
              </div>
              <time>
                {new Date(ev.timestamp).toLocaleTimeString([], {
                  hour: '2-digit',
                  minute: '2-digit',
                  second: '2-digit'
                })}
              </time>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

function SubTaskTree({ tasks }: { tasks: AgentTask[] }): JSX.Element | null {
  if (tasks.length === 0) return null
  return (
    <section className="tt-task-tree" aria-labelledby="tt-task-tree-title">
      <div className="tt-task-tree-head">
        <span id="tt-task-tree-title">{t('taskTracker.taskTreeTitle')}</span>
        <span>{tasks.length} {t('taskTracker.childCountSuffix')}</span>
      </div>
      <ol>
        {tasks
          .slice()
          .sort((a, b) => (a.created_at ?? 0) - (b.created_at ?? 0))
          .map((child) => (
            <li key={child.id} className={`tt-task-node tt-task-node-${child.status}`}>
              <span className="tt-task-branch" aria-hidden="true">└</span>
              <span className="tt-task-node-copy">
                <span>{sanitizeOperatorText(child.goal, t('taskTracker.defaultGoal'))}</span>
                <span className="tt-task-node-meta">
                  {STATUS_LABEL[child.status] ?? child.status} · {child.steps_used}/{child.step_budget}
                </span>
              </span>
            </li>
          ))}
      </ol>
    </section>
  )
}

type Props = {
  liveTask: AgentTask
  onClose: () => void
  onStop?: () => void
  activities?: ActivityEvent[]
  subTasks?: AgentTask[]
  onToggleAutoApprove?: (enable: boolean) => void | Promise<void>
  compact?: boolean
}

/**
 * Progress-only view of an autonomous agent task (plan timeline, live activity,
 * specialist sub-task tree, findings). All operator decisions (command/output
 * approvals, questions, step budget) live in DecisionCard via useDecisions.
 */
export function TaskTracker({
  liveTask: task,
  onClose,
  onStop,
  activities = [],
  subTasks = [],
  onToggleAutoApprove,
  compact = false
}: Props): JSX.Element {
  const pct =
    task.step_budget > 0 ? Math.min(100, (task.steps_used / task.step_budget) * 100) : 0
  const terminal = isTerminal(task.status)
  const recordTitles = new Set(
    (task.finding_records ?? []).map((record) =>
      sanitizeOperatorText(record.title).trim().toLowerCase()
    )
  )
  const unmatchedFindings = (task.findings ?? []).filter(
    (finding) =>
      !recordTitles.has(
        sanitizeOperatorText(finding).trim().toLowerCase()
      )
  )
  const hasFindings =
    (task.finding_records?.length ?? 0) > 0 || unmatchedFindings.length > 0

  return (
    <div className={`tt-card tt-status-${task.status}`}>
      <header className="tt-header">
        <div className="tt-header-main">
          <span className={`tt-pill tt-pill-${task.status}`} role="status" aria-live="polite">
            {!terminal && <span className="tt-pulse" aria-hidden="true">●</span>}
            {STATUS_LABEL[task.status] ?? task.status}
          </span>
          <span className="tt-goal">
            {sanitizeOperatorText(task.goal, t('taskTracker.defaultGoal'))}
          </span>
        </div>
        {terminal && (
          <button className="tt-x" onClick={onClose} title={t('taskTracker.closeTitle')} aria-label={t('taskTracker.closeTitle')}>
            ✕
          </button>
        )}
      </header>

      {!terminal && task.auto_approve_non_critical && onToggleAutoApprove && (
        <div className="tt-auto-approve-badge">
          <span>{t('taskTracker.autoApproveOnBadge')}</span>
          <Button kind="plain" onClick={() => onToggleAutoApprove(false)}>
            {t('taskTracker.autoApproveTurnOff')}
          </Button>
        </div>
      )}

      <div className="tt-progress">
        <div className="tt-progress-bar" style={{ width: `${pct}%` }} />
        <span className="tt-progress-label">
          {task.steps_used}/{task.step_budget} {t('taskTracker.stepsUsedSuffix')}
        </span>
      </div>

      {compact ? (
        <details className="tt-history-details">
          <summary>{t('taskTracker.liveFeedTitle')}</summary>
          {task.plan && task.plan.length > 0 && <PlanTimeline plan={task.plan} />}
          <LiveActivityFeed activities={activities} />
          <SubTaskTree tasks={subTasks} />
        </details>
      ) : (
        <>
          {task.plan && task.plan.length > 0 && <PlanTimeline plan={task.plan} />}
          <LiveActivityFeed activities={activities} />
          <SubTaskTree tasks={subTasks} />
        </>
      )}

      {onStop && !terminal && (task.status === 'running' || task.status === 'planning') && (
        <div className="tt-actions tt-actions-end">
          <Button onClick={onStop}>
            {t('taskTracker.stop')}
          </Button>
        </div>
      )}

      {terminal && (
        <div className="tt-summary">
          {task.summary && (
            <p className="tt-summary-text">{sanitizeOperatorText(task.summary)}</p>
          )}
          {hasFindings && (
            <ul className="tt-findings">
              {(task.finding_records ?? []).map((r, i) => (
                <li
                  key={`record-${i}`}
                  className={`tt-finding tt-finding-${r.verdict}`}
                >
                  <span
                    className={`tt-finding-badge tt-finding-badge-${r.verdict}`}
                  >
                    {VERDICT_LABEL[r.verdict] ?? t('taskTracker.verdict.candidate')}
                  </span>
                  <span className="tt-finding-copy">
                    <span className="tt-finding-text">
                      {sanitizeOperatorText(r.title, t('taskTracker.defaultFindingRecorded'))}
                    </span>
                    {r.reason && (
                      <span className="tt-finding-reason">
                        {sanitizeOperatorText(r.reason)}
                      </span>
                    )}
                  </span>
                </li>
              ))}
              {unmatchedFindings.map((f, i) => (
                <li
                  key={`legacy-${i}`}
                  className={`tt-finding tt-finding-candidate`}
                >
                  <span className="tt-finding-badge tt-finding-badge-candidate">
                    {t('taskTracker.verdict.candidate')}
                  </span>
                  <span className="tt-finding-text">
                    {sanitizeOperatorText(f, t('taskTracker.defaultFindingRecorded'))}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
