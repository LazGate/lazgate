import { afterEach, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { computed, createApp, h, nextTick } from 'vue';
import { uiLanguage } from '@shared/uiText';
import { serviceName } from '@shared/serviceName';
import { elapsedTime, operationKind, operationReason, operationState, stepDescription, stepName } from './operationProgress';
import OperationProgress from './OperationProgress.vue';
import { identityErrors } from '../install/model';

afterEach(() => { uiLanguage.value = 'ru' });

it('translates exact backend public reasons without rewriting native diagnostics', () => {
  const sources = ['operations/restart.go', 'operations/settings_update.go', 'operations/agent_settings.go', 'hysteria/operations_hysteria_install.go'].map(path => {
    const source = readFileSync(resolve(import.meta.dirname, '../../../agent', path), 'utf8');
    return path.startsWith('hysteria/') ? source.split('func hysteriaInstallFailure')[1]!.split('func hysteriaStepEvent')[0]! : source;
  });
  const phrases = sources.flatMap(source => [...source.matchAll(/"([^"\n]*[А-Яа-яЁё][^"\n]*)"/g)].map(match => match[1]!));
  expect(phrases.length).toBeGreaterThan(30);
  uiLanguage.value = 'en';
  for (const phrase of phrases) {
    expect(operationReason(phrase), phrase).not.toMatch(/[А-Яа-яЁё]/);
    expect(operationReason(`${phrase}: native detail`)).toBe(`${phrase}: native detail`);
  }
  const diagnostic = 'stderr: bind udp :443: address already in use\nконфигурация: /etc/hysteria/config.yaml';
  expect(operationReason(diagnostic)).toBe(diagnostic);
  uiLanguage.value = 'ru';
  for (const phrase of phrases) expect(operationReason(phrase)).toBe(phrase);
});

it('reactively translates operation helpers and validation without freezing at import time', () => {
  const labels = computed(() => [operationKind('amneziawg.install'), operationState('restored'), stepName('awg.install.prepare'), elapsedTime(0, 3661000)]);
  expect(labels.value[0]).toBe('Установка AmneziaWG');
  uiLanguage.value = 'en';
  expect(labels.value).toEqual(['AmneziaWG installation', 'Previous settings restored', 'Preparing the server', '1 h 1 min 1 sec']);
  expect(operationReason('SSH_CONNECTION_FAILED')).toBe('Failed to connect over SSH.');
  expect(operationReason('AGENT_CONNECTION_FAILED')).toBe(`The VPN server did not connect to ${serviceName.value}.`);
  expect(stepDescription('awg.install.agent')).toContain(`connection to ${serviceName.value}.`);
  expect(stepName('future.unknown')).toBe('future.unknown');
  expect(operationReason('UNKNOWN_CODE')).toBe('UNKNOWN_CODE');
  expect(identityErrors({ node_name: '', region: '', ssh_host: '', ssh_port: 0, bootstrap_user: '', bootstrap_password: '' })).toEqual({
    node_name: 'Only Latin letters, digits, hyphens, dots, and underscores.', ssh_host: 'Enter an IP address without a domain, port, or zone.', ssh_port: 'Port from 1 to 65535', bootstrap_user: 'Enter a user', bootstrap_password: 'Enter a password',
  });
  uiLanguage.value = 'ru';
  expect(labels.value[0]).toBe('Установка AmneziaWG');
});

it('switches mounted progress, counts and durations while preserving the server name', async () => {
  const host = document.createElement('div');
  const app = createApp(() => h(OperationProgress, { operation: { id: 'op', node_id: 'node', node_name: 'Сервер', kind: 'hysteria2.restart', state: 'done', current_step: 'node.restart', started_at_ms: 1000, finished_at_ms: 62000, steps: [{ type: 'node.restart', state: 'applied', completed_at_ms: 62000 }] } }));
  app.mount(host);
  try {
    expect(host.textContent).toContain('Завершено 1 из 1 этапов');
    uiLanguage.value = 'en'; await nextTick();
    expect(host.textContent).toContain('Completed 1 of 1 steps');
    expect(host.textContent).toContain('Duration 1 min 1 sec');
    expect(host.querySelector('.operation-summary strong')?.textContent).toBe('Сервер');
    expect(host.querySelector('ol')?.getAttribute('aria-label')).toBe('Operation steps');
    uiLanguage.value = 'ru'; await nextTick();
    expect(host.textContent).toContain('Продолжительность 1 мин 1 сек');
  } finally { app.unmount() }
});

it('localizes saved release results and the panel operation label', () => {
  const result = 'All installed components verified; release update completed';
  uiLanguage.value = 'ru';
  expect(operationReason(result)).toBe('Все установленные компоненты проверены. Обновление завершено.');
  expect(operationReason('waiting for LazGate to start the expected version')).toBe('Ожидаем запуска панели с ожидаемой версией');
  expect(operationKind('release.lazgate')).toBe('Обновление панели');
  uiLanguage.value = 'en';
  expect(operationReason(result)).toBe(result);
  expect(operationKind('release.lazgate')).toBe('Panel update');
});
