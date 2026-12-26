import type { DragEventHandler } from 'react'
import { Upload } from 'lucide-react'

type DropOverlayProps = {
  title: string
  hint: string
  onDragLeave: DragEventHandler
  onDrop: DragEventHandler
}

/** Covers a panel while files are dragged over it. */
export function DropOverlay({ title, hint, onDragLeave, onDrop }: DropOverlayProps): JSX.Element {
  return (
    <div className="chat-drop-overlay" onDragLeave={onDragLeave} onDrop={onDrop}>
      <div className="chat-drop-card">
        <div className="chat-drop-icon" aria-hidden="true">
          <Upload size={36} strokeWidth={1.8} aria-hidden="true" />
        </div>
        <h3>{title}</h3>
        <p>{hint}</p>
      </div>
    </div>
  )
}
