import { act, fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import type { ExecutionRecord } from '../../entities/types'
import { t } from '../../shared/i18n/strings'
import { MessageThread } from './MessageThread'
import { useTasks } from './useTasks'
import { useThread } from './useThread'

const noop = () => {}

function makeExec(id: string, command: string): ExecutionRecord {
  return { id, session_id: 's1', command, status: 'completed', output: 'ok', created_at: 100 } as ExecutionRecord
}

// The thread on its real hooks; the test feeds it the way live events do.
let thread: ReturnType<typeof useThread>
function Conversation(): JSX.Element {
  thread = useThread()
  const tasks = useTasks({
    sessionID: 's1', isCurrent: () => true, append: thread.append, showSummary: thread.upsertSummary, notify: noop
  })
  return (
    <MessageThread
      sessionID="s1"
      thread={thread}
      tasks={tasks}
      streamingText={null}
      isFresh={false}
      onUsePrompt={noop}
      launchMode={null}
      onLaunchMode={noop}
      onCancelExecution={noop}
    />
  )
}

// jsdom has no layout: the sizes a browser would measure are set by hand.
function setHeights(el: HTMLElement, scrollHeight: number, clientHeight = 500) {
  Object.defineProperty(el, 'scrollHeight', { configurable: true, value: scrollHeight })
  Object.defineProperty(el, 'clientHeight', { configurable: true, value: clientHeight })
}

function scrollTo(el: HTMLElement, top: number) {
  el.scrollTop = top
  fireEvent.scroll(el)
}

const jumpButton = () => screen.queryByRole('button', { name: t('assistant.followLatest') })

describe('MessageThread auto-scroll', () => {
  let log: HTMLElement

  beforeEach(() => {
    localStorage.clear()
    render(<Conversation />)
    log = screen.getByRole('log')
    act(() => thread.upsertExecution(makeExec('e1', 'nmap 10.0.0.1')))
    setHeights(log, 1500)
    scrollTo(log, 1000)
  })

  it('stays at the end as a new command arrives and its live output grows', () => {
    setHeights(log, 1800)
    act(() => thread.upsertExecution(makeExec('e2', 'curl http://10.0.0.1')))
    expect(log.scrollTop).toBe(1800)
    expect(thread.openExecutionID).toBe('e2')

    setHeights(log, 2000)
    act(() => thread.appendOutput({ ...makeExec('e2', 'curl http://10.0.0.1'), output_chunk: 'HTTP/1.1 200 OK' }))
    expect(log.scrollTop).toBe(2000)
    expect(jumpButton()).toBeNull()
  })

  it('leaves the operator alone after scrolling up, and follows again after the jump button', () => {
    fireEvent.wheel(log, { deltaY: -120 })
    scrollTo(log, 300)

    act(() => thread.upsertExecution(makeExec('e2', 'curl http://10.0.0.1')))
    expect(log.scrollTop).toBe(300)

    fireEvent.click(jumpButton() as HTMLElement)
    expect(jumpButton()).toBeNull()
    expect(log.scrollTop).toBe(1500)

    setHeights(log, 2100)
    act(() => thread.append({ role: 'assistant', content: 'Done' }))
    expect(log.scrollTop).toBe(2100)
  })
})
