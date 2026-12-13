<script setup lang="ts">
import { computed, inject, ref, watch } from 'vue';
import { adminContext } from '../context';
import { uiText, uiLanguage } from '@shared/uiText';
import { formatDateTime } from '@shared/datetime';
import { elapsedTime, operationReason, type OperationAction } from './operationProgress';

import { operationActionTitle } from './operationActionTitle';

const props = defineProps<{ action: OperationAction; current: boolean; operationId?: string; operationKind?: string }>();
const session = inject(adminContext, undefined);
const outputPath = computed(() => `/nodes/operations/${props.operationId}/actions/${props.action.id}/output?view=1`);
const hasMoreOutput = computed(() => session && props.operationId && props.action.full_output && (
  props.action.truncated || props.action.output === '<redacted>' || props.action.output === '[sensitive command output omitted]'
));
const expandedOutput = ref(false);
const fullText = ref<string>();
const loadFailed = ref(false);
watch([expandedOutput, outputPath, hasMoreOutput, () => props.action.state, () => props.action.output], async ([expanded], _, onCleanup) => {
  fullText.value = undefined;
  if (!expanded || !hasMoreOutput.value || !session) return;
  loadFailed.value = false;
  const controller = new AbortController();
  onCleanup(() => controller.abort());
  try {
    const text = await session.text(outputPath.value, {signal: controller.signal});
    if (!controller.signal.aborted) fullText.value = text;
  } catch {
    if (!controller.signal.aborted) { expandedOutput.value = false; loadFailed.value = true }
  }
});
const ssh = computed(() => !props.action.kind || props.action.kind.startsWith('ssh'));
const status = computed(() => {
  if (props.action.state==='unobserved' || (props.operationKind?.endsWith('.install') && props.action.kind==='check' &&
      props.action.state==='failed' && props.action.output?.startsWith('No bidirectional traffic observed during verification:')))
    return {text:'Traffic not yet confirmed', tone:'warning'};
  switch (props.action.state) {
    case 'done': return { text: 'Succeeded', tone: 'success' };
    case 'failed': return { text: 'Error', tone: 'error' };
    case 'rebooted': return {text:'Reboot detected, verification required',tone:'warning'};
    case 'interrupted': return { text: 'Interrupted', tone: 'warning' };
    case 'waiting_reboot': return {text:'Waiting for server reboot',tone:'active'};
    case 'waiting': return {text:'Waiting for resource',tone:'active'};
    case 'verifying': return {text:'Verifying result',tone:'active'};
    case 'recovering': return {text:'Recovering',tone:'active'};
    case 'intervention': return {text:'Intervention required',tone:'error'};
    case 'stopped': return {text:'Service stopped; result unknown',tone:'warning'};
    case 'not_applicable': return {text:'Not applicable',tone:'muted'};
    case 'running': return props.current ? { text: 'In progress', tone: 'active' } : { text: 'Result unknown', tone: 'warning' };
    case 'pending': return { text: 'Waiting', tone: 'muted' };
    case 'cancelled': return { text: 'Cancelled', tone: 'warning' };
    default: return { text: 'Result unknown', tone: 'warning' };
  }
});
const address = computed(() => {
  const host = props.action.host;
  // Older panel journals only recorded the loopback host.
  if (props.operationKind === 'release.lazgate' && host === 'localhost') return '127.0.0.1';
  return (host || uiText('Unknown')).replace(/^(\[[^\]]+\]|[^:]+):22$/, '$1');
});
const shell = computed(() => {
  if (props.action.executor==='root (systemd)' && props.action.kind==='ssh') return '/bin/sh';
  switch (props.action.kind) {
    case 'ssh.script':
    case 'ssh.sh': return '/bin/sh';
    case 'ssh.python': return '/usr/bin/python3';
    case 'ssh.exec': return uiText('Direct execution');
    case 'ssh':
      // Earlier release executors recorded Popen(argv) under the generic SSH kind.
      if (props.action.step === 'release.observe') return uiText('Direct execution');
  }
  return uiText('Unknown');
});
const executor = computed(() => {
  const name = props.action.executor;
  if (name === 'LazGate' || name === 'Panel') return uiText('Panel');
  return name === 'VPS systemd' ? 'systemd' : name;
});
const description = computed(() => operationActionTitle(props.action));
const output = computed(() => {
  const text = fullText.value ?? props.action.output;
  if (props.action.name?.startsWith('UFW permission removed - ') && text) return uiText(text);
  if (text && /LAZGATE_(ACTION_|UFW_)/.test(text))
    return text.split('\n').filter(line=>!/^LAZGATE_(ACTION_(BEGIN|EXIT|NAME|SCRIPT)|UFW_(RECORD|APPLIED|REPORT))\b/.test(line)).join('\n').trim();
  return (props.action.kind === 'wait' || props.action.name === 'UFW changes rolled back') && text ? operationReason(text) : text;
});
const reason = computed(() => status.value.tone === 'error' ? output.value?.trim().split('\n').at(-1)?.slice(0, 240) : '');
</script>

