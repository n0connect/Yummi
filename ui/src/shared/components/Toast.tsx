import { useCallback, useEffect, useState } from 'react'
import './Toast.css'

const VISIBLE_MS = 3_000

export type Note = { text: string; id: number }
export type Notify = (text: string) => void

/** A passing note: something happened, nothing is asked of the operator. */
export function useToast(): { note: Note | null; notify: Notify } {
  const [note, setNote] = useState<Note | null>(null)
  // The id restarts the clock when the same text comes again.
  const notify = useCallback<Notify>(text => setNote(prev => ({ text, id: (prev?.id ?? 0) + 1 })), [])

  useEffect(() => {
    if (!note?.text) return
    const timer = setTimeout(() => setNote(prev => prev && { ...prev, text: '' }), VISIBLE_MS)
    return () => clearTimeout(timer)
  }, [note?.id, note?.text])

  return { note, notify }
}

/** Always mounted: a live region has to exist before its text does. */
export function Toast({ note }: { note: Note | null }): JSX.Element {
  return <div className="toast" role="status">{note?.text}</div>
}
