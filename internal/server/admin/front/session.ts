import { applyPreferences, browserPreferences, type LanguagePreference, type ThemePreference, type UserPreferences } from '@shared/preferences';
import { computed, ref } from 'vue';
import { APIError, createHTTPClient, type RequestOptions } from '@shared/api';
import { createAuthService, type Session } from './auth/service';
import type { Principal, ServerEvent } from './models';
import type { CurrentStatus } from './dashboard/model';
import { eventText } from '@shared/eventText';

export const eventTypes = [
  'notifications.changed',
  'operations.changed', 'settings.operation.changed', 'node.restart.changed', 'node.install.bootstrap',
  'hysteria.install.scheduled', 'hysteria.install.step.applied', 'hysteria.install.step.failed', 'hysteria.install.done',
  'awg.install.scheduled', 'awg.install.applied', 'awg.install.failed', 'awg.install.done',
  'hysteria.uninstall.scheduled', 'hysteria.uninstall.done', 'hysteria.uninstall.failed',
  'connection.applied', 'connection.created', 'connection.held', 'connection.resumed', 'connection.deleted',
  'user.created', 'user.enrolled', 'user.held', 'user.resumed', 'user.deleted', 'node.created',
];

export function createAdminSession(prefix: string) {
  const auth = createAuthService(prefix);
  const principal = ref<Principal>();
  const language = ref<LanguagePreference>('system'), theme = ref<ThemePreference>('system');
  const preferences = computed<UserPreferences>(() => ({ language: language.value, theme: theme.value }));
  function setPreferences(value: UserPreferences) {
    language.value = value.language ?? 'system'; theme.value = value.theme ?? 'system';
    applyPreferences(preferences.value);
  }
  async function savePreferences(value: UserPreferences) {
    const next = { language: value.language, theme: value.theme };
    await http.json('/auth/preferences', { method: 'PUT', body: next });
    if (!stopped) setPreferences(next);
  }
  async function saveLanguage(value: LanguagePreference) {
    await savePreferences({ language: value, theme: theme.value });
  }
  const ready = ref(false), revision = ref(0), notification = ref('');
  const notificationsRevision = ref(0);
  const seenEvents = new Set<string>();
  const unread = ref(0), connection = ref<'connecting' | 'online' | 'offline'>('connecting');
  const status = ref<CurrentStatus>(), statusError = ref(false);
  const operationsRevision = ref(0);
  let operationChannel: BroadcastChannel | undefined;
  const seenOperations = new Set<string>();
  const csrf = () => localStorage.getItem(`laz_admin_csrf:${prefix}`) || '';
  let source: EventSource | undefined, timer: ReturnType<typeof setTimeout> | undefined;
  let eventsRetry: ReturnType<typeof setTimeout> | undefined;
  let stopped = false, refreshing: Promise<void> | undefined, toastTimer: ReturnType<typeof setTimeout> | undefined;
  let statusRequest: Promise<void> | undefined;
  const statusController = new AbortController();

  function notify(message: string) {
    clearTimeout(toastTimer); notification.value = message;
    toastTimer = setTimeout(() => notification.value = '', 6000);
  }
  function expire() {
    if (stopped) return;
    auth.clear(); stop(); window.location.replace(`${prefix}/login`);
  }
  const http = createHTTPClient(`${prefix}/api/v1`, csrf, expire);
  let unreadRequest: Promise<void> | undefined, unreadAgain = false;
  function refreshNotifications(): Promise<void> {
    if (stopped) return Promise.resolve();
    if (unreadRequest) { unreadAgain = true; return unreadRequest }
    unreadRequest = (async () => {
      do {
        unreadAgain = false;
        try {
          const data = await http.json<{ unread: number }>('/notifications/unread', { signal: statusController.signal });
          if (!stopped && Number.isFinite(data.unread)) unread.value = data.unread;
        } catch { /* The feed exposes request errors and reconnecting retries the count. */ }
      } while (unreadAgain && !stopped);
    })().finally(() => { unreadRequest = undefined });
    return unreadRequest;
  }
  function notificationsChanged(broadcast = true) {
    notificationsRevision.value++;
    if (broadcast) operationChannel?.postMessage({ type: 'notifications.changed' });
    void refreshNotifications();
  }

  const hidden = () => document.visibilityState === 'hidden';
  let statusPoll: ReturnType<typeof setInterval> | undefined;
  let statusUpdate: ReturnType<typeof setTimeout> | undefined;
  function pauseStatus() {
    clearInterval(statusPoll);
    clearTimeout(statusUpdate);
    statusUpdate = undefined;
  }
  // Coalesce bursts of journal events. If a request predates the event,
  // fetch once more after it settles instead of losing the change.
  function statusChanged() {
    if (statusUpdate !== undefined || stopped || !source || hidden()) return;
    statusUpdate = setTimeout(() => {
      statusUpdate = undefined;
      if (statusRequest) statusChanged();
      else void loadStatus();
    }, 1000);
  }
  function loadStatus() {
    if (!source || hidden()) return;
    if (statusRequest || stopped) return statusRequest;
    statusRequest = (async () => {
      try {
        const payload = await http.json<CurrentStatus>('/status', { signal: statusController.signal });
        if (![payload.online_nodes, payload.total_nodes, payload.online_connections, payload.updated_at_ms].every(value => Number.isFinite(value) && value >= 0)) throw new Error('Invalid status');
        if (!stopped) { status.value = payload; statusError.value = false }
      } catch { if (!stopped) statusError.value = true }
      finally {
        statusRequest = undefined;
      }
    })();
    return statusRequest;
  }

  function schedule(delay?: number) {
    clearTimeout(timer);
    if (stopped || hidden()) return;
    const due = Date.parse(localStorage.getItem(`laz_admin_refresh_after:${prefix}`) || '');
    if (delay === undefined && !Number.isFinite(due)) return;
    timer = setTimeout(() => { void refresh() }, delay ?? Math.max(1000, due - Date.now()));
  }
  async function refresh() {
    if (refreshing) return refreshing;
    refreshing = (async () => {
      try {
        const payload = await http.json<Session>('/auth/refresh', { method: 'POST' });
        if (!stopped) { auth.save(payload); schedule() }
      } catch { schedule(30000) }
      finally { refreshing = undefined }
    })();
    return refreshing;
  }
  function incoming(message: MessageEvent) {
    try {
      const event = JSON.parse(message.data) as ServerEvent;
      if (event.type === 'notifications.changed') {
        if (typeof event.id === 'string') {
          if (seenEvents.has(event.id)) return;
          seenEvents.add(event.id);
          if (seenEvents.size > 200) seenEvents.delete(seenEvents.values().next().value!);
        }
        notificationsChanged(false); return;
      }
      if (event.type === 'operations.changed') {
        if (typeof event.id !== 'string' || seenOperations.has(event.id)) return;
        seenOperations.add(event.id);
        if (seenOperations.size > 200) seenOperations.delete(seenOperations.values().next().value!);
        operationsRevision.value++; revision.value++; statusChanged();
        operationChannel?.postMessage({ type: 'operations.changed' });
        if (event.payload?.notify && event.message) {
          notify(eventText(event));
        }
        return;
      }
      if (typeof event.id !== 'string' || typeof event.message !== 'string' || seenEvents.has(event.id)) return;
      seenEvents.add(event.id);
      if (seenEvents.size > 200) seenEvents.delete(seenEvents.values().next().value!);
      if (['node', 'user', 'connection', 'hysteria_install', 'awg_install', 'masque_install'].includes(event.entity_type)) {
        revision.value++;
        statusChanged();
      } else if (event.type === 'node.restart.changed' || event.type === 'settings.operation.changed') statusChanged();
    } catch { /* Ignore malformed events; EventSource handles reconnects. */ }
  }
  function connectEvents() {
    clearTimeout(eventsRetry);
    if (stopped || hidden()) return;
    source?.close();
    source = new EventSource(`${prefix}/api/v1/events`);
    const current = source;
    connection.value = 'connecting';
    source.onopen = () => { if (source === current) { connection.value = 'online'; operationsRevision.value++; notificationsChanged(false); void loadStatus() } };
    source.onmessage = incoming;
    for (const type of eventTypes) source.addEventListener(type, incoming as EventListener);
    source.onerror = () => {
      if (source !== current) return;
      connection.value = 'offline';
      if (source?.readyState === EventSource.CLOSED) {
        void http.json('/auth/me').catch(() => {});
        // HTTP errors during a restart can permanently close EventSource.
        clearTimeout(eventsRetry);
        eventsRetry = setTimeout(() => {
          if (source === current) connectEvents();
        }, 3000);
      }
    };
  }
  async function visible() {
    pauseStatus();
    clearTimeout(eventsRetry);
    clearTimeout(timer); source?.close(); source = undefined;
    if (hidden() || stopped || !ready.value) return;
    const due = Date.parse(localStorage.getItem(`laz_admin_refresh_after:${prefix}`) || '');
    if (due && due <= Date.now()) await refresh();
    if (stopped || hidden()) return;
    schedule(); connectEvents(); revision.value++;
    clearInterval(statusPoll);
    statusPoll = setInterval(() => { void loadStatus() }, 30000);
    if (statusRequest) statusChanged();
    await loadStatus();
  }
  function storageChanged(event: StorageEvent) {
    if (event.key === null || event.key === `laz_admin_csrf:${prefix}`) {
      if (!csrf()) expire(); else schedule();
    }
    if (event.key === `laz_admin_refresh_after:${prefix}`) schedule();
  }
  async function start() {
    if (!csrf()) { expire(); return }
    const due = Date.parse(localStorage.getItem(`laz_admin_refresh_after:${prefix}`) || '');
    if (due && due <= Date.now()) await refresh();
    if (stopped) return;
    const payload = await http.json<{ principal: Principal }>('/auth/me');
    if (stopped) return;
    principal.value = payload.principal;
    const preferences = await http.json<UserPreferences>('/auth/preferences');
    if (stopped) return;
    setPreferences(preferences);
    if (typeof BroadcastChannel !== 'undefined' && payload.principal.identity_id) {
      operationChannel = new BroadcastChannel(`laz-operations:${prefix}:${payload.principal.identity_id}`);
      operationChannel.onmessage = event => {
        if (event.data?.type === 'operations.changed') { operationsRevision.value++; revision.value++; statusChanged() }
        if (event.data?.type === 'notifications.changed') notificationsChanged(false);
      };
    }
    ready.value = true;
    void refreshNotifications();
    document.addEventListener('visibilitychange', visible);
    window.addEventListener('storage', storageChanged);
    window.addEventListener('pagehide', suspend);
    window.addEventListener('pageshow', visible);
    await visible();
  }
  function suspend() { pauseStatus(); clearTimeout(timer); clearTimeout(eventsRetry); source?.close(); source = undefined }
  function stop() {
    stopped = true; suspend(); clearTimeout(toastTimer); statusController.abort();
    operationChannel?.close(); operationChannel = undefined;
    document.removeEventListener('visibilitychange', visible);
    window.removeEventListener('storage', storageChanged);
    window.removeEventListener('pagehide', suspend);
    window.removeEventListener('pageshow', visible);
  }
  async function logout() { await http.json('/auth/logout', { method: 'POST' }); auth.clear(); stop(); applyPreferences(browserPreferences.value); window.location.assign(`${prefix}/login`) }
  return {
    prefix, principal, language, theme, preferences, savePreferences, saveLanguage, ready, revision, operationsRevision, notificationsRevision, notificationsChanged, refreshNotifications, notification, unread, connection, status, statusError, start, stop, logout, notify,
    privileged: computed(() => ['owner', 'admin'].includes(principal.value?.role || '')),
    can: (permission: string) => principal.value?.permissions.includes(permission) || false,
    json: <T>(path: string, options?: RequestOptions) => http.json<T>(path, options),
    async text(path: string, options?: RequestOptions): Promise<string> {
      const result = await http.response(path, options);
      if (result.headers.get('Content-Type')?.split(';')[0] !== 'text/plain') throw new APIError(502);
      return result.text();
    },
    blob: (path: string, options?: RequestOptions) => http.blob(path, options),
  };
}
export type AdminSession = ReturnType<typeof createAdminSession>;
