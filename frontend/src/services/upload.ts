import { NetworkError } from 'ky';
import api from './http';
import { uploadRetryDelay, waitForRetry } from '@/utils/uploadRetry';

/** 接口路径（相对于 /api） */
export const UPLOAD_ENDPOINTS = {
  init: '/upload/init',
  chunk: '/upload/chunk',
  complete: '/upload/complete',
  cancel: '/upload/cancel',
} as const;

/* ==================== 数据结构 ==================== */
export interface InitUploadRequest {
  filename: string;
  relative_path?: string;
  total_size: number;
}

export interface InitUploadResponse {
  session_id: string;
  total_chunks: number;
  chunk_size: number;
  final_filename: string;
}

export interface UploadChunkResponse {
  received: number;
}

export interface CompleteUploadResponse {
  status: 'success';
  saved_filename: string;
}

export interface ActiveUploadResponse extends InitUploadResponse {
  status: 'uploading';
  received_chunks: number[];
}

export function getUploadStatus(sessionId: string, signal?: AbortSignal) {
  type UploadStatus = CompleteUploadResponse | ActiveUploadResponse;
  return api.get('/upload/status/' + encodeURIComponent(sessionId), { signal }).json<UploadStatus>();
}

export interface CancelUploadResponse {
  status: 'cancelled';
}

/* ==================== 接口封装 ==================== */

/** 初始化上传会话：POST /api/upload/init */
export function initUpload(payload: InitUploadRequest) {
  return api.post(UPLOAD_ENDPOINTS.init, { json: payload }).json<InitUploadResponse>();
}

export interface UploadChunkOptions {
  sessionId: string;
  chunkIndex: number;
  /** 分块二进制内容（File.slice 的结果） */
  chunk: Blob;
  /** 取消信号：abort 后立即中断该分块请求 */
  signal?: AbortSignal;
  /**
   * 上传进度回调：本分块已发送字节 / 本分块总字节。
   * 进度总量以当前分块大小为准。
   */
  onProgress?: (loaded: number, total: number) => void;
}

/** 上传单个分块，直接发送二进制请求体。 */
export function uploadChunk({
  sessionId,
  chunkIndex,
  chunk,
  signal,
  onProgress,
}: UploadChunkOptions) {
  return api.post(UPLOAD_ENDPOINTS.chunk, {
    searchParams: { session_id: sessionId, chunk_index: chunkIndex },
    headers: { 'Content-Type': 'application/octet-stream' },
    totalTimeout: false,
    signal,
    fetch: request => sendChunk(request, chunk, onProgress),
  }).json<UploadChunkResponse>();
}

// Ky handles status, error bodies and auth. XHR provides upload progress on HTTP/1.1.
function sendChunk(request: Request, chunk: Blob, onProgress: UploadChunkOptions['onProgress']): Promise<Response> {
  return new Promise((resolve, reject) => {
    const { signal } = request;
    signal.throwIfAborted();
    const xhr = new XMLHttpRequest();
    if (onProgress) {
      xhr.upload.onprogress = event => onProgress(event.loaded, event.lengthComputable ? event.total : chunk.size);
    }
    xhr.open(request.method, request.url);
    xhr.responseType = 'arraybuffer';
    request.headers.forEach((value, name) => xhr.setRequestHeader(name, value));

    const abort = () => xhr.abort();
    const cleanup = () => signal.removeEventListener('abort', abort);
    xhr.onloadend = cleanup;
    xhr.onabort = () => reject(signal.reason ?? new DOMException('Upload aborted', 'AbortError'));
    xhr.onerror = () => reject(new NetworkError(request));
    xhr.onload = () => {
      try {
        const headers = new Headers();
        for (const line of xhr.getAllResponseHeaders().split(/\r?\n/)) {
          const separator = line.indexOf(':');
          if (separator > 0) headers.append(line.slice(0, separator), line.slice(separator + 1).trim());
        }
        const body = [204, 205, 304].includes(xhr.status) ? null : xhr.response as ArrayBuffer | null;
        resolve(new Response(body, { status: xhr.status, statusText: xhr.statusText, headers }));
      } catch (error) {
        reject(error);
      }
    };

    signal.addEventListener('abort', abort, { once: true });
    try {
      xhr.send(chunk);
    } catch (error) {
      cleanup();
      reject(error);
    }
  });
}

/** 校验并发布文件：POST /api/upload/complete */
export async function completeUpload(sessionId: string, signal?: AbortSignal): Promise<CompleteUploadResponse> {
  const abort = signal ?? new AbortController().signal;
  for (let retry = 0; ; retry++) {
    try {
      // fsync for a large file can take longer than the default request timeout.
      return await api.post(UPLOAD_ENDPOINTS.complete, {
        json: { session_id: sessionId }, signal: abort, totalTimeout: false,
      }).json<CompleteUploadResponse>();
    } catch (error) {
      if (abort.aborted || uploadRetryDelay(error, 0) === null) throw error;
      // The publication may have succeeded even though its response was lost.
      try {
        const result = await getUploadStatus(sessionId, abort);
        if (result.status === 'success') return result;
      } catch { /* Preserve the original failure if confirmation also fails. */ }
      if (abort.aborted) throw error;
      const delay = uploadRetryDelay(error, retry);
      if (delay === null) throw error;
      await waitForRetry(delay, abort);
    }
  }
}

/** 放弃上传、清理服务端会话：POST /api/upload/cancel */
export function cancelUpload(sessionId: string) {
  return api.post(UPLOAD_ENDPOINTS.cancel, { json: { session_id: sessionId } }).json<CancelUploadResponse>();
}
