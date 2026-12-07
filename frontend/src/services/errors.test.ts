import { httpError, networkError, timeoutError } from '@/test/http';
import { expect, it } from 'vitest';
import { apiErrorMessage, getErrorBody, isCanceledError } from './errors';
import { apiErrorDescriptor } from './errors';
import { changeLanguage } from '@/i18n';
import { translateMessage } from '@/i18n/messages';

it('prefers the server error and preserves structured error details', () => {
  const body = { error: '缺少分块', missing_chunks: [1, 3] };
  const error = httpError(400, body);
  expect(apiErrorMessage(error)).toBe('缺少分块');
  expect(getErrorBody<typeof body>(error)?.missing_chunks).toEqual([1, 3]);
});

it('falls back to the original message for network and non-HTTP failures', () => {
  expect(apiErrorMessage(new Error('offline'))).toBe('offline');
  expect(apiErrorMessage('failure')).toBe('failure');
  const failure = httpError(500);
  expect(apiErrorMessage(failure)).toBe(failure.message);
  expect(getErrorBody(new Error('offline'))).toBeNull();
  expect(isCanceledError(new DOMException('cancelled', 'AbortError'))).toBe(true);
  expect(isCanceledError(new Error('offline'))).toBe(false);
});

it('translates known error codes and retains messages for unknown error codes', async () => {
  const descriptor = apiErrorDescriptor(httpError(413, { code: 'CHUNK_TOO_LARGE', error: '原始提示' }));
  expect(translateMessage(descriptor)).toBe('分块超过大小限制');
  await changeLanguage('en');
  expect(translateMessage(descriptor)).toBe('Chunk exceeds the size limit');
  expect(apiErrorDescriptor(httpError(500, { code: 'NEW_CODE', error: 'Unknown server detail' }))).toBe('Unknown server detail');
  expect(apiErrorDescriptor(new Error('offline'))).toBe('offline');
  expect(translateMessage(apiErrorDescriptor(networkError()))).toContain('Connection failed');
  expect(apiErrorDescriptor(timeoutError())).toMatchObject({ key: 'errors.timeout' });
});
