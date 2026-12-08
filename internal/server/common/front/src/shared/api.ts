export class APIError extends Error {
  constructor(readonly status: number, readonly errorID = '', readonly detail = '') {
    super(`HTTP ${status}`);
  }
}

export function createAPI(base: string, csrf: () => string = () => '') {
  const client = createHTTPClient(base, csrf);
  return <T>(path: string, body: unknown, signal?: AbortSignal) => client.json<T>(path, { method: 'POST', body, signal });
}

export interface RequestOptions { installationCheck?: string; method?: 'GET' | 'POST' | 'DELETE' | 'PUT' | 'PATCH'; body?: unknown; signal?: AbortSignal }

export function createHTTPClient(base: string, csrf: () => string = () => '', unauthorized: () => void = () => {}) {
  async function response(path: string, options: RequestOptions = {}) {
    const multipart = options.body instanceof FormData;
    const headers: Record<string, string> = multipart ? {} : { 'Content-Type': 'application/json' };
    headers['X-LazGate-Request'] = '1';
    if (options.installationCheck) headers['X-Lazgate-Installation-Check'] = options.installationCheck;
    const token = csrf();
    if (token) headers['X-CSRF-Token'] = token;
    const response = await fetch(`${base}${path}`, {
      method: options.method || 'GET', credentials: 'same-origin', headers,
      body: options.body === undefined ? undefined : multipart ? options.body as FormData : JSON.stringify(options.body), signal: options.signal,
    });
    if (!response.ok) {
      const payload = await response.json().catch(() => null);
      if (response.status === 401) unauthorized();
      throw new APIError(response.status, typeof payload?.error_id === 'string' ? payload.error_id : '', typeof payload?.error === 'string' ? payload.error : '');
    }
    return response;
  }
  return {
    response,
    async json<T>(path: string, options: RequestOptions = {}): Promise<T> {
      const result = await response(path, options);
      const payload = await result.json().catch(() => null);
      if (!payload || typeof payload !== 'object') throw new APIError(502);
      return payload as T;
    },
    async blob(path: string, options: RequestOptions = {}): Promise<Blob> {
      const result = await response(path, options);
      if (!result.headers.get('Content-Type')?.startsWith('image/png')) throw new APIError(502);
      return result.blob();
    },
  };
}
