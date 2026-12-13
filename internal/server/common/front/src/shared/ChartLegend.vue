<script setup lang="ts">
defineProps<{ items: { id: string; label: string; color?: string }[] }>();
const hidden = defineModel<string[]>('hidden', { required: true });
function toggle(id: string) {
  hidden.value = hidden.value.includes(id) ? hidden.value.filter(key => key !== id) : [...hidden.value, id];
}
</script>
<template>
  <div class="chart-legend">
    <button v-for="item in items" :key="item.id" type="button" :aria-pressed="!hidden.includes(item.id)" @click="toggle(item.id)">
      <slot name="marker" :id="item.id"><span :style="{backgroundColor:item.color}" aria-hidden="true"></span></slot>
      {{ item.label }}
    </button>
  </div>
</template>
<style scoped>
.chart-legend {display:flex;flex-wrap:wrap;gap:4px 12px;padding:3px}
button {display:inline-flex;align-items:center;gap:7px;cursor:pointer;background:none;border:0;color:inherit;font:inherit;padding:5px}
button span {width:20px;height:3px;border-radius:2px}
button[aria-pressed=false] {opacity:.65;text-decoration:line-through}
button:focus-visible {outline:2px solid var(--el-color-primary);outline-offset:1px}
</style>
