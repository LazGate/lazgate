<script setup lang="ts">
import { ElIcon } from 'element-plus';
import { ArrowDown, User } from '@element-plus/icons-vue';
defineProps<{ name: string }>();
</script>
<template>
  <ElIcon class="user-menu-icon"><User /></ElIcon>
  <span class="user-menu-name">{{ name }}</span>
  <ElIcon><ArrowDown /></ElIcon>
</template>
<style scoped>
.user-menu-icon.el-icon { margin: 0 8px 0 0; }
.user-menu-name { max-width: 160px; overflow: hidden; text-overflow: ellipsis; }
</style>
