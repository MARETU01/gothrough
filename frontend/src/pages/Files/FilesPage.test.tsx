import { createElement } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import FilesPage from './FilesPage';
import { deleteSelection, getDiskInfo, getFilePreview, listFiles, type FileBrowserQuery, type FileListData, type UploadedFile, type DiskInfo } from '@/services/files';
import { DISK_REFRESH_INTERVAL_MS, FILE_SEARCH_DELAY_MS, FILES_REFRESH_INTERVAL_MS } from '@/config/files';

const { listSource } = vi.hoisted(() => ({ listSource: vi.fn() }));

vi.mock('@/services/files', async importOriginal => ({
  ...await importOriginal<typeof import('@/services/files')>(),
  listFiles: vi.fn(async (signal, etag, query) => browserResponse(await listSource(signal, etag, query), query)), deleteSelection: vi.fn(), getFilePreview: vi.fn(), getDiskInfo: vi.fn(),
}));

type FileFixture = Omit<Partial<FileListData>, 'files'> & DiskInfo & { files: (UploadedFile & { folder?: boolean; label?: string; delete_version?: string })[]; total_size_display: string };
const deleteVersion = 'a'.repeat(64);

// The test server owns directory resolution and pagination; the component only
// receives complete browser responses, never full-list compatibility payloads.
function browserResponse(source: FileFixture | { notModified: true; etag?: string }, query?: FileBrowserQuery) {
  if ('notModified' in source || source.directory !== undefined) return source;
  const requested = query ?? { directory: '', search: '', sort: 'mtime_desc', page: 1, pageSize: 20 };
  const folders = new Set<string>();
  for (const file of source.files) {
    const parts = file.name.split('/');
    for (let i = 1; i < parts.length; i++) folders.add(parts.slice(0, i).join('/'));
  }
  let directory = requested.directory;
  while (directory && !folders.has(directory)) directory = directory.split('/').slice(0, -1).join('/');
  const prefix = directory ? directory + '/' : '';
  const keyword = requested.search.toLowerCase();
  const files = source.files.filter(file => keyword ? file.name.toLowerCase().includes(keyword)
    : file.name.startsWith(prefix) && !file.name.slice(prefix.length).includes('/'))
    .map(file => ({ delete_version: deleteVersion, ...file, folder: false, label: keyword ? file.name : file.name.slice(prefix.length) }));
  if (!keyword) for (const name of folders) if (name.startsWith(prefix) && !name.slice(prefix.length).includes('/')) {
    files.push({ name, label: name.slice(prefix.length), folder: true, size: 0, size_display: '—', mtime: '', delete_version: deleteVersion });
  }
  if (requested.sort === 'size_desc') files.sort((a,b) => b.size - a.size);
  if (requested.sort.startsWith('mtime_')) files.sort((a,b) => (Date.parse(a.mtime) - Date.parse(b.mtime)) * (requested.sort === 'mtime_asc' ? 1 : -1));
  files.sort((a,b) => Number(b.folder) - Number(a.folder));
  const totalPages = Math.max(1, Math.ceil(files.length / requested.pageSize));
  const page = Math.min(requested.page, totalPages);
  return { files: files.slice((page - 1) * requested.pageSize, page * requested.pageSize),
    directory, total: files.length, folder_count: files.filter(file => file.folder).length,
    total_files: source.files.length, total_size_display: source.total_size_display,
    page, page_size: requested.pageSize, total_pages: totalPages,
    ...('etag' in source ? { etag: source.etag } : {}) };
}

const makeData = (): FileFixture => ({
  files: Array.from({ length: 21 }, (_, index) => ({
    name: `文件 ${String(index + 1).padStart(2, '0')}.txt`, size: index + 1,
    size_display: `${index + 1} B`, mtime: '2026-10-23T12:00:00Z',
  })),
  total_size_display: '231 B', disk_free_display: '10 GB',
  disk_used_display: '90 GB', disk_total_display: '100 GB', disk_pct: 90, disk_pct_warning: true,
});

const originalVisibility = Object.getOwnPropertyDescriptor(document, 'visibilityState');
beforeEach(() => {
  vi.resetAllMocks();
  window.getSelection()?.removeAllRanges();
  listSource.mockResolvedValue(makeData());
  vi.mocked(getDiskInfo).mockResolvedValue(makeData());
  vi.mocked(deleteSelection).mockImplementation(async entries => ({ results: entries.map(entry => ({ path: entry.path, deleted: true })) }));
  vi.mocked(getFilePreview).mockResolvedValue({ kind: 'text', mime_type: 'text/plain', text: 'preview', version: 'v1' });
});
afterEach(() => {
  cleanup(); vi.clearAllMocks(); vi.useRealTimers();
  if (originalVisibility) Object.defineProperty(document, 'visibilityState', originalVisibility);
  else Reflect.deleteProperty(document, 'visibilityState');
});
const openPage = (initialEntries = ['/files']) => {
  const router = createMemoryRouter([{ path: '*', element: createElement(FilesPage) }], { initialEntries });
  return { ...render(createElement(RouterProvider, { router })), router };
};

