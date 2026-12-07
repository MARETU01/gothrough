import { responseApi } from './http';

export type ConditionalResult<T> =
  | { notModified: true; etag?: string }
  | { notModified: false; data: T; etag?: string };

/** Keep HTTP validation separate from committing the accepted page snapshot. */
export async function conditionalGet<T>(url: string, signal?: AbortSignal, etag?: string): Promise<ConditionalResult<T>> {
  const request = responseApi.get(url, {
    signal,
    headers: etag ? { 'If-None-Match': etag } : undefined,
    throwHttpErrors: status => !(status === 304 && etag),
    // Let the validator and the cached representation belong to the same app snapshot.
    cache: 'no-store',
  });
  const response = await request;
  const nextEtag = response.headers.get('ETag') ?? undefined;
  return response.status === 304
    ? { notModified: true, etag: nextEtag ?? etag }
    : { notModified: false, data: await request.json<T>(), etag: nextEtag };
}
