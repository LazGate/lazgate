import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createAdminSession, type AdminSession } from './session';

class TestEventSource extends EventTarget {
  static CLOSED = 2;
  static instances: TestEventSource[] = [];
  readyState = 1;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  onopen: (() => void) | null = null;
  constructor(readonly url: string) { super(); TestEventSource.instances.push(this) }
  close() { this.readyState = TestEventSource.CLOSED }
}
let session: AdminSession;
beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
  vi.stubGlobal('EventSource', TestEventSource);
  TestEventSource.instances = [];
  localStorage.setItem('laz_admin_csrf:/admin', 'csrf');
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => new Response(JSON.stringify({ principal: { name: 'admin', role: 'owner', permissions: ['users:write'] } }))));
  session = createAdminSession('/admin');
});
afterEach(() => { session.stop(); vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); localStorage.clear() });

describe('admin session lifecycle', () => {
  it('reopens a permanently closed event stream after a server restart', async () => {
    await session.start();
    const source = TestEventSource.instances[0];
    source.close(); source.onerror?.();
    await vi.advanceTimersByTimeAsync(2999);
    expect(TestEventSource.instances).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(TestEventSource.instances).toHaveLength(2);
    const revision = session.operationsRevision.value;
    TestEventSource.instances[1].onopen?.();
    expect(session.operationsRevision.value).toBe(revision + 1);
  });
  it('cancels a pending event reconnect when stopped', async () => {
    await session.start();
    const source = TestEventSource.instances[0];
    source.close(); source.onerror?.();
    session.stop();
    await vi.advanceTimersByTimeAsync(5000);
    expect(TestEventSource.instances).toHaveLength(1);
  });
  it('restores unread count through SSE without showing a toast', async () => {
    let count=3;
    vi.mocked(globalThis.fetch).mockImplementation(async url=>new Response(JSON.stringify(String(url).includes('/notifications')?{items:[],unread:count}:{principal:{identity_id:'admin-1',role:'owner',permissions:['admin:read']}})));
    await session.start();await vi.advanceTimersByTimeAsync(0);expect(session.unread.value).toBe(3);
    count=4;const source=TestEventSource.instances[0];source.dispatchEvent(new MessageEvent('notifications.changed',{data:JSON.stringify({type:'notifications.changed'})}));
    await vi.advanceTimersByTimeAsync(0);expect(session.unread.value).toBe(4);expect(session.notification.value).toBe('');
    count=1;source.onopen?.();await vi.advanceTimersByTimeAsync(0);expect(session.unread.value).toBe(1);
  });
  it('polls footer status every 30 seconds only while visible and refreshes on return', async () => {
    await session.start();
    const calls = () => vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith('/status')).length;
    await vi.advanceTimersByTimeAsync(29999);
    expect(calls()).toBe(1);
    await vi.advanceTimersByTimeAsync(30001);
    expect(calls()).toBe(3);
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(60000);
    expect(calls()).toBe(3);
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(calls()).toBe(4);
    session.stop();
    await vi.advanceTimersByTimeAsync(60000);
    expect(calls()).toBe(4);
  });
  it('refreshes footer counters once for a burst of server and connection changes', async () => {
    let count = 0;
    vi.mocked(fetch).mockImplementation(async url => Response.json(String(url).endsWith('/status')
      ? { online_nodes: ++count, total_nodes: 2, online_connections: count, updated_at_ms: Date.now() }
      : { principal: { role: 'owner', permissions: [] } }));
    await session.start();
    expect(session.status.value?.online_nodes).toBe(1);
    for (const entity_type of ['node', 'connection']) {
      const type = entity_type + '.created';
      TestEventSource.instances[0]!.dispatchEvent(new MessageEvent(type, {data: JSON.stringify({id:type,type,entity_type,message:'Created'})}));
    }
    await vi.advanceTimersByTimeAsync(2000);
    expect(session.status.value).toMatchObject({online_nodes:2,online_connections:2});
    expect(count).toBe(2);
  });
  it('forwards only invalidation across tabs, without duplicate notifications', async () => {
    let channel: { onmessage?: (event: MessageEvent) => void; postMessage: ReturnType<typeof vi.fn>; close: ReturnType<typeof vi.fn> };
    vi.stubGlobal('BroadcastChannel', class {
      postMessage = vi.fn(); close = vi.fn();
      constructor() { channel = this }
    });
    vi.mocked(globalThis.fetch).mockImplementation(async () => new Response(JSON.stringify({ principal: { identity_id: 'admin-1', role: 'owner', permissions: [] } })));
    await session.start();
    const source = TestEventSource.instances[0];
    source.dispatchEvent(new MessageEvent('operations.changed', { data: JSON.stringify({ id: 'cross-tab', type: 'operations.changed', message: 'Done', payload: { notify: true } }) }));
    expect(channel!.postMessage).toHaveBeenCalledWith({ type: 'operations.changed' });
    const count = session.operationsRevision.value;
    session.notification.value = '';
    channel!.onmessage?.(new MessageEvent('message', { data: { type: 'operations.changed' } }));
    expect(session.operationsRevision.value).toBe(count + 1);
    expect(session.notification.value).toBe('');
    session.stop(); expect(channel!.close).toHaveBeenCalledOnce();
  });
  it('invalidates the journal silently for observers and notifies the initiator once', async () => {
    await session.start();
    const source = TestEventSource.instances[0];
    const initial = session.operationsRevision.value;
    const event = { id: 'journal-1', type: 'operations.changed', message: '', payload: { notify: false } };
    source.dispatchEvent(new MessageEvent(event.type, { data: JSON.stringify(event) }));
    expect(session.operationsRevision.value).toBe(initial + 1);
    expect(session.unread.value).toBe(0);
    expect(session.notification.value).toBe('');
    const done = { ...event, id: 'journal-2', message: 'Operation completed', payload: { notify: true } };
    for (let i = 0; i < 2; i++) source.dispatchEvent(new MessageEvent(done.type, { data: JSON.stringify(done) }));
    expect(session.notification.value).toBe(done.message);
    expect(session.unread.value).toBe(0);
    expect(session.operationsRevision.value).toBe(initial + 2);
    source.onopen?.();
    expect(session.operationsRevision.value).toBe(initial + 3);
  });
  it('opens one SSE stream, deduplicates events and closes it on stop', async () => {
    await session.start();
    const source = TestEventSource.instances[0];
    expect(source.url).toBe('/admin/api/v1/events');
    expect(session.can('users:write')).toBe(true);
    const event = { id: 'event-1', type: 'connection.applied', entity_type: 'connection', entity_id: 'conn-1', message: 'Applied', created_at_ms: 100 };
    const revision = session.revision.value;
    source.dispatchEvent(new MessageEvent('connection.applied', { data: JSON.stringify(event) }));
    source.dispatchEvent(new MessageEvent('connection.applied', { data: JSON.stringify(event) }));
    expect(session.revision.value).toBe(revision + 1);
    expect(session.notification.value).toBe('');
    expect(session.unread.value).toBe(0);
    session.stop(); expect(source.readyState).toBe(TestEventSource.CLOSED);
  });
  it('backs off after a failed refresh instead of busy-looping on a past timestamp', async () => {
    localStorage.setItem('laz_admin_refresh_after:/admin', new Date(Date.now() + 2000).toISOString());
    const fetch = vi.mocked(globalThis.fetch);
    fetch.mockImplementation(async input => String(input).endsWith('/auth/refresh') ? new Response('{}', { status: 503 }) : new Response('{"principal":{"role":"owner","permissions":[]}}'));
    await session.start();
    await vi.advanceTimersByTimeAsync(2001);
    const attempts = () => fetch.mock.calls.filter(([path]) => String(path).endsWith('/auth/refresh')).length;
    expect(attempts()).toBe(1);
    await vi.advanceTimersByTimeAsync(10000); expect(attempts()).toBe(1);
    await vi.advanceTimersByTimeAsync(20000); expect(attempts()).toBe(2);
  });
  it('stops consuming SSE events in a hidden tab and reconnects on return', async () => {
    await session.start(); const source = TestEventSource.instances[0];
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(source.readyState).toBe(TestEventSource.CLOSED);
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(TestEventSource.instances).toHaveLength(2);
  });
});
