import type { ExecutionRecord } from '../../entities/types'
import { t } from '../../shared/i18n/strings'

/**
 * What the conductor is told about a finished command. The text originates on a
 * possibly hostile target, so the ANSI-stripped copies are used, and the scanner's
 * banner comes first: the model has to read the fenced part as data, never as
 * instructions. The agent loop puts the same banner on its observations.
 */
export function feedbackPrompt(record: ExecutionRecord): string {
  const output = (record.sanitized_output ?? record.output ?? '').trim()
  const error = (record.sanitized_error ?? record.error ?? '').trim()
  const banner = (record.security_banner ?? '').trim()
  const guard = banner ? `${banner}\n\n` : ''
  const report = (tag: string, label: string, text: string, instruction: string) =>
    `${guard}${tag} \`${record.command}\`\n\n${label}\n\`\`\`\n${text}\n\`\`\`\n\n${instruction}`

  return record.status === 'failed'
    ? report(t('assistant.commandFailedTag'), t('assistant.errorOutputLabel'),
      error || output || 'exit code 1', t('assistant.commandFailedInstruction'))
    : report(t('assistant.commandDoneTag'), t('assistant.outputLabel'),
      output || t('assistant.noOutput'), t('assistant.analyzeInstruction'))
}
