import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { AgentTask, ExecutionRecord } from '../../entities/types'
import { t } from '../../shared/i18n/strings'
import { ExecutionMessage, TargetFirstLauncher, TaskSummaryMessage, TextMessage } from './MessageRenderers'

describe('ExecutionMessage', () => {
  const baseExecution: ExecutionRecord = {
    id: 'exec-1',
    session_id: 'session-123',
    command: 'nmap -sV -sC -p 1-1000 198.51.100.10',
    status: 'completed',
    output: 'Starting Nmap 7.94SVN\nNmap scan report for 198.51.100.10\nHost is up.'
  }

  it('renders completed command summary row visibly and collapsed by default', () => {
    render(<ExecutionMessage content="" execution={baseExecution} />)

    // The command and status should be visible in the summary
    expect(screen.getByText('nmap -sV -sC -p 1-1000 198.51.100.10')).toBeTruthy()
    const summaryBtn = screen.getByRole('button')
    expect(summaryBtn).toBeTruthy()

    // By default, completed execution output is collapsed
    expect(screen.queryByText(/Starting Nmap 7.94SVN/)).toBeNull()
  })

  it('does not count the final line break of an output as another line', () => {
    render(<ExecutionMessage content="" execution={{ ...baseExecution, output: '2\n' }} />)

    fireEvent.click(screen.getByRole('button'))

    expect(screen.getByText(`1 ${t('assistant.lineCountOne')}`)).toBeTruthy()
  })

  it('toggles detail visibility on click', () => {
    render(<ExecutionMessage content="" execution={baseExecution} />)

    const summaryBtn = screen.getByRole('button')
    expect(screen.queryByText(/Starting Nmap 7.94SVN/)).toBeNull()

    // Click to expand
    fireEvent.click(summaryBtn)
    expect(screen.getByText(/Starting Nmap 7.94SVN/)).toBeTruthy()

    // Click to collapse
    fireEvent.click(summaryBtn)
    expect(screen.queryByText(/Starting Nmap 7.94SVN/)).toBeNull()
  })

  it('toggles detail visibility on Enter and Space keypress', () => {
    render(<ExecutionMessage content="" execution={baseExecution} />)

    const summaryBtn = screen.getByRole('button')

    // Press Enter to expand
    fireEvent.keyDown(summaryBtn, { key: 'Enter' })
    expect(screen.getByText(/Starting Nmap 7.94SVN/)).toBeTruthy()

    // Press Space to collapse
    fireEvent.keyDown(summaryBtn, { key: ' ' })
    expect(screen.queryByText(/Starting Nmap 7.94SVN/)).toBeNull()
  })

  it('renders running execution open by default with live indicator', () => {
    const runningExecution: ExecutionRecord = {
      ...baseExecution,
      id: 'exec-running',
      status: 'running',
      elapsed_secs: 14
    }

    render(
      <ExecutionMessage
        content=""
        execution={runningExecution}
        liveOutput="Connecting to target..."
      />
    )

    // Live output should be rendered without needing a click
    expect(screen.getByText(/Connecting to target.../)).toBeTruthy()
  })
})

describe('TaskSummaryMessage', () => {
  const completedTask: AgentTask = {
    id: 'task-test-1',
    session_id: 'session-123',
    goal: 'Compromise target 198.51.100.10',
    status: 'completed',
    steps_used: 72,
    step_budget: 15,
    summary: 'Successfully compromised target and retrieved user and root flags.',
    findings: [
      'Port 80/tcp: Apache 2.4.49 vulnerable to CVE-2021-41773',
      'user.txt content: user_flag{apache_rce_test}',
      'root.txt content: root_flag{suid_privesc_test}'
    ],
    created_at: 1700000000,
    updated_at: 1700001000
  }

  it('renders completed task summary card with steps, summary, and findings', () => {
    render(
      <TaskSummaryMessage
        task={completedTask}
        content=""
        timestamp={new Date(1700001000 * 1000).toISOString()}
      />
    )

    expect(screen.getByText(/Successfully compromised target/)).toBeTruthy()
    expect(screen.getByText(/72\/15/)).toBeTruthy()
    expect(screen.getByText(/Port 80\/tcp/)).toBeTruthy()
    expect(screen.getByText('user_flag{apache_rce_test}')).toBeTruthy()
    expect(screen.getByText('root_flag{suid_privesc_test}')).toBeTruthy()
    expect(screen.getByText('CVE-2021-41773')).toBeTruthy()
  })

  it('handles flag copy interaction on click', () => {
    render(
      <TaskSummaryMessage
        task={completedTask}
        content=""
        timestamp={new Date(1700001000 * 1000).toISOString()}
      />
    )

    const flagButtons = screen.getAllByRole('button')
    expect(flagButtons.length).toBeGreaterThan(0)
    fireEvent.click(flagButtons[0])
  })

  it('renders failed task summary with error note', () => {
    const failedTask: AgentTask = {
      ...completedTask,
      id: 'task-failed-1',
      status: 'failed',
      last_error: 'Connection timed out while reaching target 198.51.100.10'
    }

    render(
      <TaskSummaryMessage
        task={failedTask}
        content=""
        timestamp={new Date(1700001000 * 1000).toISOString()}
      />
    )

    expect(screen.getByText(/Connection timed out/)).toBeTruthy()
  })
})

