import { StrictMode } from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { getAccessStatus, loginAccess } from '@/services/auth';
import { httpError } from '@/test/http';
import { AccessGate } from './AccessGate';

vi.mock('@/services/auth', () => ({ getAccessStatus: vi.fn(), loginAccess: vi.fn(), logoutAccess: vi.fn() }));
beforeEach(() => vi.clearAllMocks());
afterEach(cleanup);

it('keeps protected content unmounted until the password is accepted', async () => {
  vi.mocked(getAccessStatus).mockResolvedValue({ enabled: true, authenticated: false });
  vi.mocked(loginAccess).mockRejectedValueOnce(httpError(401)).mockResolvedValueOnce({ enabled: true, authenticated: true });
  render(<AccessGate><div>protected content</div></AccessGate>);
  const input = await screen.findByLabelText('访问口令');
  expect(screen.queryByText('protected content')).toBeNull();
  fireEvent.change(input, { target: { value: 'wrong-password' } });
  fireEvent.click(screen.getByRole('button', { name: '解锁空间' }));
  await screen.findByText('口令不正确，请重新输入。');
  expect(screen.queryByText('protected content')).toBeNull();
  fireEvent.change(input, { target: { value: 'correct-password' } });
  fireEvent.click(screen.getByRole('button', { name: '解锁空间' }));
  await screen.findByText('protected content');
  expect(loginAccess).toHaveBeenLastCalledWith('correct-password');
  act(() => window.dispatchEvent(new Event('gothrough:auth-required')));
  expect(screen.queryByText('protected content')).toBeNull();
  await screen.findByText('解锁状态已失效，请重新输入口令。');
});

it('allows access when protection is disabled and fails closed on connection errors', async () => {
  vi.mocked(getAccessStatus).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ enabled: false, authenticated: true });
  render(<AccessGate><div>protected content</div></AccessGate>);
  await screen.findByRole('alert');
  expect(screen.queryByText('protected content')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: '重试连接' }));
  await screen.findByText('protected content');
});

it('uses the startup access check and makes a fresh request on retry', async () => {
  vi.mocked(getAccessStatus).mockResolvedValue({ enabled: false, authenticated: true });
  render(
    <StrictMode>
      <AccessGate initialAccess={Promise.resolve(null)}><div>protected content</div></AccessGate>
    </StrictMode>,
  );

  await screen.findByRole('alert');
  expect(screen.queryByText('protected content')).toBeNull();
  expect(getAccessStatus).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole('button', { name: '重试连接' }));
  await screen.findByText('protected content');
  expect(getAccessStatus).toHaveBeenCalledTimes(1);
});
