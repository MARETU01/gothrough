import { isNetworkError, isTimeoutError } from 'ky';
import { errorMessage } from '@/utils/misc';
import i18n from '@/i18n';
import { message, type Message } from '@/i18n/messages';
import { getErrorBody } from './httpError';

export { isCanceledError } from '@/utils/cancellation';
export { getErrorBody } from './httpError';

export function apiErrorMessage(error: unknown): string {
  return getErrorBody<{ error?: string }>(error)?.error ?? errorMessage(error);
}

export function apiErrorDescriptor(error: unknown): Message {
  const body = getErrorBody<{ code?: string; error?: string }>(error);
  if (body?.code && i18n.exists(`errors.${body.code}`)) return message(`errors.${body.code}`);
  if (isNetworkError(error)) return message('errors.network');
  if (isTimeoutError(error)) return message('errors.timeout');
  const original = apiErrorMessage(error);
  // Preserve deliberate public messages for unrecognized error codes.
  return i18n.exists(original) ? message(original) : original;
}