<template>
  <article class="execution-action" :data-state="status.tone">
    <div class="action-heading">
      <span v-if="ssh || action.kind === 'filesystem'" class="executor"><span>{{ address }}</span><span>{{ executor }}</span><code>{{ ssh ? shell : uiText('File system') }}</code></span>
      <span v-else>{{ executor }} → {{ action.kind === 'http' ? 'API' : uiText(action.kind || 'Action') }} {{ action.host }}</span>
      <span>{{ description }}<template v-if="action.history"> · {{ uiText('Checks: {count}', {count:String(action.history.length+1)}) }}</template></span>
      <strong class="action-status" role="status">{{ uiText(status.text) }}</strong>
    </div>
    <p v-if="reason" class="failure">{{ reason }}</p>
    <details v-if="action.command" class="action-command"><summary>{{ uiText('Full command') }}</summary>
      <pre class="action-output">{{ action.command }}</pre>
    </details>
    <details @toggle="!($event.currentTarget as HTMLDetailsElement).open && (expandedOutput = false)"><summary>{{ uiText('Result') }}</summary><div class="action-result">
      <span v-if="action.kind === 'http' && action.http_status">HTTP {{ action.http_status }}</span>
      <span v-else-if="action.kind !== 'http' && action.exit_code !== undefined">{{ uiText('Code') }}: {{ action.exit_code }}</span>

      <span v-if="ssh && action.exit_code === undefined && action.state !== 'running'" class="muted">{{ uiText('No exit status received') }}</span>
    </div>
    <pre v-if="output" class="action-output">{{ output }}</pre>
    <span v-if="action.truncated && fullText === undefined" class="muted">{{ uiText('Output truncated') }}</span>
    <a v-if="hasMoreOutput" :href="session!.prefix + '/api/v1' + outputPath" target="_blank" rel="noopener noreferrer"
       :aria-expanded="expandedOutput" @click.exact.prevent="expandedOutput = !expandedOutput">{{ uiText('Full output') }}</a>
    <span v-if="expandedOutput && fullText === undefined" role="status">{{ uiText('Loading…') }}</span>
    <span v-if="loadFailed" role="alert">{{ uiText('Could not load full output') }}</span>
    <span v-if="expandedOutput && action.state === 'running'" class="muted">{{ uiText('While running, only output received so far is available.') }}</span>
    </details>
    <div class="action-timing muted">
      <span>{{ uiText('Start time') }}: <time :datetime="new Date(action.started_at_ms).toISOString()">{{ formatDateTime(action.started_at_ms, uiLanguage, 'seconds') }}</time></span>
      <template v-if="action.finished_at_ms">
        <span>{{ uiText('End time') }}: <time :datetime="new Date(action.finished_at_ms).toISOString()">{{ formatDateTime(action.finished_at_ms, uiLanguage, 'seconds') }}</time></span>
        <span>{{ uiText('Duration') }}: {{ elapsedTime(action.started_at_ms, action.finished_at_ms) }}</span>
      </template>
    </div>
    <details v-if="action.history">
      <summary>{{ uiText('Check history') }}</summary>
      <OperationAction v-for="previous in action.history" :key="previous.id" :action="previous" :current="false" :operation-id="operationId" :operation-kind="operationKind" />
    </details>
  </article>
</template>

<style scoped>
.execution-action { min-width: 0; padding: 8px 0; font-size: 12px; line-height: 1.5; border-top: 1px solid var(--el-border-color-lighter); }
.action-heading { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 10px; overflow-wrap: anywhere; }
.executor { display: inline-flex; background-color: rgb(96 165 250 / 8%); border: 1px solid var(--el-border-color); border-radius: 4px; }
.executor > * { padding: 1px 5px; }
.executor > * + * { border-left: 1px solid var(--el-border-color); }
.failure { margin: 3px 0; color: var(--el-color-danger); }
summary { cursor: pointer; }

.action-result, .action-timing { display: flex; flex-wrap: wrap; gap: 2px 12px; }
.action-result { margin-top: 2px; }
.action-status { font-weight: 600; }
[data-state="success"] .action-status { color: var(--el-color-success); }
[data-state="error"] .action-status { color: var(--el-color-danger); }
[data-state="warning"] .action-status { color: var(--el-color-warning); }
[data-state="active"] .action-status { color: var(--el-color-primary); }
.muted { color: var(--el-text-color-secondary); }
.action-output { max-height: 320px; max-width: 100%; margin: 4px 0; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; font-size: inherit; }
.action-timing { margin-top: 4px; font-size: 11px; }
.action-command { margin-top: 4px; }
.action-command summary { cursor: pointer; }
</style>
