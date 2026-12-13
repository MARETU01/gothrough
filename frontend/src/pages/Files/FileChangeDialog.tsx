import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowUp, Folder } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { StatusMessage } from '@/components/StatusMessage';
import { useRemoteData } from '@/hooks/useRemoteData';
import { message, translateMessage, type Message } from '@/i18n/messages';
import { apiErrorDescriptor } from '@/services/errors';
import { changeFile, listFiles, type FileBrowserEntry, type FileListData } from '@/services/files';
import { useEditorDraft } from '@/contexts/EditorDraftContext';
import './FileChangeDialog.css';

export type ChangeTarget =
  | { action: 'folder' | 'text'; directory: string }
  | { action: 'rename' | 'move'; file: FileBrowserEntry };

const parent = (name: string) => name.split('/').slice(0, -1).join('/');

function FolderPicker({ directory, select, busy }: { directory: string; select: (path: string) => void; busy: boolean }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const load = useCallback(async (signal?: AbortSignal) => {
    const response = await listFiles(signal, undefined, { directory, page, pageSize: 100, sort: 'name_asc', search: '' });
    if (response.notModified || response.directory !== directory) throw new Error('errors.FILE_INACCESSIBLE');
    return response;
  }, [directory, page]);
  const { data, error, loading } = useRemoteData<FileListData | null>(load, null);
  const current = data?.directory === directory && data.page === page ? data : null;
  return <div className="file-destinations">
    {directory && <Button type="button" variant="ghost" disabled={busy} onClick={() => select(parent(directory))}><ArrowUp />{t('browser.up')}</Button>}
    {loading ? <StatusMessage tone="loading">{t('正在加载文件列表…')}</StatusMessage> :
      error ? <StatusMessage tone="error">{translateMessage(error)}</StatusMessage> :
      current && <>
        {current.files.filter(file => file.folder).map(file =>
          <Button type="button" variant="ghost" key={file.name} disabled={busy} onClick={() => select(file.name)}><Folder />{file.label}</Button>)}
        {!current.folder_count && <p>{t('change.noFolders')}</p>}
        {current.folder_count > 100 && <div>
          <Button type="button" variant="outline" disabled={busy || page === 1} onClick={() => setPage(page - 1)}>{t('上一页')}</Button>
          <Button type="button" variant="outline" disabled={busy || page * 100 >= current.folder_count} onClick={() => setPage(page + 1)}>{t('下一页')}</Button>
        </div>}
      </>}
  </div>;
}

export function FileChangeDialog({ target, onClose, onSuccess }: {
  target: ChangeTarget; onClose: () => void; onSuccess: (name: string) => void;
}) {
  const { t } = useTranslation();
  const { drafts } = useEditorDraft();
  const title = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const request = useRef<AbortController | null>(null);
  const { action } = target;
  const source = 'file' in target ? target.file.name : '';
  const original = source.split('/').pop() ?? '';
  const [name, setName] = useState(action === 'text' ? t('change.untitled') : original);
  const [directory, setDirectory] = useState('directory' in target ? target.directory : parent(source));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Message>('');
  const filename = action === 'move' ? original : name.trim();
  const destination = directory ? directory + '/' + filename : filename;
  const hasDraft = drafts.has(source) || drafts.has(destination);
  const disabled = busy || hasDraft || !filename || destination === source;

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const node = dialog.current!;
    node.showModal();
    const field = input.current;
    if (field) {
      field.focus();
      const dot = field.value.lastIndexOf('.');
      field.setSelectionRange(0, dot > 0 ? dot : field.value.length);
    }
    return () => { request.current?.abort(); node.close(); previous?.focus(); };
  }, []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (disabled || request.current) return;
    if (/[\\/]/.test(filename) || filename === '.' || filename === '..') {
      setError(message('errors.INVALID_FILE_CHANGE'));
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError('');
    try {
      const result = await changeFile({
        action, directory: action === 'rename' ? undefined : directory,
        name: action === 'move' ? undefined : filename,
        source: source || undefined, delete_version: 'file' in target ? target.file.delete_version : undefined,
      }, controller.signal);
      if (!controller.signal.aborted) onSuccess(result.name);
    } catch (reason) {
      if (!controller.signal.aborted) { setBusy(false); setError(apiErrorDescriptor(reason)); }
    } finally { request.current = null; }
  }

  return <dialog ref={dialog} className="file-change" aria-labelledby={title}
    onCancel={event => { event.preventDefault(); if (!busy) onClose(); }}>
    <form onSubmit={submit}>
      <h2 id={title}>{t('change.' + action)}</h2>
      {source && <p>{source}</p>}
      {action !== 'rename' && <p>{t('change.location', { path: directory || t('browser.root') })}</p>}
      {action === 'move' ? <FolderPicker key={directory} directory={directory} busy={busy}
        select={path => { setDirectory(path); setError(''); }} /> :
        <label>{t(action === 'folder' ? 'change.folderName' : '文件名')}
          <input ref={input} value={name} required disabled={busy} autoComplete="off" onChange={event => { setName(event.target.value); setError(''); }} />
        </label>}
      {action === 'text' && <p>{t('change.textHint')}</p>}
      {hasDraft ? <StatusMessage tone="error">{t('change.draft')}</StatusMessage> :
        error && <StatusMessage tone="error">{translateMessage(error)}</StatusMessage>}
      <div className="app-dialog-actions">
        <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>{t('取消')}</Button>
        <Button type="submit" disabled={disabled}>{t(busy ? '处理中…' : action === 'move' ? 'change.here' : action === 'rename' ? 'change.rename' : 'change.create')}</Button>
      </div>
    </form>
  </dialog>;
}
