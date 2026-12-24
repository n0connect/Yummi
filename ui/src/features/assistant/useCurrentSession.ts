import { useCallback, useRef } from 'react'

/**
 * Tells whether a session is still the one on screen. Every request captures the
 * session it was made for and asks this before it touches state: an answer that
 * arrives after the operator switched conversations must not be painted into (or,
 * in auto mode, approved in) the wrong one.
 */
export function useCurrentSession(sessionID: string): (sid: string) => boolean {
  const current = useRef(sessionID)
  current.current = sessionID
  return useCallback((sid: string) => current.current === sid, [])
}