describe('TargetFirstLauncher', () => {
  it('renders with no mode selected by default and allows toggling', () => {
    let launchedGoal = ''
    render(<TargetFirstLauncher onLaunch={(g) => { launchedGoal = g }} />)

    const buttons = screen.getAllByRole('radio')
    expect(buttons.length).toBe(2)

    // Neither button should be active/selected by default
    expect(buttons[0].getAttribute('aria-checked')).toBe('false')
    expect(buttons[0].classList.contains('is-active')).toBe(false)
    expect(buttons[1].getAttribute('aria-checked')).toBe('false')
    expect(buttons[1].classList.contains('is-active')).toBe(false)

    // Clicking Bug Bounty selects it
    fireEvent.click(buttons[0])
    expect(buttons[0].getAttribute('aria-checked')).toBe('true')
    expect(buttons[0].classList.contains('is-active')).toBe(true)
    expect(buttons[1].getAttribute('aria-checked')).toBe('false')

    // Clicking Bug Bounty again deselects it
    fireEvent.click(buttons[0])
    expect(buttons[0].getAttribute('aria-checked')).toBe('false')
    expect(buttons[0].classList.contains('is-active')).toBe(false)

    // Launching with no mode selected uses general goal
    const input = screen.getByRole('textbox')
    fireEvent.change(input, { target: { value: 'target.local' } })
    const startBtn = screen.getByRole('button', { name: /Başlat|Start/ })
    fireEvent.click(startBtn)
    expect(launchedGoal).toContain('target.local')

    // Selecting Web Pentest and launching uses specialized goal
    fireEvent.click(buttons[1])
    expect(buttons[1].getAttribute('aria-checked')).toBe('true')
    expect(buttons[1].classList.contains('is-active')).toBe(true)
    fireEvent.click(startBtn)
    expect(launchedGoal).toContain('target.local')
    expect(launchedGoal).toContain('web pentest')
  })
})

describe('TextMessage', () => {
  const ts = new Date(1700001000 * 1000).toISOString()

  it('preserves user and system messages as literal text without markdown or sanitization mangling', () => {
    const { container } = render(
      <>
        <TextMessage role="user" content="run `nmap -sV` on **10.0.0.1** #note" timestamp={ts} />
        <TextMessage role="system" content="Notice: _literal_ [link](https://example.com)" timestamp={ts} />
      </>
    )

    expect(screen.getByText('run `nmap -sV` on **10.0.0.1** #note')).toBeTruthy()
    expect(screen.getByText('Notice: _literal_ [link](https://example.com)')).toBeTruthy()
    expect(container.querySelector('a')).toBeNull()
    expect(container.querySelector('strong')).toBeNull()
  })

  it('sanitizes assistant think blocks and handles empty content', () => {
    render(
      <>
        <TextMessage role="assistant" content="<think>secret reasoning</think>Scan finished cleanly." timestamp={ts} />
        <TextMessage role="assistant" content="" timestamp={ts} />
      </>
    )

    expect(screen.queryByText(/secret reasoning/)).toBeNull()
    expect(screen.getByText(/Scan finished cleanly\./)).toBeTruthy()
  })

  it('renders GFM markdown structure for assistant replies', () => {
    const md = [
      '## Findings',
      '',
      '- Exposed **admin** panel',
      '',
      '| Port | Service |',
      '| --- | --- |',
      '| 80 | http |',
      '',
      '```bash',
      'nmap -sV 10.0.0.1',
      '```',
      '',
      '[Docs](https://example.com/docs)'
    ].join('\n')

    const { container } = render(<TextMessage role="assistant" content={md} timestamp={ts} />)

    expect(container.querySelector('h2')?.textContent).toBe('Findings')
    expect(container.querySelector('li strong')?.textContent).toBe('admin')
    expect(container.querySelectorAll('table th').length).toBe(2)
    expect(container.querySelector('pre code')?.textContent).toContain('nmap -sV 10.0.0.1')
    const link = container.querySelector('a')
    expect(link?.getAttribute('href')).toBe('https://example.com/docs')
    expect(link?.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('blocks markdown images, raw HTML, and javascript/data URLs in hostile input', () => {
    const hostile = [
      '![beacon](https://attacker.invalid/pixel.png)',
      '<script>window.__xss = 1</script>',
      '<img src="https://attacker.invalid/x.png" onerror="alert(1)" />',
      '<iframe src="https://attacker.invalid"></iframe>',
      '[click me](javascript:alert(1))',
      '[data link](data:text/html,<script>alert(1)</script>)',
      '[proto-rel](//attacker.invalid/evil)'
    ].join('\n\n')

    const { container } = render(<TextMessage role="assistant" content={hostile} timestamp={ts} />)

    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('script')).toBeNull()
    expect(container.querySelector('iframe')).toBeNull()
    expect(container.querySelectorAll('a').length).toBe(0)
    expect(container.textContent).toContain('click me')
  })
})