const browse = () => within(screen.getByRole('tabpanel', { name: '文件列表' }));

const advancePoll = (milliseconds = FILES_REFRESH_INTERVAL_MS) =>
  act(async () => { await vi.advanceTimersByTimeAsync(milliseconds); });

it('coalesces keystrokes and keeps the previous results visible but inactive until the response arrives', async () => {
  await openPollingPage();
  let respond!: (value: FileFixture) => void;
  listSource.mockImplementationOnce(() => new Promise<FileFixture>(resolve => { respond = resolve; }));
  const input = screen.getByRole('searchbox');
  fireEvent.change(input, { target: { value: '0' } });
  fireEvent.change(input, { target: { value: '01' } });
  expect(browse().getByText('文件 02.txt')).toBeTruthy();
  expect(screen.getByRole('checkbox', { name: '全选当前页' })).toHaveProperty('disabled', true);
  expect(screen.getByRole('button', { name: '删除 文件 02.txt' })).toHaveProperty('disabled', true);
  expect(screen.getByRole('link', { name: '下载 文件 02.txt' }).hasAttribute('href')).toBe(false);
  await advancePoll(FILE_SEARCH_DELAY_MS - 1);
  expect(listFiles).toHaveBeenCalledTimes(1);
  await advancePoll(1);
  expect(listFiles).toHaveBeenCalledTimes(2);
  expect(listFiles).toHaveBeenLastCalledWith(expect.any(AbortSignal), undefined, expect.objectContaining({ search: '01', page: 1 }));
  expect(browse().getByText('文件 02.txt')).toBeTruthy();

  await act(async () => { respond(makeData()); });
  expect(browse().queryByText('文件 02.txt')).toBeNull();
  expect(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })).toHaveProperty('disabled', false);
});

it('shows long deletion progress, allows stopping, and resyncs partial changes', async () => {
  await openPollingPage();
  let signal!: AbortSignal;
  vi.mocked(deleteSelection).mockImplementationOnce((_entries, requestSignal) => new Promise((_resolve, reject) => {
    signal = requestSignal!;
    signal.addEventListener('abort', () => {
      const remaining = makeData();
      remaining.files = remaining.files.slice(1);
      listSource.mockResolvedValue(remaining);
      reject(new Error('cancelled'));
    }, { once: true });
  }));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  await advancePoll(31000);
  expect(signal.aborted).toBe(false);
  expect(browse().getByText(/大目录可能需要较长时间/)).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '中止删除' })); });
  expect(signal.aborted).toBe(true);
  expect(screen.getByRole('alert').textContent).toContain('部分内容可能已删除');
  expect(browse().queryByText('文件 01.txt')).toBeNull();
  expect(screen.queryByRole('button', { name: '中止删除' })).toBeNull();
  expect(getDiskInfo).toHaveBeenCalledTimes(2);
  expect(vi.mocked(listFiles).mock.calls.at(-1)?.[2]?.refresh).toBe(true);
});

it('aborts deletion when leaving the file page', async () => {
  let signal!: AbortSignal;
  vi.mocked(deleteSelection).mockImplementationOnce((_entries, requestSignal) => new Promise((_resolve, reject) => {
    signal = requestSignal!;
    signal.addEventListener('abort', () => reject(new Error('cancelled')), { once: true });
  }));
  const view = openPage();
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  await act(async () => { view.unmount(); });
  expect(signal.aborted).toBe(true);
});

it('bypasses the scan cache only on manual refresh', async () => {
  openPage();
  await browse().findByText('文件 01.txt');
  expect(vi.mocked(listFiles).mock.calls[0][2]?.refresh).toBeUndefined();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '刷新' })); });
  expect(vi.mocked(listFiles).mock.calls.at(-1)?.[2]?.refresh).toBe(true);
});

it('selects only the current page and clears selection on pagination, sorting, and search', async () => {
  openPage();
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页' })); });
  expect(browse().getByText('已选 20 项')).toBeTruthy();
  const download = screen.getByRole('link', { name: '下载 ZIP' });
  const paths = new URL(download.getAttribute('href')!, 'http://localhost').searchParams.getAll('path');
  expect(paths).toHaveLength(20);
  expect(paths).not.toContain('文件 21.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '下一页' })); });
  expect(browse().getByText('已选 0 项')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 21.txt' })); });
  expect(browse().getByText('已选 1 项')).toBeTruthy();
  await act(async () => { fireEvent.change(screen.getByRole('combobox', { name: '文件排序' }), { target: { value: 'name_asc' } }); });
  expect(browse().getByText('已选 0 项')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })); });
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: '01' } }); });
  expect(browse().getByText('已选 0 项')).toBeTruthy();
});

