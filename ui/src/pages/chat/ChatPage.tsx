import { useState, useEffect, useCallback } from 'react'
import { AssistantPanel } from '../../features/assistant/AssistantPanel'
import { SessionRail } from '../../features/sessions/SessionRail'
import { readStored, writeStored } from '../../shared/lib/storage'

const STORAGE_SID = 'yummi:chat:sessionId'
const STORAGE_RAIL_OPEN = 'yummi:chat:railOpen'

/**
 * Chat page shell. Owns the active session id so the collapsible session rail
 * and the assistant panel stay in sync: the rail switches sessions, the panel
 * hydrates and persists them. "default" is the legacy ad-hoc bucket.
 */
export function ChatPage(): JSX.Element {
  const [sessionID, setSessionID] = useState<string>(
    () => readStored(STORAGE_SID, () => sessionStorage) ?? 'default',
  )
  // Operator-reported: reloading the page while the rail was open closed it
  // every time, discarding a deliberate choice for no reason — persisted the
  // same way STORAGE_SID already is, so a reload restores the whole
  // workspace layout, not just which session is active.
  const [railOpen, setRailOpen] = useState<boolean>(() => readStored(STORAGE_RAIL_OPEN) === '1')
  const [newChatRequest, setNewChatRequest] = useState(0)
  // Bumped whenever a session is created/renamed so the rail refetches its list.
  const [refreshKey, setRefreshKey] = useState(0)

  useEffect(() => {
    writeStored(STORAGE_SID, sessionID, () => sessionStorage)
  }, [sessionID])

  useEffect(() => {
    writeStored(STORAGE_RAIL_OPEN, railOpen ? '1' : '0')
  }, [railOpen])

  const bumpSessions = useCallback(() => setRefreshKey(k => k + 1), [])

  const selectSession = useCallback((id: string) => {
    setSessionID(id)
    setRailOpen(false)
  }, [])

  return (
    <main className={`chat-page ${railOpen ? 'rail-open' : 'rail-closed'}`}>
      <SessionRail
        open={railOpen}
        onToggle={() => setRailOpen(o => !o)}
        activeSessionID={sessionID}
        refreshKey={refreshKey}
        onSelect={selectSession}
        onNewChat={() => setNewChatRequest(request => request + 1)}
      />
      <div className="chat-column">
        <AssistantPanel
          sessionID={sessionID}
          onSessionChange={setSessionID}
          onSessionsChanged={bumpSessions}
          newChatRequest={newChatRequest}
        />
      </div>
    </main>
  )
}
