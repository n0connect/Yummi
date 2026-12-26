import { act, render, renderHook, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Toast, useToast } from './Toast'

describe('Toast', () => {
  afterEach(() => vi.useRealTimers())

  it('announces the note as a status', () => {
    render(<Toast note={{ text: 'Copied', id: 1 }} />)
    expect(screen.getByRole('status').textContent).toBe('Copied')
  })

  it('clears the note after a moment', () => {
    vi.useFakeTimers()
    const { result } = renderHook(useToast)
    act(() => result.current.notify('Copied'))
    expect(result.current.note?.text).toBe('Copied')
    act(() => { vi.advanceTimersByTime(3_000) })
    expect(result.current.note?.text).toBe('')
  })
})