it('confirms deletion, restores focus on cancel, and retains only failed items for retry', async () => {
  const data = makeData();
  openPage(); await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 02.txt' })); });
  const trigger = screen.getByRole('button', { name: '删除所选' });
  await act(async () => { fireEvent.click(trigger); });
  expect(deleteSelection).not.toHaveBeenCalled();
  expect(screen.getByRole('group', { name: '确认删除所选的 2 项？' })).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '取消' })); });
  expect(document.activeElement).toBe(trigger);
  vi.mocked(deleteSelection).mockResolvedValueOnce({ results: [
    { path: '文件 01.txt', deleted: true }, { path: '文件 02.txt', deleted: false, code: 'STORAGE_PERMISSION', error: 'private fallback' },
  ] });
  listSource.mockResolvedValue({ ...data, files: data.files.slice(1) });
  await act(async () => { fireEvent.click(trigger); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除' })); });
  await browse().findByText('已删除 1 项');
  expect(deleteSelection).toHaveBeenCalledWith([{ path: '文件 01.txt', folder: false, delete_version: deleteVersion }, { path: '文件 02.txt', folder: false, delete_version: deleteVersion }], expect.any(AbortSignal));
  expect(screen.queryByRole('checkbox', { name: '选择 文件 01.txt' })).toBeNull();
  expect((screen.getByRole('checkbox', { name: '选择 文件 02.txt' }) as HTMLInputElement).checked).toBe(true);
  expect(browse().getByText('已选 1 项')).toBeTruthy();
  expect(screen.getByRole('alert').textContent).toContain('1 项删除失败');
  expect(browse().queryByText('private fallback')).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '删除所选' })));
});

it('refreshes and requires a fresh single-file confirmation on a selection conflict', async () => {
  const name = '文件 01.txt';
  openPage();
  fireEvent.click(await screen.findByRole('button', { name: '删除 ' + name }));
  const refreshed = makeData();
  const newVersion = 'b'.repeat(64);
  refreshed.files[0].delete_version = newVersion;
  listSource.mockResolvedValue(refreshed);
  vi.mocked(deleteSelection).mockResolvedValueOnce({ results: [{ path: name, deleted: false, code: 'SELECTION_CHANGED' }] });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 ' + name })); });
  expect(deleteSelection).toHaveBeenNthCalledWith(1, [{ path: name, folder: false, delete_version: deleteVersion }], expect.any(AbortSignal));
  expect(screen.getByRole('alert').textContent).toContain('重新选择并确认');
  expect(screen.queryByRole('button', { name: '确认删除 ' + name })).toBeNull();
  expect(listFiles).toHaveBeenLastCalledWith(expect.any(AbortSignal), undefined, expect.objectContaining({ refresh: true }));
  fireEvent.click(screen.getByRole('button', { name: '删除 ' + name }));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 ' + name })); });
  expect(deleteSelection).toHaveBeenNthCalledWith(2, [{ path: name, folder: false, delete_version: newVersion }], expect.any(AbortSignal));
});

it('drops conflicting bulk choices while preserving the other failures for retry', async () => {
  openPage();
  fireEvent.click(await screen.findByRole('checkbox', { name: '选择 文件 01.txt' }));
  fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 02.txt' }));
  vi.mocked(deleteSelection).mockResolvedValueOnce({ results: [
    { path: '文件 01.txt', deleted: false, code: 'SELECTION_CHANGED' },
    { path: '文件 02.txt', deleted: false, code: 'FOLDER_BUSY' },
  ] });
  fireEvent.click(screen.getByRole('button', { name: '删除所选' }));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除' })); });
  expect(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })).toHaveProperty('checked', false);
  expect(screen.getByRole('checkbox', { name: '选择 文件 02.txt' })).toHaveProperty('checked', true);
  expect(browse().getByText(/文件 01.txt: .*重新选择并确认/)).toBeTruthy();
});

it('allows downloads from an older listing while disabling unguarded deletes', async () => {
  const data = makeData();
  data.files[0].delete_version = undefined;
  listSource.mockResolvedValue(data);
  openPage();
  const name = '文件 01.txt';
  expect(await screen.findByRole('button', { name: '删除 ' + name })).toHaveProperty('disabled', true);
  fireEvent.click(screen.getByRole('checkbox', { name: '选择 ' + name }));
  expect(screen.getByRole('button', { name: '删除所选' })).toHaveProperty('disabled', true);
  expect(screen.getByRole('link', { name: '下载 ZIP' })).toBeTruthy();
  expect(deleteSelection).not.toHaveBeenCalled();
});

