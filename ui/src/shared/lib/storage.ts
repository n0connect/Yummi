import { logger } from '../logging/logger'

// Browser storage for conveniences of this viewer. It can be full, blocked or
// empty at any time (private window, cleared data), and nothing may depend on it.

export function readStored(key: string, storage: () => Storage = () => localStorage): string | null {
  try {
    return storage().getItem(key)
  } catch (err) {
    logger.failure(`read ${key}`, err, 'warn')
    return null
  }
}

export function writeStored(key: string, value: string, storage: () => Storage = () => localStorage): void {
  try {
    storage().setItem(key, value)
  } catch (err) {
    logger.failure(`save ${key}`, err, 'warn')
  }
}
