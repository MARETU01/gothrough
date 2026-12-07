import { HTTPError } from 'ky';
import { afterEach, expect, it, vi } from 'vitest';
import { mockFetch, mockResponse } from '@/test/http';
import { completeUpload, uploadChunk } from './upload';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

class ChunkRequest {
  readonly upload: { onprogress?: (event: ProgressEvent) => void } = {};
  readonly open = vi.fn();
  readonly setRequestHeader = vi.fn();
  readonly send = vi.fn();
  readonly abort = vi.fn(() => {
    this.onabort?.();
    this.onloadend?.();
  });
  response: ArrayBuffer | null = null;
  status = 0;
  statusText = '';
  onload?: () => void;
  onloadend?: () => void;
  onabort?: () => void;

  readonly getAllResponseHeaders = () => 'content-type: application/json\r\nretry-after: 3\r\n';

  finish(status: number, data: unknown) {
    this.status = status;
    this.response = new TextEncoder().encode(JSON.stringify(data)).buffer as ArrayBuffer;
    this.onload?.();
    this.onloadend?.();
  }
}

function mockChunkRequest() {
  const xhr = new ChunkRequest();
  vi.stubGlobal('XMLHttpRequest', class {
    constructor() { return xhr; }
  });
  return xhr;
}

it('sends the original Blob over XHR and reports upload progress', async () => {
  const xhr = mockChunkRequest();
  const chunk = new Blob(['hello']);
  const onProgress = vi.fn();
  const controller = new AbortController();
  const result = uploadChunk({ sessionId: 'session & one', chunkIndex: 2, chunk, signal: controller.signal, onProgress });
  await vi.waitFor(() => expect(xhr.send).toHaveBeenCalledOnce());
  const [method, address] = xhr.open.mock.calls[0];
  expect(method).toBe('POST');
  const url = new URL(address);
  expect(url.pathname).toBe('/api/upload/chunk');
  expect(Object.fromEntries(url.searchParams)).toEqual({ session_id: 'session & one', chunk_index: '2' });
  expect(xhr.setRequestHeader).toHaveBeenCalledWith('content-type', 'application/octet-stream');
  expect(xhr.send.mock.calls[0][0]).toBe(chunk);
  xhr.upload.onprogress?.(new ProgressEvent('progress', { loaded: 3 }));
  expect(onProgress).toHaveBeenCalledWith(3, 5);
  xhr.finish(200, { received: 3 });
  await expect(result).resolves.toEqual({ received: 3 });
  controller.abort();
  expect(xhr.abort).not.toHaveBeenCalled();
});

it('aborts the active XHR when the upload is cancelled', async () => {
  const xhr = mockChunkRequest();
  const controller = new AbortController();
  const rejected = expect(uploadChunk({
    sessionId: 'session', chunkIndex: 0, chunk: new Blob(['hello']), signal: controller.signal,
  })).rejects.toMatchObject({ name: 'AbortError' });
  await vi.waitFor(() => expect(xhr.send).toHaveBeenCalledOnce());
  controller.abort();
  await rejected;
  expect(xhr.abort).toHaveBeenCalledOnce();
});

it('passes chunk HTTP errors and Retry-After to the shared Ky client', async () => {
  const xhr = mockChunkRequest();
  const result = uploadChunk({ sessionId: 'session', chunkIndex: 0, chunk: new Blob(['hello']) })
    .catch((reason: unknown) => reason);
  await vi.waitFor(() => expect(xhr.send).toHaveBeenCalledOnce());
  xhr.finish(429, { code: 'SERVER_BUSY' });
  const error = await result;
  expect(error).toBeInstanceOf(HTTPError);
  expect(error).toMatchObject({ data: { code: 'SERVER_BUSY' }, response: { status: 429 } });
  expect((error as HTTPError).response.headers.get('Retry-After')).toBe('3');
});

it('confirms a lost completion response without publishing again', async () => {
  const receipt = { status: 'success', saved_filename: 'original.txt', size: 5 };
  const bodies: unknown[] = [];
  const fetch = mockFetch().mockImplementationOnce(async request => {
    bodies.push(await request.json());
    throw new TypeError('Failed to fetch');
  })
    .mockResolvedValueOnce(mockResponse(200, receipt));
  await expect(completeUpload('session')).resolves.toEqual(receipt);
  expect(fetch).toHaveBeenCalledTimes(2);
  const [completion, status] = fetch.mock.calls.map(([request]) => request);
  expect(new URL(completion.url).pathname).toBe('/api/upload/complete');
  expect(bodies).toEqual([{ session_id: 'session' }]);
  expect(new URL(status.url).pathname).toBe('/api/upload/status/session');
});

it('retries completion using the same session after a transient failure', async () => {
  vi.useFakeTimers();
  const receipt = { status: 'success', saved_filename: 'original.txt' };
  const bodies: unknown[] = [];
  const fetch = mockFetch().mockImplementationOnce(async request => {
    bodies.push(await request.json());
    return mockResponse(503);
  }).mockResolvedValueOnce(mockResponse(200, { status: 'uploading' }))
    .mockImplementationOnce(async request => {
      bodies.push(await request.json());
      return mockResponse(200, receipt);
    });
  const result = completeUpload('same-session');
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  await expect(result).resolves.toEqual(receipt);
  expect(bodies).toEqual([{ session_id: 'same-session' }, { session_id: 'same-session' }]);
});
