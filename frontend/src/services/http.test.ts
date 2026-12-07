import { HTTPError, NetworkError, TimeoutError } from 'ky';
import { afterEach, expect, it, vi } from 'vitest';
import { mockFetch, mockResponse } from '@/test/http';
import api, { responseApi } from './http';
import { getErrorBody } from './httpError';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('rejects cancelled requests without logging an error', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  const fetch = mockFetch().mockImplementation(request => new Promise((_resolve, reject) => {
    request.signal.addEventListener('abort', () => reject(request.signal.reason), { once: true });
  }));
  const controller = new AbortController();
  const rejected = expect(api.get('/cancelled', { signal: controller.signal }))
    .rejects.toMatchObject({ name: 'AbortError' });
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
  controller.abort();
  await rejected;
  expect(log).not.toHaveBeenCalled();
});

it('logs network failures without retrying the request', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  const fetch = mockFetch().mockRejectedValue(new TypeError('Failed to fetch'));
  await expect(api.get('/offline')).rejects.toBeInstanceOf(NetworkError);
  expect(fetch).toHaveBeenCalledOnce();
  expect(log).toHaveBeenCalledExactlyOnceWith('请求失败:', expect.stringMatching(/network error/i));
});

it('notifies the access gate only for an expired session and retains parsed error data', async () => {
  mockFetch().mockResolvedValueOnce(mockResponse(401, { code: 'AUTH_REQUIRED' }))
    .mockResolvedValueOnce(mockResponse(401, { code: 'AUTH_INVALID' }));
  const lock = vi.fn();
  window.addEventListener('gothrough:auth-required', lock);
  try {
    const error = await responseApi.get('/files').catch((reason: unknown) => reason);
    expect(error).toBeInstanceOf(HTTPError);
    expect(getErrorBody(error)).toEqual({ code: 'AUTH_REQUIRED' });
    await expect(responseApi.post('/auth/login')).rejects.toBeInstanceOf(HTTPError);
    expect(lock).toHaveBeenCalledOnce();
  } finally {
    window.removeEventListener('gothrough:auth-required', lock);
  }
});

it('applies the default timeout to a stalled response body', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'performance'] });
  const body = new ReadableStream({ pull() { /* The server sent headers and stalled. */ } });
  mockFetch().mockResolvedValueOnce(new Response(body));
  const rejected = expect(responseApi.get('/stalled').json()).rejects.toBeInstanceOf(TimeoutError);
  await vi.advanceTimersByTimeAsync(30_001);
  await rejected;
});