it('includes folder contents in confirmed bulk deletion and resets selection through history', async () => {
  const data = { ...makeData(), files: [{ ...makeData().files[0], name: 'doc/file.txt' }] };
  listSource.mockResolvedValue(data);
  const view = openPage();
  await screen.findByRole('button', { name: '打开文件夹 doc' });
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 doc' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开文件夹 doc' })); });
  expect(browse().getByText('已选 0 项')).toBeTruthy();
  await act(async () => { await view.router.navigate(-1); });
  expect(browse().getByText('已选 0 项')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 doc' })); });
  vi.mocked(deleteSelection).mockResolvedValueOnce({ results: [{ path: 'doc', deleted: true }] });
  listSource.mockResolvedValue({ ...data, files: [] });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除所选' })); });
  expect(browse().getByText(/所选文件夹及其全部内容/)).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除' })); });
  await browse().findByText('已删除 1 项');
  expect(deleteSelection).toHaveBeenCalledWith([{ path: 'doc', folder: true, delete_version: deleteVersion }], expect.any(AbortSignal));
});

it('pauses polling while selecting and resumes after clearing the selection', async () => {
  await openPollingPage();
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })); });
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 3);
  expect(listFiles).toHaveBeenCalledTimes(1);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '清空选择' })); });
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(2);
});

it('keeps the selection after transport failure and blocks duplicate mutations while deleting', async () => {
  openPage(); await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })); });
  let reject!: (error: Error) => void;
  vi.mocked(deleteSelection).mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail; }));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除所选' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除' })); });
  expect((screen.getByRole('searchbox') as HTMLInputElement).disabled).toBe(true);
  expect((screen.getByRole('checkbox', { name: '全选当前页' }) as HTMLInputElement).disabled).toBe(true);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '处理中…' })); });
  expect(deleteSelection).toHaveBeenCalledTimes(1);
  await act(async () => { reject(new Error('network disconnected')); });
  expect(screen.getByRole('alert').textContent).toContain('network disconnected');
  expect(browse().getByText('已选 1 项')).toBeTruthy();
  expect((screen.getByRole('checkbox', { name: '选择 文件 01.txt' }) as HTMLInputElement).checked).toBe(true);
  expect((screen.getByRole('searchbox') as HTMLInputElement).disabled).toBe(false);
});

it('does not mark the current page selected when a retained failed item has disappeared', async () => {
  const data = { ...makeData(), files: makeData().files.slice(0, 2) };
  listSource.mockResolvedValue(data);
  openPage(); await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('checkbox', { name: '选择 文件 01.txt' })); });
  vi.mocked(deleteSelection).mockResolvedValueOnce({ results: [{ path: '文件 01.txt', deleted: false, code: 'FILE_INACCESSIBLE' }] });
  listSource.mockResolvedValue({ ...data, files: data.files.slice(1) });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除所选' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除' })); });
  await waitFor(() => expect(screen.queryByRole('checkbox', { name: '选择 文件 01.txt' })).toBeNull());
  expect(browse().getByText('已选 1 项')).toBeTruthy();
  const all = screen.getByRole('checkbox', { name: '全选当前页' }) as HTMLInputElement;
  expect(all.checked).toBe(false);
  await act(async () => { fireEvent.click(all); });
  expect((screen.getByRole('checkbox', { name: '选择 文件 02.txt' }) as HTMLInputElement).checked).toBe(true);
  expect(new URL(screen.getByRole('link', { name: '下载 ZIP' }).getAttribute('href')!, 'http://localhost').searchParams.getAll('path')).toEqual(['文件 02.txt']);
});

it('renders server pages without paginating them again and requests the selected query', async () => {
  const file = { name: 'doc/result.txt', label: 'result.txt', folder: false, size: 1, size_display: '1 B', mtime: '2026-11-06T13:00:00Z' };
  listSource.mockResolvedValue({ files: [file], total_size_display: '25 B', directory: 'doc', total: 25,
    total_files: 25, folder_count: 0, page: 2, page_size: 20, total_pages: 2 });
  openPage(['/files?dir=doc']);
  await browse().findByText('result.txt');
  expect(browse().getByText('第 2 / 2 页')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '上一页' })); });
  expect(listFiles).toHaveBeenCalledWith(expect.any(AbortSignal), undefined,
    expect.objectContaining({ directory: 'doc', sort: 'mtime_desc', page: 1 }));
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'result' } }); });
  await waitFor(() => expect(listFiles).toHaveBeenCalledWith(expect.any(AbortSignal), undefined,
    expect.objectContaining({ directory: 'doc', search: 'result', page: 1 })));
});

