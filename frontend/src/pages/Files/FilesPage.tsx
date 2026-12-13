import { message, translateMessage, type Message } from '@/i18n/messages';
import { useTranslation } from 'react-i18next';
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { deleteSelection, downloadFileUrl, downloadSelectionUrl, getDiskInfo, listFiles, type DiskInfo, type FileListData, type FileBrowserEntry, type DeleteSelectionResult } from '@/services/files';
import { apiErrorDescriptor } from '@/services/errors';
import { NOT_MODIFIED, useRemoteData, type RemoteLoadContext } from '@/hooks/useRemoteData';
import { usePageTitle } from '@/hooks/usePageTitle';
import { Button } from '@/components/ui/button';
import { ConfirmPanel } from '@/components/ConfirmActions';
import { Select } from '@/components/ui/select';
import { StatusMessage } from '@/components/StatusMessage';
import { FilePreview } from '@/components/FilePreview';
import { ArrowUp, ChevronDown, ChevronRight, Download, File, Folder, FolderTree, FolderPlus, FilePlus, FolderInput, Pencil, Upload } from 'lucide-react';
import { DeleteAction } from '@/components/DeleteButton';
import { RefreshButton } from '@/components/RefreshButton';
import { Timestamp } from '@/components/Timestamp';
import { PageHeader } from '@/layouts/PageHeader';
import { useAutoRefresh } from '@/hooks/useAutoRefresh';
import { DISK_REFRESH_INTERVAL_MS, FILE_SEARCH_DELAY_MS, FILES_REFRESH_INTERVAL_MS } from '@/config/files';
import { FileSelectionBar } from './FileSelectionBar';
import { FileChangeDialog, type ChangeTarget } from './FileChangeDialog';
import { FileExplorer } from './FileExplorer';
import { FileWorkspaceTabs } from './FileWorkspaceTabs';
import { useFileWorkspace } from './useFileWorkspace';
import './FilesPage.css';
import './FileWorkspace.css';

const PAGE_SIZE = 20;
type BrowserEntry = FileBrowserEntry;

