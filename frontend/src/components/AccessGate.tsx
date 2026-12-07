import { useCallback, useContext, useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { LockKeyhole, ArrowRight, ShieldCheck } from 'lucide-react';
import { isHTTPError } from 'ky';
import { getAccessStatus, loginAccess, logoutAccess, type AccessState } from '@/services/auth';
import { AccessContext } from '@/contexts/AccessContext';
import { useEditorDraft } from '@/contexts/EditorDraftContext';
import { UploadQueueContext } from '@/contexts/UploadQueueContext';
import { LanguageSwitcher } from './LanguageSwitcher';
import { Button } from './ui/button';
import { StatusMessage } from './StatusMessage';
import { RefreshButton } from './RefreshButton';
import './AccessGate.css';

export function AccessGate({ children, initialAccess }: { children: ReactNode; initialAccess?: Promise<AccessState | null> }) {
  const { t } = useTranslation();
  const { drafts } = useEditorDraft();
  const queue = useContext(UploadQueueContext);
  const suspendForAuth = queue?.suspendForAuth;
  const discardForLogout = queue?.discardForLogout;
  const [access, setAccess] = useState<AccessState | null>(null);
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const check = useCallback(async (signal?: AbortSignal, pending?: Promise<AccessState | null>) => {
    try {
      const status = await (pending ?? getAccessStatus(signal));
      if (signal?.aborted) return;
      setAccess(status);
      setError(status ? '' : 'auth.unavailable');
    } catch { if (!signal?.aborted) setError('auth.unavailable'); }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    // Ignore results from previous mounts, including Strict Mode's first effect.
    // oxlint-disable-next-line react/set-state-in-effect
    void check(controller.signal, initialAccess);
    return () => controller.abort();
  }, [check, initialAccess]);
  useEffect(() => {
    // Late requests can finish after logout. Only a previously unlocked page
    // needs to suspend the queue and display an expired session.
    if (!access?.authenticated) return;
    const lock = () => {
      suspendForAuth?.();
      setAccess({ enabled: true, authenticated: false });
      setError('auth.expired');
    };
    window.addEventListener('gothrough:auth-required', lock);
    return () => window.removeEventListener('gothrough:auth-required', lock);
  }, [access?.authenticated, suspendForAuth]);

  async function login(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const status = await loginAccess(password);
      setPassword('');
      setAccess(status);
      if (status.authenticated) queue?.resumeAfterAuth();
    } catch (cause) {
      const status = isHTTPError(cause) ? cause.response.status : undefined;
      setError(status === 401 ? 'auth.invalid' : status === 429 ? 'auth.rateLimited' : 'auth.unavailable');
    } finally { setBusy(false); }
  }

  const logout = useCallback(async () => {
    setError('');
    try {
      await logoutAccess();
      setPassword('');
      setAccess({ enabled: true, authenticated: false });
      discardForLogout?.();
    } catch { setError('auth.unavailable'); }
  }, [discardForLogout]);
  const accessContext = useMemo(() => ({ enabled: access?.enabled ?? false, logout }), [access?.enabled, logout]);

  if (access?.authenticated) {
    return <AccessContext.Provider value={accessContext}>
      {error && <div className="access-session-error"><StatusMessage tone="error">{t(error)}</StatusMessage></div>}
      {children}
    </AccessContext.Provider>;
  }

  return <main className="access-page">
    <header className="access-header"><div className="access-header-content"><a href="/" className="access-brand">GoThrough<span>{t('auth.sharedSpace')}</span></a><LanguageSwitcher /></div></header>
    <section className="content-container access-card" aria-labelledby="access-title">
      <div className="access-icon"><LockKeyhole size={26} aria-hidden="true" /></div>
      <span className="access-eyebrow">{t('auth.privateSpace')}</span>
      <h1 id="access-title">{t('auth.title')}</h1>
      <p className="access-description">{t('auth.description')}</p>
      {drafts.size > 0 && <StatusMessage>{t('auth.draftPreserved')}</StatusMessage>}
      {queue?.items.some(item => item.state !== 'success') && <StatusMessage>{t('auth.uploadsPreserved')}</StatusMessage>}
      {access ? <form onSubmit={event => void login(event)}>
        <label htmlFor="access-password">{t('auth.password')}</label>
        <input id="access-password" type="password" autoComplete="current-password" autoFocus maxLength={256} placeholder={t('auth.placeholder')} value={password} onChange={event => setPassword(event.target.value)} required disabled={busy} aria-describedby={error ? 'access-error' : undefined} aria-invalid={error === 'auth.invalid'} />
        {error && <div className="access-feedback" id="access-error"><StatusMessage tone="error">{t(error)}</StatusMessage></div>}
        <Button className="access-submit" type="submit" disabled={busy || !password}>{t(busy ? 'auth.verifying' : 'auth.unlock')}<ArrowRight aria-hidden="true" /></Button>
      </form> : <div aria-live="polite">{error ? <StatusMessage tone="error" action={<RefreshButton onClick={() => void check()} label={t('auth.retry')} />}>{t(error)}</StatusMessage> : <StatusMessage tone="loading">{t('auth.checking')}</StatusMessage>}</div>}
      <div className="access-note"><ShieldCheck size={16} aria-hidden="true" /><span>{t('auth.sessionNote')}</span></div>
    </section>
    <footer className="access-footer">{t('auth.footer')}</footer>
  </main>;
}