it('offers encoded ZIP downloads for folders and nested folders without duplicates', async () => {
  const data = makeData();
  data.files = ['照片/旅行/a.txt', '照片/旅行/b.txt', 'root.txt'].map(name => ({
    name, size: 1, size_display: '1 B', mtime: '2026-10-23T12:00:00Z',
  }));
  listSource.mockResolvedValue(data);
  openPage();
  const folder = await screen.findByRole('link', { name: '下载文件夹 照片' });
  expect(new URL(folder.getAttribute('href')!, 'http://localhost').pathname).toBe('/api/batch-download');
  expect(new URL(folder.getAttribute('href')!, 'http://localhost').searchParams.getAll('path')).toEqual(['照片']);
  expect(browse().queryByText('a.txt')).toBeNull();
  expect(screen.queryByRole('link', { name: '下载文件夹 照片/旅行' })).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开文件夹 照片' })); });
  expect(await screen.findAllByRole('link', { name: '下载文件夹 照片/旅行' })).toHaveLength(1);
  const nested = new URL(screen.getByRole('link', { name: '下载文件夹 照片/旅行' }).getAttribute('href')!, 'http://localhost');
  expect(nested.pathname).toBe('/api/batch-download');
  expect(nested.searchParams.getAll('path')).toEqual(['照片/旅行']);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开文件夹 照片/旅行' })); });
  await browse().findByText('a.txt');
  expect(browse().getByText('b.txt')).toBeTruthy();
  expect(browse().queryByText('root.txt')).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '返回上一级' })); });
  await screen.findByRole('button', { name: '打开文件夹 照片/旅行' });
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'root' } }); });
  await browse().findByText('root.txt');
  expect(screen.queryByRole('link', { name: '下载文件夹 照片' })).toBeNull();
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'a.txt' } }); });
  await browse().findByText('照片/旅行/a.txt');
  expect(screen.getByRole('link', { name: '下载 照片/旅行/a.txt' }).getAttribute('href')).toBe('/api/files/' + encodeURIComponent('照片/旅行/a.txt'));
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: '' } }); });
  await screen.findByRole('button', { name: '打开文件夹 照片/旅行' });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '全部文件' })); });
  await browse().findByText('root.txt');
});

it('paginates the current directory, keeps folders first, and restores paths through browser history', async () => {
  const data = makeData();
  data.files = [...data.files.map(file => ({ ...file, name: 'doc/' + file.name })), { ...data.files[0], name: 'root.txt' }];
  listSource.mockResolvedValue(data);
  const view = openPage();
  await screen.findByRole('button', { name: '打开文件夹 doc' });
  expect(screen.getAllByRole('row')[1].textContent).toContain('doc');
  expect(screen.queryByRole('button', { name: '下一页' })).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开文件夹 doc' })); });
  expect(view.router.state.location.search).toBe('?dir=doc');
  await browse().findByText('文件 01.txt');
  expect(browse().queryByText('root.txt')).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '下一页' })); });
  await browse().findByText('文件 21.txt');
  await act(async () => { await view.router.navigate(-1); });
  await browse().findByText('root.txt');
  await act(async () => { await view.router.navigate(1); });
  expect(screen.getByRole('button', { name: 'doc' }).getAttribute('aria-current')).toBe('page');
  expect(browse().queryByText('root.txt')).toBeNull();
});

it('opens a linked folder and returns to its surviving parent when its last file is deleted', async () => {
  const data = makeData();
  const keep = { ...data.files[0], name: 'doc/keep.txt' };
  data.files = [keep, { ...data.files[0], name: 'doc/sub/last.txt' }];
  listSource.mockResolvedValueOnce(data).mockResolvedValue({ ...data, files: [keep] });
  openPage(['/files?dir=doc%2Fsub']);
  await browse().findByText('last.txt');
  expect(browse().queryByText('keep.txt')).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 doc/sub/last.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 doc/sub/last.txt' })); });
  await browse().findByText('keep.txt');
  expect(deleteSelection).toHaveBeenCalledWith([{ path: 'doc/sub/last.txt', folder: false, delete_version: deleteVersion }], expect.any(AbortSignal));
  expect(screen.getByRole('button', { name: 'doc' }).getAttribute('aria-current')).toBe('page');
  expect(browse().queryByText('last.txt')).toBeNull();
});

async function openPollingPage() {
  vi.useFakeTimers();
  let view!: ReturnType<typeof render>;
  await act(async () => { view = openPage(); });
  return view;
}

it('keeps all files available after pagination, searching, and sorting', async () => {
  openPage();
  await browse().findByText('文件 01.txt');
  expect(browse().queryByText('文件 21.txt')).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '下一页' })); });
  await browse().findByText('文件 21.txt');
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: '01' } }); });
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: '' } }); });
  await act(async () => { fireEvent.change(screen.getByRole('combobox'), { target: { value: 'size_desc' } }); });
  await waitFor(() => expect(screen.getAllByRole('row')[1].textContent).toContain('文件 21.txt'));
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('90');
});

