import { isHTTPError } from 'ky';

export function getErrorBody<T extends object>(error: unknown): T | null {
  if (!isHTTPError(error) || typeof error.data !== 'object' || error.data === null) return null;
  return error.data as T;
}
