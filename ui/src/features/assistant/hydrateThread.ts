import type { ActivityEvent, AgentTask, ExecutionRecord, ServerChatMessage } from '../../entities/types'
import { presentActivity } from '../../shared/lib/activityPresentation'
import { freshWelcome, nextId, rebuildMessages, sortHydratedMessages, TERMINAL } from './messageStorage'
import type { Message } from './messageTypes'

export type SessionHistory = {
  rows: ServerChatMessage[]
  activities: ActivityEvent[]
  /** Newest first, as the server sends them. */
  executions: ExecutionRecord[]
  tasks: AgentTask[]
}

const isoFromSeconds = (seconds?: number): string => new Date((seconds ?? 0) * 1000).toISOString()

export function executionMessage(record: ExecutionRecord, timestamp: string): Message {
  return { id: nextId(), role: 'execution', content: record.output || record.error || '', timestamp, execution: record }
}

/** The closing card of a task. Its id is derived, so that a later event replaces it. */
export function summaryMessage(task: AgentTask): Message {
  return {
    id: `task-summary-${task.id}`,
    role: 'task_summary',
    content: task.summary || '',
    taskID: task.id,
    task,
    timestamp: isoFromSeconds(task.updated_at ?? task.created_at)
  }
}

const hasResult = (task: AgentTask): boolean =>
  TERMINAL.has(task.status) && Boolean(task.summary || task.findings?.length || task.last_error)

function taskMessages(task: AgentTask): Message[] {
  const card: Message = {
    id: `task-${task.id}`,
    role: 'task',
    content: task.goal,
    taskID: task.id,
    task,
    timestamp: isoFromSeconds(task.created_at)
  }
  return hasResult(task) ? [card, summaryMessage(task)] : [card]
}

// The agent's own narration ("[YUMMI] ..." rationale lines) is built live from
// command activity events. A page opened after the task started never receives
// those, so the same lines are rebuilt from the persisted activity history.
function narrationMessage(event: ActivityEvent): Message[] {
  const { summary } = presentActivity(event)
  if (!summary) return []
  return [{
    id: nextId(),
    role: 'assistant',
    content: summary,
    timestamp: new Date(event.timestamp > 1e11 ? event.timestamp : event.timestamp * 1000).toISOString(),
    activity: event
  }]
}

/**
 * Merges a session's stored history into one chronological thread. Ties within a
 * second are resolved by rank, see sortHydratedMessages.
 */
export function hydrateThread({ rows, activities, executions, tasks }: SessionHistory): Message[] {
  // The summary card already shows a task's closing words.
  const summaries = new Set(tasks.map(task => task.summary?.trim()).filter(Boolean))
  const turns = rows.filter(row => !(row.role === 'assistant' && summaries.has(row.content?.trim())))
  const rootTasks = tasks.filter(task => !task.parent_task_id)
  const items = [
    ...(turns.length > 0 ? rebuildMessages(turns) : []),
    ...rootTasks.flatMap(taskMessages),
    ...[...executions].reverse().map(record => executionMessage(record, isoFromSeconds(record.created_at))),
    ...activities.filter(event => event.kind === 'command').flatMap(narrationMessage)
  ]
  return items.length === 0 ? [freshWelcome()] : sortHydratedMessages(items)
}