it('requires confirmation, encodes download paths, and clamps the page after deletion', async () => {
  const data = makeData();
  listSource.mockResolvedValue(data);
  openPage();
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '下一页' })); });
  expect((await screen.findByRole('link', { name: '下载 文件 21.txt' })).getAttribute('href')).toBe('/api/files/' + encodeURIComponent('文件 21.txt'));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 21.txt' })); });
  expect(deleteSelection).not.toHaveBeenCalled();
  expect(screen.queryByRole('alertdialog')).toBeNull();
  listSource.mockResolvedValue({ ...data, files: data.files.slice(0, 20) });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 21.txt' })); });
  await waitFor(() => expect(deleteSelection).toHaveBeenCalledWith([{ path: '文件 21.txt', folder: false, delete_version: deleteVersion }], expect.any(AbortSignal)));
  await browse().findByText('文件 01.txt');
  expect(browse().queryByText('文件 21.txt')).toBeNull();
  expect(screen.queryByRole('navigation', { name: '文件列表分页' })).toBeNull();
});

it('cancels inline confirmation without deleting and only confirms one file at a time', async () => {
  openPage();
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  expect(screen.getByRole('button', { name: '确认删除 文件 01.txt' })).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '取消' })); });
  expect(screen.getByRole('button', { name: '删除 文件 01.txt' })).toBeTruthy();
  expect(screen.queryByRole('button', { name: '取消' })).toBeNull();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 02.txt' })); });
  expect(screen.getByRole('button', { name: '删除 文件 01.txt' })).toBeTruthy();
  expect(screen.getByRole('button', { name: '确认删除 文件 02.txt' })).toBeTruthy();
  expect(deleteSelection).not.toHaveBeenCalled();
});

it('shows load errors with a working retry and distinguishes empty search results', async () => {
  listSource.mockRejectedValueOnce(new Error('网络不可用'));
  await openPollingPage();
  expect(screen.getByRole('alert').textContent).toContain('网络不可用');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '重新加载' })); });
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'missing' } });
  await advancePoll(FILE_SEARCH_DELAY_MS);
  expect(browse().getByText('没有找到匹配的文件。')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '清除搜索' })); });
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
});

it('keeps deletion confirmation after failure so the same action can be retried', async () => {
  vi.mocked(deleteSelection).mockRejectedValueOnce(new Error('offline'));
  openPage();
  await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  expect((await screen.findByRole('alert')).textContent).toContain('offline');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  await waitFor(() => expect(deleteSelection).toHaveBeenCalledTimes(2));
});

it('renders the server order and requests a new sort without sorting the page locally', async () => {
  const data = makeData();
  const files = [
    { ...data.files[0], folder: false, label: '文件 01.txt', mtime: '2026-11-06T20:00:00+08:00' },
    { ...data.files[1], folder: false, label: '文件 02.txt', mtime: '2026-11-06T13:00:00Z' },
  ];
  listSource.mockResolvedValue({ files, directory: '', total: 2, folder_count: 0, total_files: 2,
    total_size_display: '3 B', page: 1, page_size: 20, total_pages: 1 });
  openPage();
  await browse().findByText('文件 01.txt');
  expect(screen.getAllByRole('row')[1].textContent).toContain('文件 01.txt');
  await act(async () => { fireEvent.change(screen.getByRole('combobox'), { target: { value: 'mtime_asc' } }); });
  expect(listFiles).toHaveBeenLastCalledWith(expect.any(AbortSignal), undefined,
    expect.objectContaining({ sort: 'mtime_asc' }));
  expect(screen.getAllByRole('row')[1].textContent).toContain('文件 01.txt');
});

it('updates files and storage silently, keeps search/sort/page, clamps deleted pages, and stops on unmount', async () => {
  const view = await openPollingPage();
  await act(async () => { fireEvent.change(screen.getByRole('searchbox'), { target: { value: '文件' } }); });
  await advancePoll(FILE_SEARCH_DELAY_MS);
  await act(async () => { fireEvent.change(screen.getByRole('combobox'), { target: { value: 'name_asc' } }); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '下一页' })); });
  const data = makeData();
  const added = { ...data.files[20], name: '文件 22.txt' };
  // Query changes now trigger foreground requests; settle them before polling.
  await act(async () => {});
  listSource.mockResolvedValue({ ...data, files: [...data.files, added], disk_pct: 42, disk_free_display: '58 GB' });
  vi.mocked(getDiskInfo).mockResolvedValue({ ...data, disk_pct: 42, disk_free_display: '58 GB' });
  await advancePoll();
  expect(browse().getByText('文件 22.txt')).toBeTruthy();
  expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe('文件');
  expect((screen.getByRole('combobox') as HTMLSelectElement).value).toBe('name_asc');
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('90');
  await advancePoll(DISK_REFRESH_INTERVAL_MS - FILES_REFRESH_INTERVAL_MS);
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('42');
  expect(browse().getByText('58 GB')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '加载中…' })).toBeNull();
  listSource.mockResolvedValue({ ...data, files: data.files.slice(0, 20) });
  await advancePoll();
  expect(browse().queryByText('文件 22.txt')).toBeNull();
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
  const calls = vi.mocked(listFiles).mock.calls.length;
  view.unmount();
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 3);
  expect(listFiles).toHaveBeenCalledTimes(calls);
});

