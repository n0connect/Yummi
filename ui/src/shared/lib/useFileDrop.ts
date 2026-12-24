import { useRef, useState, type DragEvent } from 'react'

/** Drag-and-drop of files onto a panel. `handlers` go on its outermost element. */
export function useFileDrop(onFiles: (files: File[]) => void) {
  const [isDraggingOver, setIsDraggingOver] = useState(false)
  // Moving over a child fires leave and enter again; only the count tells
  // whether the pointer really left the panel.
  const depth = useRef(0)

  const claim = (e: DragEvent) => {
    e.preventDefault()
    e.stopPropagation()
  }
  const onDragEnter = (e: DragEvent) => {
    claim(e)
    if (Array.from(e.dataTransfer.types ?? []).includes('Files')) {
      depth.current += 1
      setIsDraggingOver(true)
    }
  }
  const onDragOver = (e: DragEvent) => {
    claim(e)
    e.dataTransfer.dropEffect = 'copy'
  }
  const onDragLeave = (e: DragEvent) => {
    claim(e)
    depth.current = Math.max(0, depth.current - 1)
    if (depth.current === 0) setIsDraggingOver(false)
  }
  const onDrop = (e: DragEvent) => {
    claim(e)
    depth.current = 0
    setIsDraggingOver(false)
    const files = Array.from(e.dataTransfer.files ?? [])
    if (files.length > 0) onFiles(files)
  }

  return { isDraggingOver, handlers: { onDragEnter, onDragOver, onDragLeave, onDrop } }
}
