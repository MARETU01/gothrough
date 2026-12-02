import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { EditorDraftContext, type EditorDraft } from './EditorDraftContext';

// Memory only, outside the access gate. Authentication expiry must not erase
// a draft, and its original version must survive to retain conflict detection.
export function EditorDraftProvider({ children }: { children: ReactNode }) {
  const [drafts, setDrafts] = useState<ReadonlyMap<string, EditorDraft>>(() => new Map());
  const hasDrafts = drafts.size > 0;
  useEffect(() => {
    if (!hasDrafts) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [hasDrafts]);
  const discard = useCallback((name: string) => {
    setDrafts(current => {
      if (!current.has(name)) return current;
      const remaining = new Map(current);
      remaining.delete(name);
      return remaining;
    });
  }, []);
  const remember = useCallback((next: EditorDraft) => {
    const changed = next.kind === 'spreadsheet' ? next.changes.length > 0 : next.text !== next.info.text;
    if (next.operation || changed) setDrafts(current => new Map(current).set(next.name, next));
    else discard(next.name);
  }, [discard]);
  const value = useMemo(() => ({ drafts, remember, discard }), [drafts, remember, discard]);
  return <EditorDraftContext.Provider value={value}>{children}</EditorDraftContext.Provider>;
}

