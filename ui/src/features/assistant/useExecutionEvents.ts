import { useCallback } from 'react'
import type { ExecutionRecord } from '../../entities/types'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { chatApi } from './chatApi'
import type { useThread } from './useThread'

const FINISHED = new Set(['completed', 'failed', 'canceled'])
const HELD = new Set(['awaiting_egress_approval', 'awaiting_threat_approval'])

type UseExecutionEventsInput = {
  sessionID: string
  thread: Pick<ReturnType<typeof useThread>, 'append' | 'upsertExecution' | 'appendOutput' | 'dropOutput'>
  onDecisionNeeded: () => void
  analyze: (record: ExecutionRecord) => Promise<void>
}

/** Routes the lifecycle events of commands, and cancels a command. */
export function useExecutionEvents({ sessionID, thread, onDecisionNeeded, analyze }: UseExecutionEventsInput) {
  const { append, upsertExecution, appendOutput, dropOutput } = thread

  const onExecution = useCallback((record: ExecutionRecord) => {
    if (record.session_id !== sessionID) return
    if (record.output_chunk) {
      appendOutput(record) // a fragment of a running command, no change of state
      return
    }
    upsertExecution(record)
    if (HELD.has(record.status)) {
      onDecisionNeeded()
      return // nothing goes on before the operator has decided
    }
    if (!FINISHED.has(record.status)) return
    dropOutput(record.id)
    void analyze(record)
  }, [sessionID, upsertExecution, appendOutput, dropOutput, onDecisionNeeded, analyze])

  // For a command outside an agent task, which has no task to stop. The returned
  // record takes the same way as one from the event stream.
  const cancel = useCallback(async (executionID: string) => {
    try {
      upsertExecution(await chatApi.cancelExecution(executionID))
    } catch (err) {
      logger.failure('cancel command', err)
      append({ role: 'system', content: `${t('assistant.executionCancelFailed')} ${describeError(err)}` })
    }
  }, [upsertExecution, append])

  return { onExecution, cancel }
}
