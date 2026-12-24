import { useCallback, useState } from 'react'
import { AppError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'

const MAX_FILE_SIZE = 2 * 1024 * 1024
const MAX_SNIPPET = 8000

export type AttachedFile = {
  id: string
  name: string
  size: number
  type: string
  /** Missing when the file could not be read as text; then only its name is sent. */
  content?: string
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function describeFile(file: AttachedFile): string {
  const label = `${file.name} (${formatBytes(file.size)})`
  if (file.content === undefined) return `[Attached File: ${label}]`
  const snippet = file.content.length > MAX_SNIPPET
    ? `${file.content.slice(0, MAX_SNIPPET)}\n...[truncated]`
    : file.content
  return `[File: ${label}]\n\`\`\`\n${snippet}\n\`\`\``
}

/** The message as the conductor gets it: the operator's text, then the files. */
export function withAttachments(text: string, files: AttachedFile[]): string {
  if (files.length === 0) return text
  return [text || t('assistant.attachedFilesPrompt'), ...files.map(describeFile)].join('\n\n')
}

async function readFile(file: File): Promise<AttachedFile> {
  const content = await file.text().catch(err => {
    logger.failure('read attachment', new AppError('UI-FIL-001', file.name, {}, { cause: err }), 'warn')
    return undefined
  })
  return {
    id: crypto.randomUUID(),
    name: file.name,
    size: file.size,
    type: file.type || 'application/octet-stream',
    content
  }
}

/** The files waiting to be sent with the next message. */
export function useAttachments(focusInput: () => void) {
  const [files, setFiles] = useState<AttachedFile[]>([])

  const add = useCallback(async (picked: File[]) => {
    for (const file of picked) {
      if (file.size > MAX_FILE_SIZE) alert(`${file.name}: ${t('assistant.fileTooLarge')}`)
    }
    const read = await Promise.all(picked.filter(file => file.size <= MAX_FILE_SIZE).map(readFile))
    if (read.length === 0) return
    setFiles(prev => [...prev, ...read])
    focusInput()
  }, [focusInput])

  const remove = useCallback((id: string) => setFiles(prev => prev.filter(file => file.id !== id)), [])
  const clear = useCallback(() => setFiles([]), [])

  return { files, add, remove, clear }
}

export type Attachments = ReturnType<typeof useAttachments>