it.each(['confirmation', 'preview'])('cancels stale polling and pauses during %s, then resumes', async kind => {
  await openPollingPage();
  let finish!: (value: FileFixture) => void;
  listSource.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await advancePoll();
  const signal = vi.mocked(listFiles).mock.calls[1][0];
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: kind === 'preview' ? '预览 文件 01.txt' : '删除 文件 01.txt' })); });
  expect(signal?.aborted).toBe(true);
  await act(async () => { finish({ ...makeData(), files: [] }); });
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 3);
  expect(listFiles).toHaveBeenCalledTimes(2);
  if (kind === 'preview') expect(screen.getByRole('button', { name: '在标签中打开 文件 01.txt' })).toBeTruthy();
  else expect(screen.getByRole('cell', { name: '文件 01.txt' })).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: kind === 'preview' ? '关闭' : '取消' })); });
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(3);
});

it('waits for a slow poll to finish before scheduling another request', async () => {
  await openPollingPage();
  let finish!: (value: FileFixture) => void;
  listSource.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await advancePoll();
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 4);
  expect(listFiles).toHaveBeenCalledTimes(2);
  await act(async () => { finish(makeData()); });
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(3);
});

it('pauses for the whole deletion request and resumes after the foreground resync', async () => {
  await openPollingPage();
  let finish!: (value: { results: { path: string; deleted: boolean }[] }) => void;
  vi.mocked(deleteSelection).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 3);
  expect(listFiles).toHaveBeenCalledTimes(1);
  const data = makeData();
  listSource.mockResolvedValue({ ...data, files: data.files.slice(1) });
  await act(async () => { finish({ results: [{ path: '文件 01.txt', deleted: true }] }); });
  expect(listFiles).toHaveBeenCalledTimes(2);
  expect(browse().queryByText('文件 01.txt')).toBeNull();
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(3);
});

it('keeps content and deletion errors when a poll fails and recovers on the next poll', async () => {
  await openPollingPage();
  vi.mocked(deleteSelection).mockRejectedValueOnce(new Error('delete failed'));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '取消' })); });
  listSource.mockRejectedValueOnce(new Error('offline'));
  await advancePoll();
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
  expect(screen.getByRole('alert').textContent).toContain('delete failed');
  expect(browse().getByText(/自动更新暂不可用/)).toBeTruthy();
  await advancePoll();
  expect(browse().queryByText(/自动更新暂不可用/)).toBeNull();
  expect(screen.getByRole('alert').textContent).toContain('delete failed');
});

it('cancels requests while hidden and refreshes immediately when visible', async () => {
  await openPollingPage();
  let finish!: (value: FileFixture) => void;
  listSource.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await advancePoll();
  const signal = vi.mocked(listFiles).mock.calls[1][0];
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
  fireEvent(document, new Event('visibilitychange'));
  expect(signal?.aborted).toBe(true);
  await advancePoll(FILES_REFRESH_INTERVAL_MS * 3);
  expect(listFiles).toHaveBeenCalledTimes(2);
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
  await act(async () => { fireEvent(document, new Event('visibilitychange')); });
  expect(listFiles).toHaveBeenCalledTimes(3);
  await act(async () => { finish({ ...makeData(), files: [] }); });
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
});

it('does not replace selected text during a background update', async () => {
  await openPollingPage();
  const selection = window.getSelection()!;
  const range = document.createRange();
  range.selectNodeContents(browse().getByText('文件 01.txt'));
  selection.addRange(range);
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(1);
  selection.removeAllRanges();
  await advancePoll();
  expect(listFiles).toHaveBeenCalledTimes(2);
});

it('keeps the accepted list on 304 and makes manual refresh unconditional', async () => {
  listSource.mockResolvedValueOnce({ ...makeData(), etag: '"v1"' }).mockResolvedValue({ notModified: true, etag: '"v1"' });
  await openPollingPage();
  const first = browse().getByText('文件 01.txt');
  await advancePoll();
  expect(vi.mocked(listFiles).mock.lastCall?.[1]).toBe('"v1"');
  expect(browse().getByText('文件 01.txt')).toBe(first);
  expect(getDiskInfo).toHaveBeenCalledTimes(1);
  listSource.mockResolvedValue({ ...makeData(), etag: '"v1"' });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '刷新' })); });
  expect(vi.mocked(listFiles).mock.lastCall?.[1]).toBeUndefined();
  expect(getDiskInfo).toHaveBeenCalledTimes(2);
});

