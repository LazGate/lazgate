<script setup lang="ts">
import { computed, inject } from 'vue';
import { adminContext } from '../context';
import { uiText, uiLanguage } from '@shared/uiText';
import { formatDateTime } from '@shared/datetime';
import { elapsedTime, stepName, type OperationAction } from './operationProgress';

const props = defineProps<{ action: OperationAction; current: boolean; operationId?: string }>();
const session = inject(adminContext, undefined);
const downloadURL = computed(() => session && props.operationId ? `${session.prefix}/api/v1/nodes/operations/${props.operationId}/actions/${props.action.id}/output` : undefined);
const ssh = computed(() => !props.action.kind || props.action.kind.startsWith('ssh'));
const status = computed(() => {
  switch (props.action.state) {
    case 'done': return { text: 'Succeeded', tone: 'success' };
    case 'failed': return { text: 'Error', tone: 'error' };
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
const address = computed(() => (props.action.host || uiText('Unknown')).replace(/^(\[[^\]]+\]|[^:]+):22$/, '$1'));
const shell = computed(() => {
  switch (props.action.kind) {
    case 'ssh.script':
    case 'ssh.sh': return '/bin/sh';
    case 'ssh.python': return '/usr/bin/python3';
    case 'ssh.exec': return uiText('Direct execution');
    default: return uiText('Unknown');
  }
});
const description = computed(() => {
  if (props.action.name && props.action.name !== 'SSH command') {
    const [purpose, ...target] = props.action.name.split(' - ');
    return [uiText(purpose), ...target].join(' - ');
  }
  return props.action.name ? stepName(props.action.step) : props.action.command?.split('\n')[0];
});
const reason = computed(() => status.value.tone === 'error' ? props.action.output?.trim().split('\n').at(-1)?.slice(0, 240) : '');
</script>

<template>
  <article class="execution-action" :data-state="status.tone">
    <div class="action-heading">
      <span v-if="ssh" class="executor"><span>VPS {{ address }}</span><span>{{ action.executor }}</span><code>{{ shell }}</code></span>
      <span v-else>{{ action.executor }} → {{ action.kind === 'http' ? 'API' : uiText(action.kind || 'Action') }} {{ action.host }}</span>
      <span>{{ description }}</span>
      <strong class="action-status" role="status">{{ uiText(status.text) }}</strong>
    </div>
    <p v-if="reason" class="failure">{{ reason }}</p>
    <details v-if="action.command" class="action-command"><summary>{{ uiText('Full command') }}</summary>
      <pre class="action-output">{{ action.command }}</pre>
    </details>
    <details><summary>{{ uiText('Result') }}</summary><div class="action-result">
      <span v-if="action.kind === 'http' && action.http_status">HTTP {{ action.http_status }}</span>
      <span v-else-if="action.kind !== 'http' && action.exit_code !== undefined">{{ uiText('Code') }}: {{ action.exit_code }}</span>

      <span v-if="ssh && action.exit_code === undefined && action.state !== 'running'" class="muted">{{ uiText('No exit status received') }}</span>
    </div>
    <pre v-if="action.output" class="action-output">{{ action.output }}</pre>
    <span v-if="action.truncated" class="muted">{{ uiText('Output truncated') }}</span>
    <a v-if="action.full_output && downloadURL" :href="downloadURL" download>{{ uiText('Download full output') }}</a>
    <span v-if="action.full_output && action.state === 'running'" class="muted">{{ uiText('While running, downloads contain output received so far.') }}</span>
    </details>
    <div class="action-timing muted">
      <span>{{ uiText('Start time') }}: <time :datetime="new Date(action.started_at_ms).toISOString()">{{ formatDateTime(action.started_at_ms, uiLanguage) }}</time></span>
      <template v-if="action.finished_at_ms">
        <span>{{ uiText('End time') }}: <time :datetime="new Date(action.finished_at_ms).toISOString()">{{ formatDateTime(action.finished_at_ms, uiLanguage) }}</time></span>
        <span>{{ uiText('Duration') }}: {{ elapsedTime(action.started_at_ms, action.finished_at_ms) }}</span>
      </template>
    </div>
  </article>
</template>

<style scoped>
.execution-action { min-width: 0; padding: 8px 0; font-size: 12px; line-height: 1.5; border-top: 1px solid var(--el-border-color-lighter); }
.action-heading { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 10px; overflow-wrap: anywhere; }
.executor { display: inline-flex; border: 1px solid var(--el-border-color); border-radius: 4px; }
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
