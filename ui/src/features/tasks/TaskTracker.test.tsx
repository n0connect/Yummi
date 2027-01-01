import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { AgentTask } from '../../entities/types'
import { TaskTracker } from './TaskTracker'

describe('TaskTracker progress-only view', () => {
  it('renders structured records and unmatched plain findings together', () => {
    const task: AgentTask = {
      id: 'task-1',
      session_id: 'session-1',
      goal: 'Test target',
      status: 'completed',
      steps_used: 1,
      step_budget: 2,
      findings: ['Open SSH port', 'Legacy-only observation'],
      finding_records: [
        {
          title: 'Open SSH port',
          verdict: 'verified',
          reason: 'Evidence matched step output.'
        }
      ]
    }

    render(<TaskTracker liveTask={task} onClose={() => {}} />)

    expect(screen.getByText('Open SSH port')).toBeTruthy()
    expect(screen.getByText('Evidence matched step output.')).toBeTruthy()
    expect(screen.getByText('Legacy-only observation')).toBeTruthy()
    expect(screen.getByText('DOĞRULANDI')).toBeTruthy()
    expect(screen.getByText('İDDİA')).toBeTruthy()
  })

  it('shows the auto-approve-on badge while running and lets the operator turn it off, hiding it when terminal', () => {
    const onToggleAutoApprove = vi.fn()
    const runningTask: AgentTask = {
      id: 'task-auto',
      session_id: 'session-1',
      goal: 'Recon target',
      status: 'running',
      steps_used: 3,
      step_budget: 10,
      auto_approve_non_critical: true
    }

    const { rerender } = render(
      <TaskTracker
        liveTask={runningTask}
        onClose={() => {}}
        onToggleAutoApprove={onToggleAutoApprove}
      />
    )

    expect(screen.getByText('Bu görevde düşük/orta risk otomatik onaylanıyor')).toBeTruthy()
    fireEvent.click(screen.getByText('Kapat'))
    expect(onToggleAutoApprove).toHaveBeenCalledWith(false)

    rerender(
      <TaskTracker
        liveTask={{ ...runningTask, status: 'completed' }}
        onClose={() => {}}
        onToggleAutoApprove={onToggleAutoApprove}
      />
    )
    expect(screen.queryByText('Bu görevde düşük/orta risk otomatik onaylanıyor')).toBeNull()
  })

  it('keeps terminal and running specialist branches visible together in the task tree', () => {
    const parent: AgentTask = { id: 'p', session_id: 's', goal: 'Assess target', status: 'running', steps_used: 1, step_budget: 5 }
    const completed: AgentTask = { id: 'c1', parent_task_id: 'p', session_id: 's', goal: 'Map services', status: 'completed', steps_used: 2, step_budget: 2 }
    const running: AgentTask = { id: 'c2', parent_task_id: 'p', session_id: 's', goal: 'Review web app', status: 'running', steps_used: 1, step_budget: 3 }
    render(<TaskTracker liveTask={parent} subTasks={[completed, running]} onClose={() => {}} />)
    expect(screen.getByText('GÖREV AĞACI')).toBeTruthy()
    expect(screen.getByText('Map services')).toBeTruthy()
    expect(screen.getByText('Review web app')).toBeTruthy()
  })

  it('renders no approval gate or pause controls (decisions live exclusively in DecisionCard)', () => {
    const awaitingTask: AgentTask = {
      id: 'task-wait',
      session_id: 'session-1',
      goal: 'Inspect target',
      status: 'awaiting_approval',
      pending_proposal_id: 'prop-1',
      pending_command: 'nmap -sV 10.0.0.5',
      pending_risk: 'medium',
      steps_used: 2,
      step_budget: 10
    }
    const { rerender } = render(<TaskTracker liveTask={awaitingTask} onClose={() => {}} />)
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByText(/nmap -sV/)).toBeNull()

    rerender(
      <TaskTracker
        liveTask={{ ...awaitingTask, status: 'paused', pause_kind: 'step_budget', question: 'Step budget exhausted' }}
        onClose={() => {}}
      />
    )
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByText('+10')).toBeNull()
  })

  it('renders compact card with semantic progress bar, clamped goal title, and live feed preview/empty states', () => {
    const runningTask: AgentTask = {
      id: 'task-compact',
      session_id: 'session-1',
      goal: 'Perform a full authorized penetration test against 198.51.100.10',
      status: 'running',
      steps_used: 2,
      step_budget: 78
    }

    const { rerender } = render(
      <TaskTracker liveTask={runningTask} compact onClose={() => {}} />
    )

    const bar = screen.getByRole('progressbar', { name: 'Görev ilerlemesi' })
    expect(bar.getAttribute('value')).toBe('2')
    expect(bar.getAttribute('max')).toBe('78')
    expect(screen.getByText('2/78 adım')).toBeTruthy()
    expect(screen.getByText(runningTask.goal).getAttribute('title')).toBe(runningTask.goal)
    expect(screen.getByText('Canlı olaylar bekleniyor…')).toBeTruthy()

    rerender(
      <TaskTracker
        liveTask={runningTask}
        compact
        onClose={() => {}}
        activities={[
          {
            id: 'ev-1',
            task_id: 'task-compact',
            session_id: 'session-1',
            kind: 'command',
            summary: 'Initial port scan to discover open services',
            timestamp: 1_700_000_000_000
          }
        ]}
      />
    )

    expect(screen.queryByText('Canlı olaylar bekleniyor…')).toBeNull()
    expect(screen.getAllByText('Initial port scan to discover open services').length).toBeGreaterThanOrEqual(1)
    expect(screen.getAllByText('1 olay').length).toBeGreaterThanOrEqual(1)
  })
})
