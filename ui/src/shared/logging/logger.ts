import { codeOf, isAbort } from '../errors/errors'

// The UI's log module, and the only place that writes to the console (ESLint
// enforces it). The server's log is in the LOGS tab.

type Level = 'info' | 'warn' | 'error'

const TAGS: Record<Level, string> = { info: '[ INFO ]', warn: '[ WARN ]', error: '[ ERROR ]' }
const COLOURS: Record<Level, string> = { info: '#22b8cf', warn: '#f59f00', error: '#fa5252' }
const MAX_LENGTH = 2000
// What a credential looks like: the same patterns as in shared/secrets/secrets.go, held
// to the same samples by logger.test.ts.
const SHAPES = new RegExp(
  [
    String.raw`\bsk-[a-z0-9_-]{16,}`,
    String.raw`\bgh[pousr]_[a-z0-9]{20,}`,
    String.raw`\bAKIA[0-9A-Z]{16}\b`,
    String.raw`\bbearer\s+[a-z0-9._~+/-]{16,}=*`,
    String.raw`\beyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]*`,
    String.raw`\$(?:1|5|6|y|apr1)\$(?:[^\s'":$]*\$)+[^\s'":$]{16,}`,
    String.raw`\$2[abxy]\$\d\d\$[a-z0-9./]{53}`,
    String.raw`\$krb5(?:tgs|asrep|pa)\$[^\s'"]+`
  ].join('|'),
  'gi'
)
const NAMED = /((?:api[_-]?key|token|secret|passw(?:or)?d|cookie|credential)["']?\s*[:=]\s*["']?)[^\s"',}]+/gi

/** Hides secrets, bounds the length and escapes what could forge a line. */
export function clean(text: string): string {
  const safe = text
    .replace(SHAPES, '[redacted]')
    .replace(NAMED, '$1[redacted]')
    // eslint-disable-next-line no-control-regex -- control characters are the point
    .replace(/[\u0000-\u001f\u007f]/g, char => `\\x${char.charCodeAt(0).toString(16).padStart(2, '0')}`)
  return safe.length > MAX_LENGTH ? `${safe.slice(0, MAX_LENGTH)} …(${safe.length - MAX_LENGTH} cut)` : safe
}

function write(level: Level, text: string): void {
  console[level](`%c${TAGS[level]}`, `color:${COLOURS[level]};font-weight:bold`, clean(text))
}

export const logger = {
  info: (text: string) => write('info', text),

  /** Logs a failure under its code. An abort is not a failure and not logged. */
  failure(operation: string, err: unknown, level: Level = 'error'): void {
    if (isAbort(err)) return
    const cause = err instanceof Error && err.cause instanceof Error ? ` cause=${err.cause.message}` : ''
    write(level, `code=${codeOf(err)} ${operation}: ${err instanceof Error ? err.message : String(err)}${cause}`)
  },

  /**
   * A handler for failures the page can live with: it keeps what it shows, and the
   * next poll or event brings it up to date.
   */
  tolerate:
    (operation: string) =>
    (err: unknown): void =>
      logger.failure(operation, err, 'warn')
}
