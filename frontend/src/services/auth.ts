import { responseApi } from './http';

export interface AccessState { enabled: boolean; authenticated: boolean }

export const getAccessStatus = (signal?: AbortSignal) =>
  responseApi.get('/auth/status', { signal }).json<AccessState>();

export const loginAccess = (password: string) =>
  responseApi.post('/auth/login', { json: { password } }).json<AccessState>();

export const logoutAccess = () => responseApi.post('/auth/logout');
