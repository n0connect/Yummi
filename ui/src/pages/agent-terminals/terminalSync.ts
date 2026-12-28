import type { Terminal } from '@xterm/xterm'

export type RenderedTerminalState = {
  id: string
  text: string
}

function splitOutputLines(text: string): string[] {
  if (!text) return []
  const lines = text.split('\n')
  if (lines.length > 0 && lines[lines.length - 1] === '') lines.pop()
  return lines
}

// Finds how many lines dropped off the top when a fixed-size scrollback snapshot
// rolled forward, by matching the longest suffix of prevLines (excluding its
// mutable last line, where shell prompts and progress bars change in place)
// against the prefix of nextLines. Returns 0 when no top-drop overlap exists.
function countDroppedTopLines(prevText: string, nextText: string): number {
  const prevLines = splitOutputLines(prevText)
  const nextLines = splitOutputLines(nextText)
  if (prevLines.length < 2 || nextLines.length === 0) return 0

  const stablePrevLen = prevLines.length - 1
  const firstNext = nextLines[0]
  for (let shift = 1; shift < stablePrevLen; shift++) {
    if (prevLines[shift] !== firstNext) continue
    const overlap = Math.min(stablePrevLen - shift, nextLines.length)
    let matched = true
    for (let j = 1; j < overlap; j++) {
      if (prevLines[shift + j] !== nextLines[j]) {
        matched = false
        break
      }
    }
    if (matched) return shift
  }
  return 0
}

// Reports whether the viewport stands at the end each time it moves. Returns the
// function that stops watching.
//
// It listens to the viewport's DOM scroll event because term.onScroll stays
// silent when the operator scrolls: xterm suppresses it for wheel, touch and
// scrollbar moves and only fires it for new lines. xterm's own listener is
// registered first (in open()), so the buffer is up to date here.
export function watchViewport(term: Terminal, onMove: (atEnd: boolean) => void): () => void {
  const viewport = term.element?.querySelector('.xterm-viewport')
  if (!viewport) return () => {}
  const report = () => {
    const { baseY, viewportY } = term.buffer.active
    if (baseY > 0) onMove(viewportY >= baseY)
  }
  viewport.addEventListener('scroll', report)
  return () => viewport.removeEventListener('scroll', report)
}

// Updates a read-only xterm instance from polled snapshots while preserving the
// operator's scroll position whenever follow is disabled.
export function syncTerminalOutput(
  term: Terminal,
  prev: RenderedTerminalState | null,
  nextID: string,
  nextText: string,
  follow: boolean,
  onDone?: () => void
): RenderedTerminalState {
  if (prev && prev.id === nextID && prev.text === nextText) {
    onDone?.()
    return prev
  }

  const sameTerminal = prev !== null && prev.id === nextID

  // Fast path: append-only growth never resets the buffer, so xterm naturally
  // keeps viewportY pinned wherever the operator scrolled.
  if (sameTerminal && prev.text.length > 0 && nextText.startsWith(prev.text)) {
    const suffix = nextText.slice(prev.text.length)
    term.write(suffix, () => {
      if (follow) term.scrollToBottom()
      onDone?.()
    })
    return { id: nextID, text: nextText }
  }

  const prevViewportY = term.buffer.active.viewportY
  const droppedTop = sameTerminal ? countDroppedTopLines(prev.text, nextText) : 0

  term.reset()
  if (!nextText) {
    onDone?.()
    return { id: nextID, text: nextText }
  }

  term.write(nextText, () => {
    if (follow) {
      term.scrollToBottom()
    } else if (sameTerminal) {
      const clamped = Math.max(0, Math.min(prevViewportY - droppedTop, term.buffer.active.baseY))
      term.scrollToLine(clamped)
    }
    onDone?.()
  })
  return { id: nextID, text: nextText }
}
