import { t } from '../../shared/i18n/strings'

type HistoryBannersProps = { loading: boolean; failed: boolean; onRetry: () => void }

export function HistoryBanners({ loading, failed, onRetry }: HistoryBannersProps): JSX.Element {
  return (
    <>
      {failed && (
        <div className="history-error-banner" role="alert">
          <span>{t('assistant.historyErrorMsg')}</span>
          <button
            className="small-button"
            onClick={onRetry}
          >
            {t('common.retry')}
          </button>
        </div>
      )}
      {loading && !failed && (
        <div className="history-loading-banner" role="status" aria-live="polite">{t('assistant.historyLoading')}</div>
      )}
    </>
  )
}
