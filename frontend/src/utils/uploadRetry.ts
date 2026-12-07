import { isHTTPError, isNetworkError, isTimeoutError } from 'ky';
import { getErrorBody } from '@/services/httpError';

/** Two retries for transient chunk failures; permanent storage errors fail fast. */
export function uploadRetryDelay(error: unknown, retry: number, now = Date.now()): number | null {
  if (retry >= 2) return null;
  const response = isHTTPError(error) ? error.response : undefined;
  if (response) {
    const code = getErrorBody<{ code?: string }>(error)?.code;
    if (typeof code === 'string' && (code.startsWith('STORAGE_') || code === 'HARDLINK_UNSUPPORTED')) return null;
    if (![408, 429, 500, 502, 503, 504].includes(response.status)) return null;
  } else if (!isNetworkError(error) && !isTimeoutError(error)) {
    return null;
  }
  const backoff = 500 * 2 ** retry;
  const value = response?.headers.get('Retry-After')?.trim();
  if (!value) return backoff;
  const delay = /^\d+$/.test(value) ? Number(value) * 1000 : Date.parse(value) - now;
  if (!Number.isFinite(delay)) return backoff;
  // Do not silently retry earlier than a server's long waiting period.
  return delay > 60_000 ? null : Math.max(backoff, delay);
}

export function waitForRetry(delay: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(signal.reason); return; }
    const abort = () => {
      clearTimeout(timer);
      signal.removeEventListener('abort', abort);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', abort);
      resolve();
    }, delay);
    signal.addEventListener('abort', abort, { once: true });
  });
}
