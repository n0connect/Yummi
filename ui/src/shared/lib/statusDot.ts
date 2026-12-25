// Status → class of the indicator dot. The status comes from the server, so this
// is a closed lookup: a class name is never built from the text itself.
export function dotClass(status: string): string {
  switch (status) {
    case 'healthy':       return 'dot dot-ok'
    case 'degraded':      return 'dot dot-warn'
    case 'down':          return 'dot dot-err'
    case 'not_connected': return 'dot dot-muted'
    default:              return 'dot dot-dim'
  }
}
