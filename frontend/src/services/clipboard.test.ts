import { HTTPError } from 'ky';
import { afterEach, expect, it, vi } from 'vitest';
import { mockFetch, mockResponse } from '@/test/http';
import { listClipboard } from './clipboard';

afterEach(() => vi.unstubAllGlobals());

it('reads data and validator from a full response and sends a conditional header on later reads', async () => {
  const fetch = mockFetch()
    .mockResolvedValueOnce(mockResponse(200, { entries: [] }, { ETag: '"v1"' }))
    .mockResolvedValueOnce(mockResponse(304, undefined, { ETag: '"v1"' }));
  expect(await listClipboard()).toEqual({ entries: [], etag: '"v1"' });
  expect(fetch.mock.calls[0][0].headers.has('If-None-Match')).toBe(false);
  expect(await listClipboard(undefined, '"v1"')).toEqual({ notModified: true, etag: '"v1"' });
  expect(fetch.mock.calls[1][0].headers.get('If-None-Match')).toBe('"v1"');
});

it('accepts a changed representation and tolerates servers without validators', async () => {
  mockFetch()
    .mockResolvedValueOnce(mockResponse(200, { entries: [{ id: 'new', type: 'text', text: 'text', created_at: 'date' }] }, { ETag: '"v2"' }))
    .mockResolvedValueOnce(mockResponse(200, { entries: [] }))
    .mockResolvedValueOnce(mockResponse(304));
  expect(await listClipboard(undefined, '"v1"')).toMatchObject({ etag: '"v2"', entries: [{ id: 'new' }] });
  expect(await listClipboard()).toEqual({ entries: [], etag: undefined });
  expect(await listClipboard(undefined, '"v1"')).toEqual({ notModified: true, etag: '"v1"' });
});

it('rejects HTTP failures and unsolicited 304 responses without a local snapshot', async () => {
  mockFetch()
    .mockResolvedValueOnce(mockResponse(500, { error: 'failed' }))
    .mockResolvedValueOnce(mockResponse(304));
  await expect(listClipboard(undefined, '"v1"')).rejects.toBeInstanceOf(HTTPError);
  await expect(listClipboard()).rejects.toBeInstanceOf(HTTPError);
});
