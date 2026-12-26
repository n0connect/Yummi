import { useCallback, useEffect, useState } from 'react'
import type { ChatProposal } from '../../entities/types'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { chatApi } from './chatApi'
import type { AppendMessage } from './useThread'

type UseProposalsInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
  isLoading: boolean
  setIsLoading: (loading: boolean) => void
  focusInput: () => void
}

/** Commands awaiting an explicit operator decision, and the keyboard selection. */
export function useProposals({
  sessionID, isCurrent, append, isLoading, setIsLoading, focusInput
}: UseProposalsInput) {
  const [items, setItems] = useState<ChatProposal[]>([])
  const [selected, setSelected] = useState(0)

  useEffect(() => setSelected(0), [items])

  const reset = useCallback(() => setItems([]), [])
  const show = useCallback((next: ChatProposal[] | undefined) => {
    if (next?.length) setItems(next)
  }, [])
  const reject = useCallback((proposal: ChatProposal) =>
    setItems(prev => prev.filter(item => item.id !== proposal.id)), [])
  const move = useCallback((step: 1 | -1) =>
    setSelected(index => (index + step + items.length) % items.length), [items.length])

  const approve = useCallback(async (proposal: ChatProposal | undefined) => {
    if (!proposal?.id || isLoading) return
    const sid = sessionID // the conversation this proposal was created under
    setIsLoading(true)
    try {
      await chatApi.approveProposal(sid, proposal.id)
      // After a switch the command still runs under `sid`; its progress arrives as
      // events of that session.
      if (!isCurrent(sid)) return
      reject(proposal)
      append({ role: 'system', content: `${t('assistant.commandExecutedBefore')}${proposal.command}` })
    } catch (err) {
      logger.failure('approve proposal', err)
      if (isCurrent(sid)) {
        append({ role: 'system', content: `${t('assistant.commandApprovalFailed')} ${describeError(err)}` })
      }
    } finally {
      if (isCurrent(sid)) {
        setIsLoading(false)
        focusInput()
      }
    }
  }, [sessionID, isCurrent, append, isLoading, setIsLoading, focusInput, reject])

  const copy = useCallback((proposal: ChatProposal | undefined) => {
    if (!proposal?.command) return
    navigator.clipboard.writeText(proposal.command)
      .then(() => append({ role: 'system', content: t('assistant.copiedToClipboard') }))
      .catch(err => {
        logger.failure('copy command', err, 'warn')
        append({ role: 'system', content: t('assistant.copyFailed') })
      })
  }, [append])

  return { items, selected, select: setSelected, move, reset, show, approve, reject, copy }
}

export type Proposals = ReturnType<typeof useProposals>
