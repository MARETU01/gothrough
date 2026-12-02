import { useEffect, useId, useRef, type KeyboardEventHandler, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from './ui/button';
import './PreviewDialog.css';

interface PreviewSurfaceProps {
  title: string;
  downloadUrl: string;
  busy?: boolean;
  onClose: () => void;
  children: ReactNode;
  onKeyDown?: KeyboardEventHandler<HTMLElement>;
}

function PreviewContents({ title, downloadUrl, busy, onClose, children, titleId, modal }: PreviewSurfaceProps & { titleId?: string; modal?: boolean }) {
  const { t } = useTranslation();
  return <>
    <header className="preview-dialog-header">
      <h2 id={titleId}>{title}</h2>
      <div>
        <Button asChild variant="outline"><a href={downloadUrl} download>{t('下载')}</a></Button>
        <Button variant="outline" autoFocus={modal} disabled={busy} onClick={onClose}>{t('关闭')}</Button>
      </div>
    </header>
    <div className="preview-dialog-body">{children}</div>
  </>;
}

export function PreviewSurface({ inline, ...props }: PreviewSurfaceProps & { inline?: boolean }) {
  if (!inline) return <PreviewDialog {...props} />;
  return <div className="preview-inline" onKeyDown={event => {
    props.onKeyDown?.(event);
    if (event.key === 'Escape' && !event.defaultPrevented && !props.busy) {
      event.preventDefault();
      props.onClose();
    }
  }}>
    <PreviewContents {...props} />
  </div>;
}

// Native focus trapping, Escape, scroll lock and focus return for modal previews.
export function PreviewDialog(props: PreviewSurfaceProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const element = dialog.current!;
    element.showModal();
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => { element.close(); document.body.style.overflow = overflow; previous?.focus(); };
  }, []);
  return <dialog ref={dialog} className="preview-dialog" aria-labelledby={titleId} onKeyDown={props.onKeyDown} onCancel={event => { event.preventDefault(); if (!props.busy) props.onClose(); }}>
    <PreviewContents {...props} titleId={titleId} modal />
  </dialog>;
}
