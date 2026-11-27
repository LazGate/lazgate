import { afterEach, describe, expect, it, vi } from 'vitest';
import { APIError, createAPI, createHTTPClient } from './api';

afterEach(() => vi.unstubAllGlobals());

describe('API client', () => {
  it('lets the browser set the multipart boundary and retains CSRF', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response('{"id":"files"}'));
    vi.stubGlobal('fetch', fetch);
    const body = new FormData(); body.append('files', new Blob(['test']), 'index.html');
    await createHTTPClient('/api', () => 'csrf').json('/files', { method: 'POST', body });
    expect(fetch).toHaveBeenCalledWith('/api/files', expect.objectContaining({ body, headers: { 'X-CSRF-Token': 'csrf', 'X-LazGate-Request': '1' } }));
  });
  it('uses GET for reads and expires an unauthorized session', async () => {
    const unauthorized = vi.fn();
    const fetch = vi.fn().mockResolvedValueOnce(new Response('{"items":[]}')).mockResolvedValueOnce(new Response('{"error":"unauthorized"}', { status: 401 }));
    vi.stubGlobal('fetch', fetch);
    const client = createHTTPClient('/api', () => 'csrf', unauthorized);
    await expect(client.json('/users')).resolves.toEqual({ items: [] });
    expect(fetch).toHaveBeenCalledWith('/api/users', expect.objectContaining({ method: 'GET', body: undefined }));
    await expect(client.json('/users')).rejects.toMatchObject({ status: 401 });
    expect(unauthorized).toHaveBeenCalledOnce();
  });
  it('uses same-origin cookies and CSRF without persisting secrets', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response('{"ok":true}'));
    vi.stubGlobal('fetch', fetch);
    await expect(createAPI('/custom/api/v1', () => 'csrf')('/action', { value: 1 })).resolves.toEqual({ ok: true });
    expect(fetch).toHaveBeenCalledWith('/custom/api/v1/action', expect.objectContaining({ credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': 'csrf', 'X-LazGate-Request': '1' }, body: '{"value":1}' }));
  });

  it('exposes only status and public error ID, never internal payload details', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"error":"private detail","error_id":"err_public"}', { status: 500 })));
    const reason = await createAPI('/api')('/action', {}).catch(error => error);
    expect(reason).toBeInstanceOf(APIError);
    if (!(reason instanceof APIError)) throw new Error('Expected API error');
    expect(reason.status).toBe(500); expect(reason.errorID).toBe('err_public');
    expect(reason.message).not.toContain('private detail');
  });

  it('rejects invalid success payloads', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('not JSON')));
    await expect(createAPI('/api')('/action', {})).rejects.toMatchObject({ status: 502 });
  });
});
