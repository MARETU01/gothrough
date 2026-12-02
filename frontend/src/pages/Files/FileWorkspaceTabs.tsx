import { File, FileText, Files, Film, Image, Music, Table2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import type { useFileWorkspace } from './useFileWorkspace';

export function WorkspaceFileIcon({ name }: { name: string }) {
  const extension = name.toLowerCase().split('.').at(-1);
  const Icon = /^(png|jpe?g|gif|webp|bmp|avif|ico)$/.test(extension ?? '') ? Image
    : /^(xlsx|csv|tsv)$/.test(extension ?? '') ? Table2
    : /^(mp4|webm|mov|m4v|ogv)$/.test(extension ?? '') ? Film
    : /^(mp3|wav|ogg|flac|m4a|aac)$/.test(extension ?? '') ? Music
    : /^(txt|md|json|yaml|log|pdf)$/.test(extension ?? '') ? FileText : File;
  return <Icon aria-hidden="true" />;
}

export function FileWorkspaceTabs({ workspace, disabled }: { workspace: ReturnType<typeof useFileWorkspace>; disabled: boolean }) {
  const { t } = useTranslation();
  const { id, active, names, drafts, busy, navigation, closing, tabButtons, select, requestClose } = workspace;
  const unavailable = disabled || busy || !!navigation || closing !== null;
  const entries = [null, ...names];
  return <div role="tablist" aria-label={t('workspace.tabs')} className="workspace-tabs">
    {entries.map((name, index) => {
      const selected = name === active;
      const label = name ?? t('文件列表');
      const dirty = name !== null && drafts.has(name);
      return <div role="presentation" className="workspace-tab" data-active={selected} key={name ?? ''}>
        <button type="button" role="tab" id={id + '-tab-' + index} aria-controls={id + '-panel-' + index}
          aria-selected={selected} aria-label={label} aria-description={dirty ? t('workspace.unsaved') : undefined}
          title={label} tabIndex={selected ? 0 : -1} aria-disabled={unavailable || undefined}
          ref={element => { if (element) tabButtons.current.set(name, element); else tabButtons.current.delete(name); }}
          onClick={() => { if (!unavailable) select(name); }}
          onKeyDown={event => {
            const key = event.key;
            if (key === 'Delete' && name !== null) { event.preventDefault(); if (!unavailable) requestClose(name); return; }
            const next = key === 'Home' ? 0 : key === 'End' ? entries.length - 1
              : key === 'ArrowLeft' ? (index - 1 + entries.length) % entries.length
              : key === 'ArrowRight' ? (index + 1) % entries.length : -1;
            if (next !== -1) { event.preventDefault(); tabButtons.current.get(entries[next])?.focus(); }
          }}>
          {name === null ? <Files aria-hidden="true" /> : <WorkspaceFileIcon name={name} />}
          <span>{name?.split('/').at(-1) ?? label}</span>
          {dirty && <span className="workspace-unsaved" aria-hidden="true" />}
        </button>
        {name !== null && <Button type="button" className="workspace-tab-close" variant="ghost" size="icon-xs" tabIndex={-1}
          aria-label={t('workspace.close', { name })} disabled={unavailable} onClick={() => requestClose(name)}>
          <X aria-hidden="true" />
        </Button>}
      </div>;
    })}
  </div>;
}
