import ky, { isHTTPError } from 'ky';
import { isCanceledError } from '@/utils/cancellation';
import { getErrorBody } from './httpError';

export const responseApi = ky.create({
  prefix: '/api',
  baseUrl: globalThis.location?.origin,
  // The transfer engine owns retries, including confirmation of a lost response.
  retry: 0,
  timeout: false,
  totalTimeout: 30_000,
  hooks: {
    beforeError: [({ error }) => {
      if (isHTTPError(error) && error.response.status === 401 &&
          getErrorBody<{ code?: string }>(error)?.code === 'AUTH_REQUIRED') {
        window.dispatchEvent(new Event('gothrough:auth-required'));
      }
      return error;
    }],
  },
});

const api = responseApi.extend({
  hooks: {
    beforeError: [({ error }) => {
      if (!isCanceledError(error)) console.error('请求失败:', error.message);
      return error;
    }],
  },
});

export default api;
