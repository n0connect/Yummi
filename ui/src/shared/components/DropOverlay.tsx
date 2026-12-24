import type { DragEventHandler } from 'react'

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
          <svg width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
            <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
            <polyline points="17 8 12 3 7 8" />
            <line x1="12" y1="3" x2="12" y2="15" />
          </svg>
        </div>
        <h3>{title}</h3>
        <p>{hint}</p>
      </div>
    </div>
  )
}
