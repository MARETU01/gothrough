import { HTTPError } from 'ky';
import { afterEach, expect, it, vi } from 'vitest';
import { mockFetch, mockResponse } from '@/test/http';
import { createSpreadsheetSaveAttempt, deleteSelection, downloadSelectionUrl, getDiskInfo, getSpreadsheetPreview, getSpreadsheetSaveStatus, saveSpreadsheet, saveSpreadsheetOperation, listFiles, type FileListData } from './files';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('encodes workbook paths and saves versioned changes', async () => {
  const bodies: unknown[] = [];
  const fetch = mockFetch().mockImplementation(async request => {
    if (request.body) bodies.push(await request.json());
    return mockResponse(200, {});
  });
  await getSpreadsheetPreview('目录/表 格.xlsx');
  expect(new URL(fetch.mock.calls[0][0].url).pathname).toBe('/api/files/' + encodeURIComponent('目录/表 格.xlsx'));
  expect(new URL(fetch.mock.calls[0][0].url).searchParams.get('preview')).toBe('info');
  const changes = [{ sheet: 'Sheet1', cell: 'B2', type: 'number' as const, value: '23.5' }];
  await saveSpreadsheet('目录/表 格.xlsx', 'v1', changes);
  const request = fetch.mock.calls[1][0];
  expect(new URL(request.url).pathname).toBe('/api/spreadsheets/' + encodeURIComponent('目录/表 格.xlsx'));
  expect(bodies).toEqual([{ version: 'v1', changes }]);
});

it('retains immutable save payloads and uses an operation identifier for confirmation', async () => {
  const bodies: string[] = [];
  const fetch = mockFetch().mockImplementation(async request => {
    if (request.body) bodies.push(await request.text());
    return mockResponse(200, { status: 'saved', version: 'v2' });
  });
  const value = '中文😀"\\\n';
  const changes = [{ sheet: '预算', cell: 'B2', type: 'text' as const, value }];
  const attempt = createSpreadsheetSaveAttempt('v1', changes);
  expect(attempt.id).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
  changes[0].value = 'later edit';
  await saveSpreadsheetOperation('目录/表.xlsx', attempt);
  const sent = fetch.mock.calls[0][0];
  const [body] = bodies;
  expect(body).toBe(attempt.body);
  expect(JSON.parse(body)).toEqual({ operation_id: attempt.id, version: 'v1', changes: [{ sheet: '预算', cell: 'B2', type: 'text', value }] });
  expect(attempt.bodyBytes).toBe(new TextEncoder().encode(body).byteLength);
  expect(attempt.bodyBytes).toBeGreaterThan(body.length);
  expect(sent.headers.get('Content-Type')).toBe('application/json');
  await getSpreadsheetSaveStatus('目录/表.xlsx', attempt.id);
  const confirmation = new URL(fetch.mock.calls[1][0].url);
  expect(confirmation.pathname).toBe('/api/spreadsheet-saves/' + attempt.id);
  expect(confirmation.searchParams.get('filename')).toBe('目录/表.xlsx');
  await saveSpreadsheetOperation('目录/表.xlsx', attempt);
  expect(bodies).toEqual([body, body]);
});

it('encodes literal bulk paths and sends typed deletion entries', async () => {
  const paths = ['文件 & ?.txt', 'folder/a.txt'];
  expect(new URL(downloadSelectionUrl(paths), 'http://localhost').searchParams.getAll('path')).toEqual(paths);
  const bodies: unknown[] = [];
  const fetch = mockFetch().mockImplementationOnce(async request => {
    bodies.push(await request.json());
    return mockResponse(200, { results: [] });
  });
  const entries = [{ path: '文件 & ?.txt', folder: false }, { path: 'folder', folder: true }];
  await deleteSelection(entries);
  const request = fetch.mock.calls[0][0];
  expect(new URL(request.url).pathname).toBe('/api/batch-delete');
  expect(bodies).toEqual([{ entries }]);
});

