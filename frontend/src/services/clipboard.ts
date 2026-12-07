import api, { responseApi } from './http';
import { conditionalGet } from './conditional';

export const CLIPBOARD_MAX_BYTES = 64 * 1024;
export const CLIPBOARD_MAX_ENTRIES = 100;

export interface ClipboardEntry {
  id: string;
  text: string;
  type: 'text' | 'image';
  image?: { url: string; mime_type: string; size: number; width: number; height: number };
  created_at: string;
}

export interface ClipboardImageSettings {
  enabled: boolean;
  max_size_mb: number;
  max_pixels: number;
  max_total_size_mb: number;
}

export const getClipboardImageSettings = (signal?: AbortSignal) =>
  api.get('/clipboard/image-config', { signal }).json<ClipboardImageSettings>();

export const createClipboardImage = (file: File) => {
  const body = new FormData();
  body.append('image', file);
  return api.post('/clipboard/image', { body }).json<ClipboardEntry>();
};

export const fetchClipboardImage = (id: string) =>
  responseApi.get('/clipboard/' + encodeURIComponent(id) + '/image').blob();

export interface ClipboardListResponse {
  entries: ClipboardEntry[];
}

export type ClipboardListResult =
  | (ClipboardListResponse & { notModified?: false; etag?: string })
  | { notModified: true; etag?: string };

export const listClipboard = async (signal?: AbortSignal, etag?: string): Promise<ClipboardListResult> => {
  const result = await conditionalGet<ClipboardListResponse>('/clipboard', signal, etag);
  return result.notModified ? result : { entries: result.data.entries, etag: result.etag };
};

export const createClipboard = (text: string) =>
  api.post('/clipboard', { json: { text } }).json<ClipboardEntry>();

export const deleteClipboard = (id: string) =>
  api.delete('/clipboard/' + encodeURIComponent(id)).json<{ status: string }>();

export const clearClipboard = () =>
  api.delete('/clipboard').json<{ status: string }>();
