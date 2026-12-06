<script setup lang="ts">
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import InstallEditor from './InstallEditor.vue';

const route = useRoute();
// A different target must never inherit the previous draft, attempt or checks.
const editorKey = computed(() => JSON.stringify([route.params.protocol, route.query.installation]));
</script>

<template>
  <InstallEditor :key="editorKey" />
</template>
