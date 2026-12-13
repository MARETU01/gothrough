import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { useBlocker } from 'react-router';
import { useEditorDraft } from '@/contexts/EditorDraftContext';

export function useWorkspaceNavigation(busy: boolean) {
  const { drafts, discard } = useEditorDraft();
  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    currentLocation.pathname !== nextLocation.pathname && (drafts.size > 0 || busy));
  useEffect(() => {
    if (blocker.state === 'blocked' && !drafts.size && !busy) blocker.proceed();
  }, [blocker, busy, drafts.size]);
  return blocker.state === 'blocked' ? {
    cancel: blocker.reset,
    discard: () => {
      drafts.forEach(draft => discard(draft.name));
      blocker.proceed();
    },
  } : null;
}

export function useFileWorkspace() {
  const id = useId();
  const { drafts, discard } = useEditorDraft();
  const [tabs, setTabs] = useState(() => {
    const names = [...drafts.keys()];
    return { names, active: names.at(-1) ?? null, startEditing: false };
  });
  const [busy, setBusy] = useState(false);
  const [closing, setClosing] = useState<string | null>(null);
  const navigation = useWorkspaceNavigation(busy);
  const tabButtons = useRef(new Map<string | null, HTMLButtonElement>());
  const origins = useRef(new Map<string, HTMLElement>());
  const pendingFocus = useRef<{ name: string | null; origin?: HTMLElement } | undefined>(undefined);

  useLayoutEffect(() => {
    const target = pendingFocus.current;
    if (!target) return;
    pendingFocus.current = undefined;
    target.origin?.focus();
    if (!target.origin || document.activeElement !== target.origin) tabButtons.current.get(target.name)?.focus();
  }, [tabs, closing]);

  function select(name: string | null, origin?: HTMLElement, startEditing = false) {
    if (busy || navigation || closing !== null) return;
    if (name !== null && origin) origins.current.set(name, origin);
    pendingFocus.current = { name };
    setTabs(current => ({
      names: name !== null && !current.names.includes(name) ? [...current.names, name] : current.names,
      active: name, startEditing,
    }));
  }

  function relocate(source: string, target: string) {
    origins.current.delete(source);
    setTabs(current => ({
      ...current, names: [...new Set(current.names.map(name => name === source ? target : name))],
    }));
  }

  function close(name: string) {
    const index = tabs.names.indexOf(name);
    if (index < 0) return;
    const names = tabs.names.filter(tab => tab !== name);
    const active = tabs.active === name ? names[index] ?? names[index - 1] ?? null : tabs.active;
    pendingFocus.current = { name: active, origin: active === null ? origins.current.get(name) : undefined };
    origins.current.delete(name);
    setClosing(null);
    setTabs({ names, active, startEditing: false });
  }

  function requestClose(name: string) {
    if (busy || navigation || closing !== null) return;
    if (drafts.has(name)) setClosing(name);
    else close(name);
  }

  function cancelClose() {
    pendingFocus.current = { name: tabs.active };
    setClosing(null);
  }

  function discardAndClose() {
    if (closing === null) return;
    discard(closing);
    close(closing);
  }

  return {
    ...tabs, id, drafts, busy, setBusy, closing, navigation, tabButtons, select, close, relocate,
    requestClose, cancelClose, discardAndClose,
  };
}
