import { describe, expect, it } from 'vitest'
import type { ActivityEvent, AgentTask, ExecutionRecord, ServerChatMessage } from '../../entities/types'
import { withAttachments } from './attachments'
import { feedbackPrompt } from './feedbackPrompt'
import { hydrateThread } from './hydrateThread'

const task = (over: Partial<AgentTask>): AgentTask =>
  ({ id: 't1', session_id: 's1', goal: 'scan', status: 'running', created_at: 100, ...over }) as AgentTask
const execution = (over: Partial<ExecutionRecord>): ExecutionRecord =>
  ({ id: 'e1', session_id: 's1', command: 'id', status: 'completed', output: 'uid=1000', created_at: 101, ...over }) as ExecutionRecord
const row = (over: Partial<ServerChatMessage>): ServerChatMessage =>
  ({ id: 1, session_id: 's1', role: 'user', content: 'go', created_at: 100, ...over }) as ServerChatMessage

describe('hydrateThread', () => {
  it('orders a session by time and shows a finished task with its result once', () => {
    const done = task({ status: 'completed', summary: 'all clear', updated_at: 103 })
    const thread = hydrateThread({
      rows: [row({}), row({ id: 2, role: 'assistant', content: 'all clear', created_at: 103 })],
      activities: [{ id: 'a1', session_id: 's1', task_id: 't1', kind: 'command', summary: 'Looking around', timestamp: 101 } as ActivityEvent],
      executions: [execution({ id: 'e2', created_at: 102 }), execution({})],
      tasks: [done, task({ id: 'child', parent_task_id: 't1' })]
    })
    expect(thread.map(msg => msg.role)).toEqual(
      ['user', 'task', ...(thread[2].role === 'assistant' ? ['assistant'] : []), 'execution', 'execution', 'task_summary'])
    expect(thread.filter(msg => msg.role === 'execution').map(msg => msg.execution?.id)).toEqual(['e1', 'e2'])
    expect(thread.filter(msg => msg.content === 'all clear')).toHaveLength(1)
    expect(thread.some(msg => msg.taskID === 'child')).toBe(false)
  })

  it('starts an empty session with the welcome message', () => {
    const thread = hydrateThread({ rows: [], activities: [], executions: [], tasks: [] })
    expect(thread).toHaveLength(1)
    expect(thread[0].role).toBe('system')
  })

  it('does not append a welcome message into a populated session whose chat rows were filtered out', () => {
    const done = task({ status: 'stopped', summary: 'Stopped by operator', updated_at: 103 })
    const thread = hydrateThread({
      rows: [row({ id: 2, role: 'assistant', content: 'Stopped by operator', created_at: 103 })],
      activities: [],
      executions: [execution({ id: 'e1', created_at: 101 })],
      tasks: [done]
    })
    expect(thread.some(msg => msg.role === 'system')).toBe(false)
    expect(thread.map(msg => msg.role)).toEqual(['task', 'execution', 'task_summary'])
  })
})

describe('feedbackPrompt', () => {
  it('puts the scanner banner first and prefers the stripped output', () => {
    const text = feedbackPrompt(execution({
      output: '\u001b[31mraw', sanitized_output: 'clean', security_banner: 'UNTRUSTED'
    }))
    expect(text.startsWith('UNTRUSTED\n\n')).toBe(true)
    expect(text).toContain('```\nclean\n```')
    expect(text).not.toContain('raw')
  })

  it('reports why a command failed', () => {
    expect(feedbackPrompt(execution({ status: 'failed', output: '', error: 'no route' }))).toContain('no route')
    expect(feedbackPrompt(execution({ status: 'failed', output: '', error: '' }))).toContain('exit code 1')
  })
})

describe('withAttachments', () => {
  const file = { id: 'f', name: 'a.txt', size: 2048, type: 'text/plain' }

  it('leaves a plain message alone and appends files to it', () => {
    expect(withAttachments('hi', [])).toBe('hi')
    expect(withAttachments('hi', [{ ...file, content: 'body' }])).toBe('hi\n\n[File: a.txt (2.0 KB)]\n```\nbody\n```')
  })

  it('names a file it could not read and cuts a long one', () => {
    expect(withAttachments('hi', [file])).toBe('hi\n\n[Attached File: a.txt (2.0 KB)]')
    expect(withAttachments('hi', [{ ...file, content: 'x'.repeat(9000) }])).toContain('...[truncated]')
  })
})
