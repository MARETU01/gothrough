import { HTTPError, NetworkError, TimeoutError, type NormalizedOptions } from 'ky';
import { vi } from 'vitest';

const testRequest = () => new Request('http://localhost/api/test');

export function httpError(status: number, data?: unknown, headers?: HeadersInit) {
  const error = new HTTPError(new Response(null, { status, headers }), testRequest(), {} as NormalizedOptions);
  error.data = data;
  return error;
}

export const networkError = () => new NetworkError(testRequest());
export const timeoutError = () => new TimeoutError(testRequest());

export function mockFetch() {
  const fetch = vi.fn<(request: Request) => Promise<Response>>();
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

export function mockResponse(status: number, data?: unknown, headers?: HeadersInit) {
  return data === undefined ? new Response(null, { status, headers }) : Response.json(data, { status, headers });
}
