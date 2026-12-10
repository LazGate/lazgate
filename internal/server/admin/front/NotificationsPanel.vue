<script setup lang="ts">
import { message } from '@shared/uiText';

import { inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElEmpty, ElRadioButton, ElRadioGroup } from 'element-plus';
import { CheckCheck, ChevronRight, RefreshCw } from '@lucide/vue';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import { adminContext } from './context';
import { notificationPath, notificationSubject, notificationTitle, type Notification } from './notifications';
const emit=defineEmits<{navigate:[]}>();
const session=inject(adminContext)!;const router=useRouter();const {t,locale}=useI18n();
const items=ref<Notification[]>([]),unread=ref(true),more=ref(false),loaded=ref(false),loading=ref(false),mutating=ref(false),error=ref('');
let controller:AbortController|undefined;
async function load(append=false){
 controller?.abort();controller=new AbortController();const {signal}=controller;
 loading.value=true;error.value='';
 try{const page=await session.json<{items:Notification[];has_more:boolean;unread:number}>(`/notifications?unread=${unread.value}&offset=${append?items.value.length:0}`,{signal});if(signal.aborted)return;items.value=append?[...items.value,...page.items]:page.items;more.value=page.has_more;session.unread.value=page.unread;loaded.value=true}
 catch(e){if(!signal.aborted)error.value=publicError(e,t)}finally{if(!signal.aborted)loading.value=false}
}
async function read(item?:Notification){
 mutating.value=true;error.value='';
 try{
  await session.json(item?`/notifications/${item.id}/read`:'/notifications/read',{method:'POST',body:{}});
  session.notificationsChanged();
  if(item){await router.push(notificationPath(item));emit('navigate')}else await load();
 }catch(e){error.value=publicError(e,t)}finally{mutating.value=false}
}
watch(unread,()=>load());watch(session.notificationsRevision,()=>load());onMounted(()=>load());onUnmounted(()=>controller?.abort());
</script>
<template>
 <div class="notification-heading"><strong>{{uiText("Notifications")}}</strong><div class="notification-actions"><ElButton text class="notification-refresh" :icon="RefreshCw" :title="uiText('Refresh')" :aria-label="uiText('Refresh')" :loading="loading" @click="load()" /><ElButton text :icon="CheckCheck" :disabled="!session.unread.value" :loading="mutating" @click="read()">{{uiText("Mark all as read")}}</ElButton></div></div>
 <div class="notification-tools"><ElRadioGroup v-model="unread" size="small"><ElRadioButton :value="true">{{uiText(message("Unread", "filter"))}}</ElRadioButton><ElRadioButton :value="false">{{uiText("All")}}</ElRadioButton></ElRadioGroup></div>
 <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
 <div class="notification-list" :aria-busy="loading">
  <ElEmpty v-if="!items.length&&loaded" :description="uiText('No notifications')" :image-size="48" />
  <article v-for="item in items" :key="item.id" :class="{'is-unread':!item.read}">
   <ElButton text class="notification-link" :disabled="mutating" @click="read(item)"><span><span v-if="item.kind==='release'" class="release-notice">{{uiText('New version available')}} <strong>{{item.subject}}</strong></span><template v-else><strong>{{notificationTitle(item)}}</strong><span>{{notificationSubject(item)}}</span></template><time>{{formatDateTime(item.created_ms,locale)}}</time></span><ChevronRight :size="16" aria-hidden="true" /></ElButton>
   <span v-if="!item.read" class="unread-label">{{uiText(message("Unread", "notification"))}}</span>
  </article>
  <ElButton v-if="more" :loading="loading" @click="load(true)">{{uiText("Show more")}}</ElButton>
 </div>
</template>
<style scoped>
.notification-heading,.notification-tools{display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;}
.notification-actions{display:flex;align-items:center;gap:4px;flex-shrink:0;}
.notification-actions .el-button+.el-button{margin-left:0;}
.notification-refresh{width:32px;height:32px;padding:0;flex-shrink:0;}
.notification-tools{margin:8px 0;}.notification-list{max-height: min(60vh, 520px);overflow-y:auto;}
article{border-bottom:1px solid var(--el-border-color-lighter);padding:8px 0;}article.is-unread{border-left:2px solid var(--el-color-primary);padding-left:8px;}
.notification-link{width:100%;height:auto;padding:4px;text-align:left;white-space:normal;}.notification-link :deep(>span){display:flex;width:100%;justify-content:space-between;gap:8px;}.notification-link span span,.notification-link strong,.notification-link time{display:block;overflow-wrap:anywhere;line-height:1.5;}.notification-link svg{flex-shrink:0;}.notification-link time,.unread-label{font-size:12px;color:var(--el-text-color-secondary);}.unread-label{padding-left:4px;}
.notification-link .release-notice strong{display:inline}
</style>
