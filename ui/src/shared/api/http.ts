import { AppError, errorFromResponse, isAbort } from '../errors/errors'
import { logger } from '../logging/logger'
import { apiURL } from './runtime'

/** Every request of the UI goes through here: a failure is always an AppError. */
async function request(url: string, init?: RequestInit): Promise<Response> {
  let response: Response
  try {
    response = await fetch(apiURL(url), init)
  } catch (err) {
    if (isAbort(err)) throw err
    throw new AppError('UI-NET-001', `${init?.method ?? 'GET'} ${url}`, {}, { cause: err })
  }
  if (!response.ok) throw await errorFromResponse(response)
  return response
}

export async function fetchText(url: string): Promise<string> {
  return (await request(url)).text()
}

export async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await request(url, init)
  if (response.status === 204) return undefined as unknown as T
  try {
    return (await response.json()) as T
  } catch (err) {
    if (isAbort(err)) throw err
    // Some endpoints answer 2xx without a body; callers handle a missing value.
    logger.failure('read response', new AppError('UI-NET-003', url, {}, { cause: err }), 'warn')
    return undefined as unknown as T
  }
}

/** Sends a JSON body. */
export function sendJSON<T = unknown>(
  method: 'POST' | 'PATCH' | 'DELETE',
  url: string,
  body?: unknown,
  signal?: AbortSignal
): Promise<T> {
  return fetchJSON<T>(url, {
    method,
    ...(body !== undefined && {
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    }),
    ...(signal && { signal })
  })
}