it('does not accept validators from aborted file-list responses', async () => {
  listSource.mockResolvedValue({ ...makeData(), etag: '"v1"' });
  await openPollingPage();
  let finish!: (value: FileFixture & { etag: string }) => void;
  listSource.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await advancePoll();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { finish({ ...makeData(), files: [], etag: '"aborted"' }); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '取消' })); });
  await advancePoll();
  expect(vi.mocked(listFiles).mock.lastCall?.[1]).toBe('"v1"');
  expect(browse().getByText('文件 01.txt')).toBeTruthy();
});

it('invalidates the validator after deletion even if the immediate resync fails', async () => {
  listSource.mockResolvedValue({ ...makeData(), etag: '"v1"' });
  await openPollingPage();
  listSource.mockRejectedValueOnce(new Error('resync failed'));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  expect(browse().queryByText('文件 01.txt')).toBeNull();
  listSource.mockResolvedValue({ ...makeData(), files: makeData().files.slice(1), etag: '"v2"' });
  await advancePoll();
  expect(vi.mocked(listFiles).mock.lastCall?.[1]).toBeUndefined();
  expect(browse().queryByText('文件 01.txt')).toBeNull();
});

it('refreshes disk state on its own interval while unchanged lists return 304', async () => {
  listSource.mockResolvedValueOnce({ ...makeData(), etag: '"v1"' }).mockResolvedValue({ notModified: true, etag: '"v1"' });
  await openPollingPage();
  const first = browse().getByText('文件 01.txt');
  vi.mocked(getDiskInfo).mockRejectedValueOnce(new Error('disk offline'));
  await advancePoll(DISK_REFRESH_INTERVAL_MS);
  expect(browse().getByText(/自动更新暂不可用/)).toBeTruthy();
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('90');
  vi.mocked(getDiskInfo).mockResolvedValue({ ...makeData(), disk_pct: 42 });
  await advancePoll(DISK_REFRESH_INTERVAL_MS);
  expect(browse().queryByText(/自动更新暂不可用/)).toBeNull();
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('42');
  expect(browse().getByText('文件 01.txt')).toBe(first);
  expect(vi.mocked(listFiles).mock.lastCall?.[1]).toBe('"v1"');
});

it('cancels disk polling during preview and rejects its stale response', async () => {
  await openPollingPage();
  let finish!: (value: FileFixture) => void;
  vi.mocked(getDiskInfo).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await advancePoll(DISK_REFRESH_INTERVAL_MS);
  const signal = vi.mocked(getDiskInfo).mock.calls[1][0];
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '预览 文件 01.txt' })); });
  expect(signal?.aborted).toBe(true);
  await act(async () => { finish({ ...makeData(), disk_pct: 42 }); });
  await advancePoll(DISK_REFRESH_INTERVAL_MS * 2);
  expect(getDiskInfo).toHaveBeenCalledTimes(2);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '关闭' })); });
  expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('90');
  await advancePoll(DISK_REFRESH_INTERVAL_MS);
  expect(getDiskInfo).toHaveBeenCalledTimes(3);
});

for (const results of [
  [{ path: '文件 01.txt', deleted: false, code: 'STORAGE_PERMISSION', error: 'private fallback' }],
  [],
  [{ path: 'wrong.txt', deleted: true }],
]) {
  it('keeps a single file when its batch response does not confirm deletion: ' + JSON.stringify(results), async () => {
    vi.mocked(deleteSelection).mockResolvedValueOnce({ results });
    openPage();
    await browse().findByText('文件 01.txt');
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('删除');
    expect(alert.textContent).not.toContain('private fallback');
    expect(browse().getByText('文件 01.txt')).toBeTruthy();
    expect(browse().queryByText('已删除 文件 01.txt')).toBeNull();
    expect(deleteSelection).toHaveBeenCalledWith([{ path: '文件 01.txt', folder: false, delete_version: deleteVersion }], expect.any(AbortSignal));
    expect(listFiles).toHaveBeenCalledTimes(1);
  });
}

it('keeps successful single-deletion feedback when the background resync fails', async () => {
  openPage(); await browse().findByText('文件 01.txt');
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '删除 文件 01.txt' })); });
  listSource.mockRejectedValueOnce(new Error('resync unavailable'));
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '确认删除 文件 01.txt' })); });
  expect(screen.queryByRole('checkbox', { name: '选择 文件 01.txt' })).toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
  expect(browse().getByText(/自动更新暂不可用/)).toBeTruthy();
  expect(browse().getByText(/文件 01.txt 已删除|已删除.*文件 01.txt/)).toBeTruthy();
});
