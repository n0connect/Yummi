import { Terminal } from '@xterm/xterm'
import { describe, expect, it } from 'vitest'
import { syncTerminalOutput, watchViewport, type RenderedTerminalState } from './terminalSync'

function makeLines(start: number, count: number): string {
  return Array.from({ length: count }, (_, i) => `line-${start + i}`).join('\n') + '\n'
}

function syncAsync(
  term: Terminal,
  prev: RenderedTerminalState | null,
  id: string,
  text: string,
  follow: boolean
): Promise<RenderedTerminalState> {
  return new Promise(resolve => {
    const nextState = syncTerminalOutput(term, prev, id, text, follow, () => resolve(nextState))
  })
}

function openTerm(): { term: Terminal; cleanup: () => Promise<void> } {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const term = new Terminal({ cols: 80, rows: 24, convertEol: true, disableStdin: true, scrollback: 5000 })
  term.open(host)
  return {
    term,
    cleanup: async () => {
      // Flush xterm's queued Viewport.syncScrollArea animation frame before dispose().
      await new Promise(resolve => requestAnimationFrame(() => resolve(undefined)))
      term.dispose()
      host.remove()
    },
  }
}

describe('B7 syncTerminalOutput scroll preservation', () => {
  it('preserves operator scroll position when follow is off and new lines arrive', async () => {
    const { term, cleanup } = openTerm()
    try {
      const initial = makeLines(0, 200)
      const state = await syncAsync(term, null, 't1', initial, true)
      expect(term.buffer.active.viewportY).toBe(term.buffer.active.baseY)

      // Operator disables follow and scrolls back to line 50.
      term.scrollToLine(50)
      expect(term.buffer.active.viewportY).toBe(50)

      // New lines append at the bottom.
      const updated = makeLines(0, 220)
      await syncAsync(term, state, 't1', updated, false)
      expect(term.buffer.active.viewportY).toBe(50)
      expect(term.buffer.active.getLine(50)?.translateToString(true)).toBe('line-50')
    } finally {
      await cleanup()
    }
  })

  it('tracks the same content or clamps to the nearest valid line when output shifts or shrinks from the top', async () => {
    const { term, cleanup } = openTerm()
    try {
      let state = await syncAsync(term, null, 't1', makeLines(0, 200), true)

      // Operator is reading at line 50 ("line-50").
      term.scrollToLine(50)
      expect(term.buffer.active.viewportY).toBe(50)

      // 10 lines drop from the top while 10 new lines arrive at the bottom.
      state = await syncAsync(term, state, 't1', makeLines(10, 200), false)
      expect(term.buffer.active.viewportY).toBe(40)
      expect(term.buffer.active.getLine(40)?.translateToString(true)).toBe('line-50')

      // 60 more lines drop from the top so "line-50" is gone; clamp to top (0), not bottom.
      state = await syncAsync(term, state, 't1', makeLines(70, 200), false)
      expect(term.buffer.active.viewportY).toBe(0)

      // Operator scrolls to line 80, then output shrinks to 40 unrelated lines; clamp to nearest valid line (baseY).
      term.scrollToLine(80)
      await syncAsync(term, state, 't1', makeLines(900, 40), false)
      expect(term.buffer.active.viewportY).toBe(term.buffer.active.baseY)
      expect(term.buffer.active.baseY).toBeLessThan(80)
    } finally {
      await cleanup()
    }
  })

  it('still scrolls to the bottom when follow is enabled', async () => {
    const { term, cleanup } = openTerm()
    try {
      const state = await syncAsync(term, null, 't1', makeLines(0, 200), true)
      term.scrollToLine(20)
      await syncAsync(term, state, 't1', makeLines(0, 215), true)
      expect(term.buffer.active.viewportY).toBe(term.buffer.active.baseY)
    } finally {
      await cleanup()
    }
  })

  it('C3 keeps reading position when window shifts by 10 lines and the last prompt/progress line mutates', async () => {
    const { term, cleanup } = openTerm()
    try {
      const prevLines = Array.from({ length: 399 }, (_, i) => `line-${i}`)
      prevLines.push('kali@sandbox:~$ scan 10%')
      const initial = prevLines.join('\n') + '\n'

      const state = await syncAsync(term, null, 't1', initial, true)
      term.scrollToLine(50)
      expect(term.buffer.active.viewportY).toBe(50)
      expect(term.buffer.active.getLine(50)?.translateToString(true)).toBe('line-50')

      // Window rolls forward 10 lines while the old bottom prompt line changes in place.
      const nextLines = Array.from({ length: 389 }, (_, i) => `line-${i + 10}`)
      nextLines.push('kali@sandbox:~$ scan 100% done')
      for (let i = 0; i < 10; i++) nextLines.push(`new-output-${i}`)
      const shifted = nextLines.join('\n') + '\n'

      await syncAsync(term, state, 't1', shifted, false)
      expect(term.buffer.active.viewportY).toBe(40)
      expect(term.buffer.active.getLine(40)?.translateToString(true)).toBe('line-50')
    } finally {
      await cleanup()
    }
  })
})

// xterm's ScrollSource.VIEWPORT, which its public API does not export.
const SCROLL_SOURCE_VIEWPORT = 1

// Moves the viewport the way xterm's own Viewport does for a wheel, touch or
// scrollbar move: without term.onScroll, followed by the DOM scroll event.
// jsdom has no layout, so the browser part of that move cannot start by itself.
function scrollAsOperator(term: Terminal, lines: number): void {
  const { _core: core } = term as unknown as {
    _core: { scrollLines: (amount: number, suppressScrollEvent: boolean, source: number) => void }
  }
  core.scrollLines(lines, true, SCROLL_SOURCE_VIEWPORT)
  term.element?.querySelector('.xterm-viewport')?.dispatchEvent(new Event('scroll'))
}

describe('watchViewport', () => {
  it('reports leaving and reaching the end for moves that term.onScroll does not announce', async () => {
    const { term, cleanup } = openTerm()
    try {
      await syncAsync(term, null, 't1', makeLines(0, 200), true)
      let announced = 0
      const onScroll = term.onScroll(() => { announced += 1 })
      const reports: boolean[] = []
      const stop = watchViewport(term, atEnd => reports.push(atEnd))

      scrollAsOperator(term, -30)
      scrollAsOperator(term, 30)
      expect(reports).toEqual([false, true])
      expect(announced).toBe(0)

      stop()
      scrollAsOperator(term, -30)
      expect(reports).toHaveLength(2)
      onScroll.dispose()
    } finally {
      await cleanup()
    }
  })

  it('stays silent while there is nothing to scroll', async () => {
    const { term, cleanup } = openTerm()
    try {
      await syncAsync(term, null, 't1', makeLines(0, 3), true)
      const reports: boolean[] = []
      watchViewport(term, atEnd => reports.push(atEnd))
      scrollAsOperator(term, -1)
      expect(reports).toEqual([])
    } finally {
      await cleanup()
    }
  })
})
