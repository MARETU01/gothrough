import { useCallback, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronDown, ChevronLeft, ChevronRight, Folder, FolderOpen, FolderTree } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { StatusMessage } from '@/components/StatusMessage';
import { useRemoteData } from '@/hooks/useRemoteData';
import { translateMessage } from '@/i18n/messages';
import { listFiles, type FileListData } from '@/services/files';
import { WorkspaceFileIcon } from './FileWorkspaceTabs';

interface ExplorerProps {
  directory: string;
  active: string | null;
  disabled: boolean;
  revision: number;
  root: FileListData | null;
  browserListing: FileListData | null;
  browserDirectory?: string;
  browserLoading: boolean;
  initialLoading: boolean;
  onDirectory: (name: string) => void;
  onPreview: (name: string, origin: HTMLButtonElement) => void;
}

export function FileExplorer(props: ExplorerProps) {
  const { t } = useTranslation();
  const [branches, setBranches] = useState<ReadonlyMap<string, boolean>>(() => new Map());
  return <nav className="files-explorer" aria-label={t('workspace.explorer')}>
    <h2><FolderTree aria-hidden="true" />{t('workspace.explorer')}</h2>
    <Button type="button" variant="ghost" className="explorer-root" disabled={props.disabled} onClick={() => props.onDirectory('')}>
      <FolderOpen aria-hidden="true" />{t('workspace.root')}
    </Button>
    <ExplorerLevel {...props} path="" branches={branches} onExpand={(name, open) => setBranches(current => new Map(current).set(name, open))} />
  </nav>;
}

interface LevelProps extends ExplorerProps {
  path: string;
  branches: ReadonlyMap<string, boolean>;
  onExpand: (name: string, open: boolean) => void;
}

function ExplorerLevel({ path, ...props }: LevelProps) {
  const { t } = useTranslation();
  const id = useId();
  const [page, setPage] = useState(1);
  const { root, browserListing, browserDirectory, browserLoading, initialLoading, revision } = props;
  const supplied = browserListing?.directory === path ? browserListing : path === '' ? root : null;
  const fromBrowser = page === 1 && (
    path === browserDirectory || (path === '' && (root !== null || initialLoading))
  );
  const load = useCallback(async (signal?: AbortSignal) => {
    if (fromBrowser) return null;
    const result = await listFiles(signal, undefined, { directory: path, search: '', sort: 'name_asc', page, pageSize: 20 });
    return result.notModified || result.directory !== path ? null : result;
  // Invalidate opened branches after edits, deletions or explicit refresh.
  // oxlint-disable-next-line react/exhaustive-deps
  }, [fromBrowser, path, page, revision]);
  const remote = useRemoteData<FileListData | null>(load, null);
  const data = fromBrowser ? supplied : remote.data;
  const loading = fromBrowser ? browserLoading && !supplied : remote.loading;
  const error = fromBrowser ? '' : remote.error;
  const entries = data?.files ?? [];
  return <>
    {error && <StatusMessage tone="error" action={<Button variant="outline" size="sm" onClick={() => void remote.refresh()}>{t('preview.retry')}</Button>}>{translateMessage(error)}</StatusMessage>}
    {loading && <p className="explorer-status" role="status">{t('workspace.loading')}</p>}
    {!loading && !error && !entries.length && (!fromBrowser || data) && <p className="explorer-status">{t('workspace.empty')}</p>}
    <ul className="explorer-entries" aria-busy={loading}>
      {entries.map((entry, index) => {
        const open = props.branches.get(entry.name) ?? (props.directory === entry.name || props.directory.startsWith(entry.name + '/'));
        const branchId = id + '-' + index;
        return <li key={entry.name}>
          {entry.folder ? <>
            <div className="explorer-row">
              <Button type="button" size="icon-xs" variant="ghost" aria-expanded={open}
                aria-controls={open ? branchId : undefined} aria-label={t(open ? 'workspace.collapse' : 'workspace.expand', { name: entry.name })}
                disabled={props.disabled || loading} onClick={() => props.onExpand(entry.name, !open)}>
                {open ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
              </Button>
              <button type="button" className="explorer-entry" title={entry.name} aria-label={t('workspace.directory', { name: entry.name })}
                aria-current={props.directory === entry.name ? 'location' : undefined} disabled={props.disabled || loading} onClick={() => {
                  props.onExpand(entry.name, true);
                  props.onDirectory(entry.name);
                }}>{open ? <FolderOpen aria-hidden="true" /> : <Folder aria-hidden="true" />}<span>{entry.label}</span></button>
            </div>
            {open && <div className="explorer-branch" id={branchId}><ExplorerLevel {...props} path={entry.name} /></div>}
          </> : <button type="button" className="explorer-entry explorer-file" title={entry.name} aria-current={entry.name === props.active || undefined}
            aria-label={t('workspace.file', { name: entry.name })} disabled={props.disabled || loading}
            onClick={event => props.onPreview(entry.name, event.currentTarget)}><WorkspaceFileIcon name={entry.name} /><span>{entry.label}</span></button>}
        </li>;
      })}
    </ul>
    {data && data.total_pages > 1 && <div className="explorer-pagination">
      <Button type="button" variant="ghost" size="icon-xs" disabled={loading || data.page <= 1 || props.disabled} aria-label={t('workspace.previous')} onClick={() => setPage(data.page - 1)}><ChevronLeft aria-hidden="true" /></Button>
      <span>{data.page} / {data.total_pages}</span>
      <Button type="button" variant="ghost" size="icon-xs" disabled={loading || data.page >= data.total_pages || props.disabled} aria-label={t('workspace.next')} onClick={() => setPage(data.page + 1)}><ChevronRight aria-hidden="true" /></Button>
    </div>}
  </>;
}
