import { applyPreferences, browserPreferences, type LanguagePreference, type ThemePreference, type UserPreferences } from '@shared/preferences';
import { computed, ref } from 'vue';
import { APIError, type RequestOptions } from '@shared/api';
import type { Challenge, ClientEvent, ClientSummary } from './model';

interface AuthResult { csrf_token?: string; refresh_after?: string; user?: ClientSummary['user']; recovery_code?: string; sessions_revoked?: boolean }
export function createClientSession(token: string) {
  const language = ref<LanguagePreference>('system'), theme = ref<ThemePreference>('system');
  const preferences = computed<UserPreferences>(() => ({ language: language.value, theme: theme.value }));
  function setPreferences(value: UserPreferences) {
    language.value = value.language ?? 'system'; theme.value = value.theme ?? 'system';
    applyPreferences(preferences.value);
  }
  async function savePreferences(value: UserPreferences) {
    const next = { language: value.language, theme: value.theme };
    await json('/session/preferences', { method: 'PUT', body: next }, 'strong');
    if (!stopped && strong.value) setPreferences(next);
  }
  async function saveLanguage(value: LanguagePreference) {
    await savePreferences({ language: value, theme: theme.value });
  }
  const summary = ref<ClientSummary>(), strong = ref(false), challenge = ref<Challenge>(), loading = ref(false), error = ref(''), events = ref<ClientEvent[]>([]), revision = ref(0);
  let liteCSRF = '', strongCSRF = '', marker = '', refreshAt = 0, source: EventSource | undefined, timer: ReturnType<typeof setTimeout> | undefined, reloadTimer: ReturnType<typeof setTimeout> | undefined;
  let worker: Worker | undefined, refreshing: Promise<void> | undefined, expiring: Promise<void> | undefined, stopped = false, proofCancel: (() => void) | undefined;
  const controller = new AbortController();
  async function response(path: string, options: RequestOptions = {}, level: 'lite' | 'strong' = strong.value ? 'strong' : 'lite') {
    const authenticated = !!summary.value || strong.value;
    const csrf = level === 'strong' ? strongCSRF : liteCSRF;
    const headers: Record<string, string> = { 'Content-Type': 'application/json', 'X-LazGate-Request':'1' }; if (csrf) headers['X-CSRF-Token'] = csrf;
    const r = await fetch(`/client/v1${path}`, { method: options.method || 'GET', credentials: 'same-origin', headers, signal: options.signal || controller.signal, body: options.body === undefined ? undefined : JSON.stringify(options.body) });
    if (!r.ok) {
      const payload = await r.json().catch(() => ({}));
      const detail = typeof payload.error === 'string' ? payload.error : '';
      const authForm = ['/configs', '/login', '/recover'].includes(path);
      const expired = r.status === 401 || r.status === 403 && ['csrf token required', 'strong session and csrf required', 'lite cookie token mismatch'].includes(detail);
      if (authenticated && !authForm && expired) await expire();
      throw new APIError(r.status, typeof payload.error_id === 'string' ? payload.error_id : '', detail);
    }
    return r;
  }
  const json = async <T>(path: string, options?: RequestOptions, level?: 'lite' | 'strong') => (await response(path, options, level)).json() as Promise<T>;
  function stopLive() { source?.close(); source = undefined; clearTimeout(timer); clearTimeout(reloadTimer) }
  async function fetchChallenge() {
    const payload = await json<{ challenge: Challenge; pow_difficulty: number }>('/configs', { method: 'POST', body: { token } }, 'lite');
    const c = payload.challenge;
    if (!c || !Number.isInteger(c.start) || !Number.isInteger(c.length) || c.length < 4 || c.start < 0 || c.start >= c.length || !Number.isInteger(c.expires_at) || typeof c.signature !== 'string' || !c.signature) throw new APIError(502);
    challenge.value = payload.challenge; return payload;
  }
  let difficulty = 18;
  async function resetChallenge() { const payload = await fetchChallenge(); difficulty = payload.pow_difficulty || 18 }
  async function expire() {
    if (expiring) return expiring;
    stopLive(); setPreferences(browserPreferences.value); strong.value = false; summary.value = undefined; liteCSRF = ''; strongCSRF = ''; events.value = [];
    if (marker) localStorage.removeItem(marker);
    expiring = (async () => { if (!stopped) await resetChallenge().catch(() => {}) })();
    try { await expiring } finally { expiring = undefined }
  }
  function solve(current: Challenge) {
    proofCancel?.();
    return new Promise<string>((resolve, reject) => {
      const currentWorker = new Worker(new URL('./pow.worker.ts', import.meta.url), { type: 'module' }); worker = currentWorker;
      const finish = () => { currentWorker.terminate(); if (worker === currentWorker) { worker = undefined; proofCancel = undefined } };
      proofCancel = () => { finish(); reject(new DOMException('Cancelled', 'AbortError')) };
      currentWorker.onmessage = event => { finish(); if (event.data.error) reject(new Error(event.data.error)); else resolve(event.data.nonce) };
      currentWorker.onerror = () => { finish(); reject(new Error("Could not complete verification")) };
      currentWorker.postMessage({ signature: current.signature, difficulty });
    });
  }
  async function unlock(answer: string) {
    if (!challenge.value || challenge.value.expires_at <= Date.now() / 1000) throw new Error("This challenge has expired. Get a new challenge.");
    const current = challenge.value, nonce = await solve(current);
    if (current !== challenge.value || current.expires_at <= Date.now() / 1000) throw new Error("This challenge has expired. Get a new challenge.");
    const data = await json<ClientSummary>('/configs', { method: 'POST', body: { token, answer, pow_nonce: nonce, challenge_state: current } }, 'lite');
    liteCSRF = data.csrf_token || ''; summary.value = data;
  }
  function timings(result: AuthResult) { if (result.csrf_token) strongCSRF = result.csrf_token; refreshAt = result.refresh_after ? Date.parse(result.refresh_after) : Date.now() + 300000; schedule() }
  async function loadSummary() {
    const data = await json<ClientSummary & AuthResult>('/session/configs', undefined, 'strong');
    const expected = marker && localStorage.getItem(marker);
    if (expected && data.user.id !== expected) { await expire(); return }
    summary.value = data; strong.value = true; timings(data); live();
    const preferences = await json<UserPreferences>('/session/preferences', undefined, 'strong');
    if (!stopped && strong.value) setPreferences(preferences);
  }
  async function authorize(mode: 'setup' | 'login' | 'recover', password: string, recovery = '') {
    const body = mode === 'recover' ? { token, recovery_code: recovery, new_password: password } : { token, password };
    const result = await json<AuthResult>(mode === 'setup' ? '/password/setup' : `/${mode}`, { method: 'POST', body }, 'lite');
    if (marker && summary.value) localStorage.setItem(marker, summary.value.user.id);
    strong.value = true; timings(result); await loadSummary(); return result.recovery_code || '';
  }
  function schedule(delay?: number) { clearTimeout(timer); if (strong.value && !stopped && document.visibilityState !== 'hidden') timer = setTimeout(() => { void refresh() }, delay ?? Math.max(1000, refreshAt - Date.now())) }
  async function refresh() {
    if (refreshing) return refreshing;
    refreshing = (async () => { try { timings(await json<AuthResult>('/auth/refresh', { method: 'POST' }, 'strong')) } catch (reason) { if (reason instanceof APIError && [401, 403].includes(reason.status)) { if (strong.value) await expire() } else schedule(30000) } finally { refreshing = undefined } })();
    return refreshing;
  }
  function incoming(event: MessageEvent) {
    try { const payload = JSON.parse(event.data) as ClientEvent; if (!payload.id || typeof payload.message !== 'string' || events.value.some(e => e.id === payload.id)) return; events.value = [...events.value, payload].slice(-100); revision.value++; clearTimeout(reloadTimer); reloadTimer = setTimeout(() => { if (strong.value) void loadSummary().catch(() => {}) }, 400) } catch { /* EventSource will reconnect independently. */ }
  }
  function live() {
    if (source || !strong.value || document.visibilityState === 'hidden' || stopped) return;
    source = new EventSource('/client/v1/events'); source.onmessage = incoming;
    for (const type of ['connection.created', 'connection.applied', 'connection.deleted']) source.addEventListener(type, incoming as EventListener);
  }
  async function visible() { stopLive(); if (document.visibilityState === 'hidden' || stopped || !strong.value) return; if (Date.now() >= refreshAt) await refresh(); if (strong.value) { await loadSummary().catch(() => {}); schedule(); live() } }
  function storage(event: StorageEvent) { if (event.key === null || event.key === marker && !event.newValue) void expire() }
  async function start() {
    loading.value = true;
    try {
      const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(token)); marker = `laz_client_user:${[...new Uint8Array(hash)].map(b => b.toString(16).padStart(2, '0')).join('')}`;
      localStorage.removeItem('laz_client_session');
      if (localStorage.getItem(marker)) { try { await loadSummary(); return } catch { localStorage.removeItem(marker) } }
      await resetChallenge();
    } finally { loading.value = false }
  }
  async function logout() { await json('/logout', { method: 'POST' }, 'strong'); await expire() }
  async function rotateRecovery() { const data = await json<AuthResult>('/session/recovery-code', { method: 'POST' }, 'strong'); await expire(); return data.recovery_code || '' }
  document.addEventListener('visibilitychange', visible); window.addEventListener('storage', storage);
  window.addEventListener('pagehide', stopLive); window.addEventListener('pageshow', visible);
  function stop() { stopped = true; stopLive(); controller.abort(); proofCancel?.(); document.removeEventListener('visibilitychange', visible); window.removeEventListener('storage', storage); window.removeEventListener('pagehide', stopLive); window.removeEventListener('pageshow', visible); summary.value = undefined; challenge.value = undefined; liteCSRF = ''; strongCSRF = '' }
  return { token, language, theme, preferences, savePreferences, saveLanguage, summary, strong, challenge, loading, error, events, revision, json, response, start, stop, unlock, authorize, loadSummary, logout, rotateRecovery, resetChallenge };
}
export type ClientSession = ReturnType<typeof createClientSession>;
