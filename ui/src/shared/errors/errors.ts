import { LANG, t, type StringKey } from '../i18n/strings'
import { SERVER_MESSAGES_TR } from './serverMessages'

// The UI's error module. Every failure is an AppError with a registered code:
// the server's own (OR-…, see orchestrator/internal/apperr) or one of these.
const UI_CODES = {
  'UI-GEN-001': 'error.unexpected',
  'UI-NET-001': 'error.unreachable',
  'UI-NET-002': 'error.rejected',
  'UI-NET-003': 'error.unreadable',
  'UI-FIL-001': 'error.fileUnreadable'
} as const satisfies Record<string, StringKey>

type UICode = keyof typeof UI_CODES

type Problem = {
  code?: string
  title?: string
  detail?: string
  cause?: { code?: string; title?: string }
}

export class AppError extends Error {
  constructor(
    readonly code: string,
    /** Technical text, for the log only. */
    message: string,
    readonly problem: Problem = {},
    options?: ErrorOptions
  ) {
    super(message, options)
    this.name = 'AppError'
  }
}

/** The operator stopped it or left the page: not a failure. */
export function isAbort(err: unknown): boolean {
  return (err as { name?: unknown } | null)?.name === 'AbortError'
}

export function codeOf(err: unknown): string {
  return err instanceof AppError ? err.code : 'UI-GEN-001'
}

/** Turns an error response into an AppError. Reads the RFC 7807 body if there is one. */
export async function errorFromResponse(response: Response): Promise<AppError> {
  const text = (await response.text?.()) ?? ''
  let problem: Problem = {}
  try {
    problem = (JSON.parse(text) as Problem | null) ?? {}
  } catch {
    // Not from the orchestrator, e.g. the proxy in front of it. The status says enough.
  }
  const summary = `HTTP ${response.status} ${text.slice(0, 500) || response.statusText}`
  return new AppError(problem.code ?? 'UI-NET-002', summary, problem)
}

const serverMessages: Readonly<Record<string, string>> = SERVER_MESSAGES_TR

function messageOf(code: string, title?: string): string | undefined {
  if (code in UI_CODES) return t(UI_CODES[code as UICode])
  return LANG === 'tr' ? (serverMessages[code] ?? title) : title
}

/**
 * What the operator reads: what happened, what is behind it, and the code to look
 * it up by. System text never appears here; it is in the log under the same code.
 */
export function describeError(err: unknown): string {
  const code = codeOf(err)
  const { title, detail, cause } = err instanceof AppError ? err.problem : {}
  const parts = [messageOf(code, title) ?? t('error.unexpected')]
  // The server's own words about a refused field ("url is required").
  if (detail && code.startsWith('OR-REQ-')) parts.push(detail)
  const reason = cause?.code && messageOf(cause.code, cause.title)
  if (reason) parts.push(reason)
  return `${parts.join(' ')} (${cause?.code ?? code})`
}
