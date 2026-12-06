<script setup lang="ts">
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import SettingsEditorPage from './SettingsEditorPage.vue';

const route = useRoute();
// A different target must never inherit the previous draft, attempt or checks.
const editorKey = computed(() => JSON.stringify([route.params.id, route.query.continuation, route.query.retry]));
</script>

<template>
  <SettingsEditorPage :key="editorKey" />
</template>