it('keeps large deletions cancellable without the default 30-second timeout', async () => {
  vi.useFakeTimers();
  const fetch = mockFetch().mockImplementation(request => new Promise((_resolve, reject) => {
    request.signal.addEventListener('abort', () => reject(request.signal.reason), { once: true });
  }));
  const controller = new AbortController();
  const rejected = expect(deleteSelection([{ path: 'folder', folder: true }], controller.signal))
    .rejects.toMatchObject({ name: 'AbortError' });
  await vi.advanceTimersByTimeAsync(30_001);
  expect(fetch.mock.calls[0][0].signal.aborted).toBe(false);
  controller.abort();
  await rejected;
});

const emptyList: FileListData = { files: [], total_size_display: '0 B', directory: '', total: 0,
  folder_count: 0, total_files: 0, page: 1, page_size: 20, total_pages: 1 };

it('requests a fresh disk scan for explicit refresh', async () => {
  const fetch = mockFetch().mockResolvedValueOnce(mockResponse(200, emptyList));
  await listFiles(undefined, undefined, { directory: '', search: '', sort: 'mtime_desc', page: 1, pageSize: 20, refresh: true });
  expect(new URL(fetch.mock.calls[0][0].url).searchParams.get('refresh')).toBe('1');
});

it('defaults to the browser snapshot and sends validators only when provided', async () => {
  const fetch = mockFetch()
    .mockResolvedValueOnce(mockResponse(200, emptyList, { ETag: '"v1"' }))
    .mockResolvedValueOnce(mockResponse(304));
  expect(await listFiles()).toEqual({ ...emptyList, etag: '"v1"' });
  const initial = fetch.mock.calls[0][0];
  expect(new URL(initial.url).pathname).toBe('/api/files');
  expect(new URL(initial.url).searchParams.get('view')).toBe('browser');
  expect(initial.headers.has('If-None-Match')).toBe(false);
  expect(await listFiles(undefined, '"v1"')).toEqual({ notModified: true, etag: '"v1"' });
  expect(fetch.mock.calls[1][0].headers.get('If-None-Match')).toBe('"v1"');
});

it('rejects errors and 304 without a snapshot, and accepts new versions or servers without etags', async () => {
  mockFetch()
    .mockResolvedValueOnce(mockResponse(304))
    .mockResolvedValueOnce(mockResponse(500, {}))
    .mockResolvedValueOnce(mockResponse(200, emptyList, { ETag: '"v2"' }))
    .mockResolvedValueOnce(mockResponse(200, emptyList));
  await expect(listFiles()).rejects.toBeInstanceOf(HTTPError);
  await expect(listFiles(undefined, '"v1"')).rejects.toBeInstanceOf(HTTPError);
  expect(await listFiles(undefined, '"v1"')).toMatchObject({ etag: '"v2"' });
  expect(await listFiles()).toMatchObject({ etag: undefined });
});

it('refreshes disk state independently without a file-list validator', async () => {
  const fetch = mockFetch().mockResolvedValueOnce(mockResponse(200, { disk_pct: 42 }));
  expect(await getDiskInfo()).toMatchObject({ disk_pct: 42 });
  const request = fetch.mock.calls[0][0];
  expect(new URL(request.url).pathname).toBe('/api/disk-info');
  expect(request.headers.has('If-None-Match')).toBe(false);
});

it('encodes server-side directory, search, sorting, and pagination', async () => {
  const fetch = mockFetch().mockResolvedValueOnce(mockResponse(200, { ...emptyList, directory: '文档/照片' }));
  await listFiles(undefined, undefined, { directory: '文档/照片', search: 'a & b', sort: 'size_desc', page: 2, pageSize: 20 });
  const url = new URL(fetch.mock.calls[0][0].url);
  expect(Object.fromEntries(url.searchParams)).toEqual({ view: 'browser', dir: '文档/照片', q: 'a & b', sort: 'size_desc', page: '2', page_size: '20' });
});