export default function FilesPage() {
  const { t, i18n } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  const [searchInput, setSearchInput] = useState('');
  // Each edit is a new request, even when returning to a term whose request was cancelled.
  const [draftQuery, setDraftQuery] = useState({ text: '' });
  const [query, setQuery] = useState(draftQuery);
  const [sort, setSort] = useState('mtime_desc');
  const [page, setPage] = useState(1);
  const [diskExpanded, setDiskExpanded] = useState(false);
  const [explorerExpanded, setExplorerExpanded] = useState(false);
  const [rootListing, setRootListing] = useState<FileListData | null>(null);
  const [treeRevision, setTreeRevision] = useState(0);
  const diskDetailsId = useId();
  const explorerId = useId();
  const workspace = useFileWorkspace();
  const requestedDirectory = searchParams.get('dir') ?? '';
  const requestKey = JSON.stringify([requestedDirectory, query.text, sort, page]);
  const [acceptedRequestKey, setAcceptedRequestKey] = useState('');
  const searchDebouncing = draftQuery !== query;
  const staleResults = searchDebouncing || requestKey !== acceptedRequestKey;
  useEffect(() => {
    if (!searchDebouncing) return;
    const timer = window.setTimeout(() => {
      setQuery(draftQuery);
      setPage(1);
    }, FILE_SEARCH_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [draftQuery, searchDebouncing]);
  const SORT_OPTIONS = [
    ['mtime_desc', t("最近修改 ↓")], ['mtime_asc', t("最近修改 ↑")],
    ['size_desc', t("文件大小 ↓")], ['size_asc', t("文件大小 ↑")],
    ['name_asc', t("文件名 A→Z")], ['name_desc', t("文件名 Z→A")],
  ] as const;

  usePageTitle(t("已上传文件 - GoThrough"));
  const etag = useRef<string | undefined>(undefined);
  const acceptedKey = useRef('');
  const forceScan = useRef(false);
  const loadFiles = useCallback(async (signal?: AbortSignal, context?: RemoteLoadContext) => {
    const revalidate = forceScan.current;
    forceScan.current = false;
    const result = await listFiles(signal, context?.background && acceptedKey.current === requestKey ? etag.current : undefined,
      { directory: requestedDirectory, search: query.text, sort, page, pageSize: PAGE_SIZE, ...(revalidate ? { refresh: true } : {}) });
    context?.onAccepted(() => {
      etag.current = result.etag;
      acceptedKey.current = requestKey;
      setAcceptedRequestKey(requestKey);
      if (!result.notModified && !result.directory && !query.text && result.page === 1) setRootListing(result);
    });
    return result.notModified ? NOT_MODIFIED : result;
  }, [requestedDirectory, query, sort, page, requestKey]);
  const { data, setData, loading, error, setError, backgroundError, refresh, cancel, cancelBackground, mounted } =
    useRemoteData<FileListData | null>(loadFiles, null);
  const listingBusy = loading || searchDebouncing;
  const { data: disk, loading: diskLoading, error: diskError, backgroundError: diskBackgroundError, refresh: refreshDisk, cancel: cancelDisk, cancelBackground: cancelDiskBackground } =
    useRemoteData<DiskInfo | null>(getDiskInfo, null);
  const [notice, setNotice] = useState<Message>('');
  const [confirming, setConfirming] = useState<BrowserEntry | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);
  const previewing = workspace.active;
  const workspaceConfirming = workspace.closing !== null || workspace.navigation !== null;
  const unconfirmedWorkspaceSave = [...workspace.drafts.values()].some(draft => draft.operation) || workspace.busy;
  const confirmWorkspaceMessage = workspace.navigation
    ? workspace.drafts.size > 1 ? 'workspace.leaveDrafts' : unconfirmedWorkspaceSave ? 'edit.discardUnconfirmed' : 'edit.discard'
    : workspace.closing && workspace.drafts.get(workspace.closing)?.operation ? 'workspace.discardUnconfirmedTab' : 'workspace.discardTab';
  const deleteInProgress = useRef(false);
  const deleteController = useRef<AbortController | null>(null);
  useEffect(() => () => deleteController.current?.abort(), []);
  const selectionScope = JSON.stringify([requestKey, data?.directory, data?.page]);
  const [selection, setSelection] = useState<{ scope: string; entries: BrowserEntry[] }>({ scope: '', entries: [] });
  const selected = !staleResults && selection.scope === selectionScope ? selection.entries : [];
  const [bulkConfirming, setBulkConfirming] = useState(false);
  const [bulkDeleting, setBulkDeleting] = useState(false);
  const [bulkFailures, setBulkFailures] = useState<{ name: string; error: Message }[]>([]);
  // A changed query (including browser history) starts a fresh selection. The
  // scope check hides it immediately, before this cleanup effect runs.
  useEffect(() => {
    // oxlint-disable-next-line react/set-state-in-effect
    setSelection(current => current.scope === selectionScope ? current : { scope: selectionScope, entries: [] });
    setBulkConfirming(false);
    setBulkFailures([]);
  }, [selectionScope]);
  const [change, setChange] = useState<ChangeTarget | null>(null);
  const autoPaused = !!change || confirming !== null || deleting !== null || previewing !== null || selected.length > 0 || bulkDeleting;
  const mutationBusy = deleting !== null || bulkDeleting;
  const resultActionsDisabled = mutationBusy || staleResults;
  function clearSelection() {
    if (bulkFailures.length) setError('');
    setSelection({ scope: selectionScope, entries: [] });
    setBulkConfirming(false);
    setBulkFailures([]);
  }
  function toggleSelection(file: BrowserEntry) {
    if (resultActionsDisabled || bulkConfirming) return;
    stopBackground();
    setConfirming(null);
    setSelection({ scope: selectionScope, entries: selected.some(entry => entry.name === file.name)
      ? selected.filter(entry => entry.name !== file.name) : [...selected, file] });
    setBulkFailures([]);
    if (bulkFailures.length) setError('');
  }
  const autoRefresh = useCallback(async () => {
    if (deleteInProgress.current || window.getSelection()?.isCollapsed === false) return;
    await refresh({ background: true });
  }, [refresh]);
  useAutoRefresh(autoRefresh, FILES_REFRESH_INTERVAL_MS, !listingBusy && !autoPaused, cancelBackground);
  const autoRefreshDisk = useCallback(async () => {
    if (deleteInProgress.current || window.getSelection()?.isCollapsed === false) return;
    await refreshDisk({ background: true });
  }, [refreshDisk]);
  useAutoRefresh(autoRefreshDisk, DISK_REFRESH_INTERVAL_MS, !diskLoading && !autoPaused, cancelDiskBackground);

  function stopBackground() { cancelBackground(); cancelDiskBackground(); }
  async function refreshAll() { await Promise.all([refresh(), refreshDisk()]); }

  function refreshExplorer() {
    if (requestedDirectory || query.text || page !== 1) setRootListing(null);
    setTreeRevision(revision => revision + 1);
  }

  function manualRefresh() {
    if (deleteInProgress.current || searchDebouncing) return;
    clearSelection();
    setConfirming(null);
    forceScan.current = true;
    refreshExplorer();
    void refreshAll();
  }

  function refreshAfterEdit() {
    etag.current = undefined;
    refreshExplorer();
    void refreshAll();
  }

  const directory = staleResults && requestedDirectory !== data?.directory ? requestedDirectory : data?.directory ?? requestedDirectory;
  const searching = draftQuery.text.length > 0;
  const breadcrumbs = directory ? directory.split('/') : [];

  function changeSearch(input: string) {
    setSearchInput(input);
    const text = input.trim();
    if (text === draftQuery.text) return;
    clearSelection();
    setConfirming(null);
    cancel();
    setDraftQuery({ text });
  }

  function clearSearch() {
    setSearchInput('');
    if (draftQuery.text || query.text || searchDebouncing) {
      const empty = { text: '' };
      setDraftQuery(empty);
      setQuery(empty);
    }
    setPage(1);
  }

  function openDirectory(name: string) {
    if (deleteInProgress.current) return;
    clearSelection();
    clearSearch();
    setConfirming(null);
    setSearchParams(previous => {
      const next = new URLSearchParams(previous);
      if (name) next.set('dir', name);
      else next.delete('dir');
      return next;
    });
  }

  function exploreDirectory(name: string) {
    workspace.select(null);
    setExplorerExpanded(false);
    openDirectory(name);
  }

  function openPreview(name: string, origin: HTMLButtonElement) {
    stopBackground();
    setBulkConfirming(false);
    setExplorerExpanded(false);
    workspace.select(name, origin);
  }

  const folderCount = data?.folder_count ?? 0;
  const totalEntries = data?.total ?? 0;
  const totalFiles = data?.total_files ?? 0;
  const totalPages = data?.total_pages ?? 1;
  const currentPage = data?.page ?? 1;
  const pageFiles = data?.files ?? [];
  const firstPage = Math.max(1, Math.min(currentPage - 3, totalPages - 6));
  const pages = Array.from({ length: Math.min(7, totalPages) }, (_, index) => firstPage + index);
  const diskPercent = Math.min(100, Math.max(0, disk?.disk_pct ?? 0));

  function startChange(target: ChangeTarget) {
    stopBackground();
    clearSelection();
    setConfirming(null);
    setChange(target);
  }

  function finishChange(name: string) {
    if (!change) return;
    setChange(null);
    if ('file' in change) workspace.relocate(change.file.name, name);
    if (change.action === 'text') workspace.select(name, undefined, true);
    setNotice(message('change.done.' + change.action, { name }));
    refreshAfterEdit();
  }

  function deletionFailure(result?: DeleteSelectionResult): Message {
    return result?.code && i18n.exists('errors.' + result.code)
      ? message('errors.' + result.code) : result?.error ?? message('errors.FILE_DELETE_FAILED');
  }

  async function handleDelete(requested: FileBrowserEntry[], bulk = false) {
    if (staleResults || deleteInProgress.current || !requested.length || requested.some(entry => !entry.delete_version) ||
      (bulk ? !bulkConfirming : confirming !== requested[0])) return;
    const entries = [...requested];
    const name = entries[0].name;
    if (!bulk) clearSelection();
    deleteInProgress.current = true;
    const controller = new AbortController();
    deleteController.current = controller;
    setDeleting(bulk ? null : name);
    setBulkDeleting(bulk);
    setError(''); setNotice(''); setBulkFailures([]);
    cancel(); cancelDisk();
    try {
      const response = await deleteSelection(entries.map(entry => ({ path: entry.name, folder: entry.folder, delete_version: entry.delete_version })), controller.signal);
      if (!mounted.current) return;
      const results = new Map(response.results.map(result => [result.path, result]));
      const failed = entries.filter(entry => !results.get(entry.name)?.deleted);
      const deleted = entries.filter(entry => results.get(entry.name)?.deleted);
      const changed = (entry: BrowserEntry) => results.get(entry.name)?.code === 'SELECTION_CHANGED';
      const hasChanges = failed.some(changed);
      if (hasChanges) forceScan.current = true;
      if (bulk) {
        setSelection({ scope: selectionScope, entries: failed.filter(entry => !changed(entry)) });
        setBulkConfirming(false);
        setBulkFailures(failed.map(entry => ({ name: entry.name, error: deletionFailure(results.get(entry.name)) })));
        if (deleted.length) setNotice(message('batch.deleted', { count: deleted.length }));
        if (failed.length) setError(message(hasChanges ? 'batch.failedWithChange' : 'batch.failed', { count: failed.length }));
      } else {
        if (failed.length) {
          setError(message('files.deleteFailed', { name, error: deletionFailure(results.get(name)) }));
          if (!changed(entries[0])) return;
        } else setNotice(message('files.deleted', { name }));
        setConfirming(null);
      }
      const removeDeleted = (previous: FileListData | null) => previous ? {
        ...previous, files: previous.files.filter(file => !deleted.some(entry =>
          file.name === entry.name || (entry.folder && file.name.startsWith(entry.name + '/')))),
      } : previous;
      setData(removeDeleted);
      setRootListing(removeDeleted);
      refreshExplorer();
      etag.current = undefined;
      // Both actions resync without clearing their success or per-item feedback.
      await Promise.all([refresh({ background: true }), refreshDisk({ background: true })]);
    } catch (err) {
      if (mounted.current) {
        setError(message('files.deleteUnconfirmed', { error: apiErrorDescriptor(err) }));
        forceScan.current = true;
        etag.current = undefined;
        refreshExplorer();
        await Promise.all([refresh({ background: true }), refreshDisk({ background: true })]);
        if (bulk) setBulkConfirming(false);
      }
    } finally {
      deleteController.current = null;
      deleteInProgress.current = false;
      if (mounted.current) { setDeleting(null); setBulkDeleting(false); }
    }
  }

  return (
    <main className="files-page content-page">
      <div className="content-container">
        <PageHeader
          title={t("已上传文件")}
          description={autoPaused ? t("操作期间暂停自动更新") : t('files.interval', { seconds: FILES_REFRESH_INTERVAL_MS / 1000 })}
          actions={<>
            <RefreshButton loading={listingBusy || diskLoading} disabled={mutationBusy} onClick={manualRefresh} />
            <Button asChild><Link to="/upload"><Upload aria-hidden="true" />{t("上传文件")}</Link></Button>
          </>}
        />
        <div className="file-workspace">
          <Button type="button" className="workspace-explorer-toggle" variant="outline" aria-expanded={explorerExpanded} aria-controls={explorerId}
            onClick={() => setExplorerExpanded(value => !value)}><FolderTree aria-hidden="true" />{t('workspace.explorer')}</Button>
          <div className="workspace-sidebar" id={explorerId} data-expanded={explorerExpanded}>
            <FileExplorer directory={directory} active={previewing} revision={treeRevision} root={rootListing}
              browserListing={!query.text && !staleResults && data?.page === 1 ? data : null}
              browserDirectory={!query.text && page === 1 ? requestedDirectory : undefined} browserLoading={loading} initialLoading={!data && loading}
              disabled={mutationBusy || workspace.busy || workspaceConfirming}
              onDirectory={exploreDirectory} onPreview={openPreview} />
          </div>
          <div className="workspace-main">
            <FileWorkspaceTabs workspace={workspace} disabled={mutationBusy} />
            {workspaceConfirming && <div className="workspace-confirm">
              <ConfirmPanel message={t(confirmWorkspaceMessage, { name: workspace.closing })}
                disabled={workspace.busy} confirmLabel={t('edit.discardConfirm')} cancelLabel={t('edit.keepEditing')}
                onConfirm={workspace.navigation?.discard ?? workspace.discardAndClose}
                onCancel={() => {
                  if (workspace.navigation) {
                    workspace.navigation.cancel();
                    workspace.tabButtons.current.get(previewing)?.focus();
                  } else workspace.cancelClose();
                }} />
            </div>}
        <div className="workspace-view workspace-browser" id={workspace.id + '-panel-0'} role="tabpanel"
          aria-labelledby={workspace.id + '-tab-0'} hidden={previewing !== null} inert={workspaceConfirming}>
        <div className="files-location">
          <nav className="files-breadcrumbs" aria-label={t('browser.path')}>
            <button type="button" disabled={mutationBusy} aria-current={!directory ? 'page' : undefined} onClick={() => openDirectory('')}>{t('browser.root')}</button>
            {breadcrumbs.map((part, index) => <span key={index}>
              <ChevronRight aria-hidden="true" />
              <button type="button" disabled={mutationBusy} aria-current={index === breadcrumbs.length - 1 ? 'page' : undefined} onClick={() => openDirectory(breadcrumbs.slice(0, index + 1).join('/'))}>{part}</button>
            </span>)}
          </nav>
          {directory && <Button type="button" variant="outline" disabled={mutationBusy} onClick={() => openDirectory(breadcrumbs.slice(0, -1).join('/'))}><ArrowUp aria-hidden="true" />{t('browser.up')}</Button>}
          <div className="files-create">
            <Button type="button" variant="outline" disabled={resultActionsDisabled} onClick={() => startChange({ action: 'folder', directory })}><FolderPlus />{t('change.folder')}</Button>
            <Button type="button" variant="outline" disabled={resultActionsDisabled} onClick={() => startChange({ action: 'text', directory })}><FilePlus />{t('change.text')}</Button>
          </div>
        </div>
        {change && <FileChangeDialog target={change} onClose={() => setChange(null)} onSuccess={finishChange} />}
        <div className="files-toolbar">
          <input type="search" disabled={mutationBusy} aria-label={t("搜索文件名")} placeholder={t("搜索文件名…")} value={searchInput} onChange={event => changeSearch(event.target.value)} />
          <Select disabled={mutationBusy || searchDebouncing} aria-label={t("文件排序")} value={sort} onChange={event => { clearSelection(); setSort(event.target.value); setPage(1); setConfirming(null); }}>
            {SORT_OPTIONS.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </Select>
          <span className="files-count">{folderCount > 0 ? t('browser.count', { folders: folderCount, files: totalEntries - folderCount }) : t('files.count', { count: totalEntries })}{searching && data ? t('files.total', { count: totalFiles }) : ''}</span>
        </div>
        {searching && <p className="files-sync-note">{t('browser.searchHint')}</p>}
        {diskError && <StatusMessage tone="error" action={<RefreshButton loading={diskLoading} disabled={mutationBusy} onClick={() => void refreshDisk()} label={t("重新加载")} />}>{translateMessage(diskError)}</StatusMessage>}
        {disk && <section className="files-disk" aria-label={t("服务器存储空间")}>
          <Button type="button" variant="ghost" className="files-disk-toggle" aria-expanded={diskExpanded} aria-controls={diskDetailsId}
            onClick={() => setDiskExpanded(expanded => !expanded)}>
            <span>{t('files.freeSpaceSummary', { space: disk.disk_free_display })}</span><ChevronDown aria-hidden="true" />
          </Button>
          <div id={diskDetailsId} className={`files-disk-details${diskExpanded ? ' is-expanded' : ''}`}>
            <dl>
              <div><dt>{t("上传文件总大小")}</dt><dd>{data?.total_size_display ?? '—'}</dd></div>
              <div><dt>{t("磁盘可用空间")}</dt><dd>{disk.disk_free_display}</dd></div>
              <div><dt>{t("磁盘已用 / 总容量")}</dt><dd>{disk.disk_used_display} / {disk.disk_total_display}</dd></div>
            </dl>
            <div className="files-disk-meter">
              <div className="files-meter-label"><span>{t("磁盘使用率")}</span><strong>{diskPercent.toFixed(1)}%</strong></div>
              <div className={`files-meter${disk.disk_pct_warning ? ' warning' : ''}`} role="progressbar" aria-label={t("磁盘使用率")} aria-valuemin={0} aria-valuemax={100} aria-valuenow={diskPercent}><div style={{ width: `${diskPercent}%` }} /></div>
            </div>
          </div>
          {disk.disk_pct_warning && <p className="files-warning">{t("磁盘使用率已超过 85%，请及时清理文件。")}</p>}
        </section>}
        {mutationBusy && <div className="files-deletion-status"><StatusMessage tone="loading" action={<Button type="button" variant="outline" onClick={() => deleteController.current?.abort()}>{t('files.stopDeletion')}</Button>}>{t('files.deletingHint')}</StatusMessage></div>}
        {error && <StatusMessage tone="error" action={<RefreshButton loading={listingBusy} disabled={mutationBusy} onClick={manualRefresh} label={t("重新加载")} />}>{translateMessage(error)}</StatusMessage>}
        <div aria-live="polite">
          {notice && <StatusMessage tone="success">{translateMessage(notice)}</StatusMessage>}
          {listingBusy && <StatusMessage tone="loading">{t(data && staleResults ? 'files.updatingResults' : "正在加载文件列表…")}</StatusMessage>}
        </div>
        {(backgroundError || diskBackgroundError) && <p className="files-sync-note" role="status">{t("自动更新暂不可用，已保留当前内容，将稍后重试。")}</p>}
        {data && <section aria-label={t("文件列表")} aria-busy={listingBusy}>
          <FileSelectionBar names={selected.map(entry => entry.name)} pageNames={pageFiles.map(entry => entry.name)} disabled={listingBusy || resultActionsDisabled} deleteDisabled={selected.some(entry => !entry.delete_version)} confirming={bulkConfirming && !staleResults} busy={bulkDeleting}
            onSelectAll={() => { stopBackground(); setConfirming(null); setBulkFailures([]); if (bulkFailures.length) setError(''); setSelection({ scope: selectionScope, entries: [...pageFiles] }); }}
            onClear={clearSelection} onRequest={() => { stopBackground(); setConfirming(null); setBulkConfirming(true); }}
            onCancel={() => setBulkConfirming(false)} onConfirm={() => void handleDelete(selected, true)} />
          {!staleResults && bulkFailures.length > 0 && <ul className="files-selection-failures">{bulkFailures.map(failure => <li key={failure.name}>{failure.name}: {translateMessage(failure.error)}</li>)}</ul>}
          {pageFiles.length > 0 ? <div className="files-table-scroll"><table role="table">
            <thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col" className="files-select">{t("batch.selection")}</th><th role="columnheader" scope="col">{t("文件名")}</th><th role="columnheader" scope="col">{t("大小")}</th><th role="columnheader" scope="col">{t("修改时间")}</th><th role="columnheader" scope="col">{t("操作")}</th></tr></thead>
            <tbody role="rowgroup">{pageFiles.map(file => <tr role="row" key={file.name}>
              <td role="cell" className="files-select"><label><input type="checkbox" aria-label={t('batch.select', { name: file.name })}
                checked={selected.some(entry => entry.name === file.name)} disabled={resultActionsDisabled || bulkConfirming || loading} onChange={() => toggleSelection(file)} /></label></td>
              <td role="cell" className="files-name">{file.folder ? <button type="button" className="files-folder-link" disabled={resultActionsDisabled} aria-label={t('browser.open', { name: file.name })} onClick={() => openDirectory(file.name)}><Folder aria-hidden="true" /><span>{file.label}</span></button> : <button type="button" className="files-folder-link files-file-label" disabled={resultActionsDisabled} onClick={event => openPreview(file.name, event.currentTarget)}><File aria-hidden="true" /><span>{file.label}</span></button>}</td><td role="cell" className="files-size" data-label={t('大小')}>{file.size_display}</td><td role="cell" className="files-time" data-label={t('修改时间')}>{file.folder ? '—' : <Timestamp value={file.mtime} />}</td>
              <td role="cell">{file.folder ? <div className="files-action-controls"><Button asChild variant="outline"><a href={staleResults ? undefined : downloadSelectionUrl([file.name])} role={staleResults ? 'link' : undefined} aria-disabled={staleResults || undefined} download aria-label={t('folders.download', { name: file.name })}><Download aria-hidden="true" />{t('folders.zip')}</a></Button></div> : <div className="files-row-actions"><div className="files-action-controls">
                <Button type="button" variant="outline" aria-label={t('preview.open', { name: file.name })} disabled={resultActionsDisabled} onClick={event => openPreview(file.name, event.currentTarget)}>{t('preview.button')}</Button>
                <Button asChild variant="outline"><a href={staleResults ? undefined : downloadFileUrl(file.name)} role={staleResults ? 'link' : undefined} aria-disabled={staleResults || undefined} download aria-label={t('files.download', { name: file.name })}><Download aria-hidden="true" />{t("下载")}</a></Button>
                {(['rename', 'move'] as const).map(action => {
                  const label = t('change.' + action + 'File', { name: file.name });
                  return <Button key={action} type="button" size="icon-sm" variant="outline" title={label} aria-label={label}
                    disabled={resultActionsDisabled || !file.delete_version} onClick={() => startChange({ action, file })}>
                    {action === 'rename' ? <Pencil /> : <FolderInput />}
                  </Button>;
                })}
                <DeleteAction confirming={confirming?.name === file.name && !staleResults} disabled={resultActionsDisabled || !file.delete_version} busy={deleting === file.name} label={t('files.delete', { name: file.name })} confirmLabel={t('files.confirmDelete', { name: file.name })} onRequest={() => { stopBackground(); clearSelection(); setConfirming(file); }} onConfirm={() => { if (confirming?.name === file.name) void handleDelete([confirming]); }} onCancel={() => setConfirming(null)} />
              </div><div className="files-actions-sizing" aria-hidden="true">
                <Button asChild variant="outline"><span>{t('preview.button')}</span></Button>
                <Button asChild variant="outline"><span><Download aria-hidden="true" />{t('下载')}</span></Button>
                <Button asChild variant="destructive"><span>{t('确认删除')}</span></Button>
                <Button asChild variant="ghost"><span>{t('取消')}</span></Button>
              </div>
              </div>}</td>
            </tr>)}</tbody>
          </table></div> : !staleResults && <div className="files-empty">{!searching && directory ? t('change.empty') : totalFiles === 0 ? <>{t("还没有上传文件，先去")}<Link to="/upload">{t("上传文件")}</Link>{t("吧。")}</> : <>{t("没有找到匹配的文件。")}<Button type="button" onClick={clearSearch}>{t("清除搜索")}</Button></>}</div>}
          {totalPages > 1 && <nav className="files-pagination" aria-label={t("文件列表分页")}>
            <Button type="button" disabled={resultActionsDisabled || currentPage === 1} onClick={() => { clearSelection(); setPage(currentPage - 1); setConfirming(null); }}>{t("上一页")}</Button>
            {pages.map(number => <Button type="button" disabled={resultActionsDisabled} variant={number === currentPage ? "default" : "outline"} key={number} aria-label={t('files.page', { number })} aria-current={number === currentPage ? 'page' : undefined} onClick={() => { clearSelection(); setPage(number); setConfirming(null); }}>{number}</Button>)}
            <Button type="button" disabled={resultActionsDisabled || currentPage === totalPages} onClick={() => { clearSelection(); setPage(currentPage + 1); setConfirming(null); }}>{t("下一页")}</Button>
            <span>{t('files.pages', { current: currentPage, total: totalPages })}</span>
          </nav>}
        </section>}
        </div>
        {workspace.names.map((name, index) => <div key={name} className="workspace-view" id={workspace.id + '-panel-' + (index + 1)}
          role="tabpanel" aria-labelledby={workspace.id + '-tab-' + (index + 1)} hidden={name !== previewing} inert={workspaceConfirming}>
          {name === previewing && <FilePreview inline name={name} startEditing={workspace.startEditing} onClose={() => workspace.close(name)} onSaved={refreshAfterEdit} onBusyChange={workspace.setBusy} />}
        </div>)}
          </div>
        </div>
      </div>
    </main>
  );
}
