import { t, type StringKey } from '../../shared/i18n/strings'
import type { TurnStatus } from './useChatTurn'

const LABELS: Record<TurnStatus['kind'], StringKey> = {
  done: 'assistant.turnStatusDone',
  stopped: 'assistant.turnStatusStopped',
  error: 'assistant.turnStatusError'
}

/**
 * How the last turn ended. Small on purpose, but always there once a turn is over,
 * whichever way: it answers "did anything happen after that".
 */
export function TurnStatusLine({ status }: { status: TurnStatus }): JSX.Element {
  const tokens = status.tokens >= 1000 ? `${(status.tokens / 1000).toFixed(1)}k` : status.tokens
  return (
    <span className={`chat-turn-status chat-turn-status-${status.kind}`}>
      {t(LABELS[status.kind])}{status.exact ? ' · ' : ' · ~'}{tokens}{' '}
      {t(status.exact ? 'assistant.turnStatusTokensCounted' : 'assistant.turnStatusTokensSuffix')}
    </span>
  )
}
