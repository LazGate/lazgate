<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { computed, inject, onUnmounted, ref } from 'vue';
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput } from 'element-plus';
import { APIError } from '@shared/api';
import { useI18n } from '@shared/i18n';
import { useClientError } from './localization';
import { clientContext } from './context';
const session = inject(clientContext)!;
const { t } = useI18n();
const { error, errorText } = useClientError(t);
const answer = ref(''), pending = ref(false);
const now = ref(Date.now());
const timer = setInterval(() => { now.value = Date.now() }, 500);
onUnmounted(() => clearInterval(timer));
const expired = computed(() => !!session.challenge.value && session.challenge.value.expires_at * 1000 <= now.value);
const prompt = computed(() => {
  const c = session.challenge.value;
  if (!c) return '';
  if (c.start + 4 <= c.length) return uiText("Enter username characters {from} through {to}. Count from the first character.", { from: c.start + 1, to: c.start + 4 });
  const prompts = ["Enter the last character of your username, followed by the first three.", "Enter the last two characters of your username, followed by the first two.", "Enter the last three characters of your username, followed by the first character."];
  return uiText(prompts[c.length - c.start - 1]!);
});
async function renew() {
  if (pending.value) return;
  pending.value = true; error.value = '';
  try { await session.resetChallenge(); answer.value = ''; now.value = Date.now() }
  catch { error.value = "Could not get a challenge. Please try again." }
  finally { pending.value = false }
}
async function submit() { now.value = Date.now(); if (!answer.value || pending.value || expired.value) return; pending.value = true; error.value = ''; try { await session.unlock(answer.value); answer.value = '' } catch (reason) { error.value = reason instanceof APIError ? reason.status === 403 ? "Code not accepted. Check the requested characters." : "Could not open the page. Please try again." : reason instanceof Error ? reason.message : "Could not complete verification" } finally { now.value = Date.now(); pending.value = false } }
</script>
<template>
  <section class="client-access"><h1>{{ uiText("Access") }}</h1><p v-if="session.challenge.value && !expired" class="form-notice">{{ prompt }}</p>
    <ElAlert v-if="expired" :title="uiText('This challenge has expired. Get a new challenge.')" type="warning" :closable="false" show-icon class="form-error" />
    <ElAlert v-if="error && error !== 'This challenge has expired. Get a new challenge.'" :title="errorText" type="error" :closable="false" show-icon class="form-error" />
    <ElButton v-if="expired" type="primary" :loading="pending" @click="renew">{{ uiText("Get a new challenge") }}</ElButton>
    <ElForm v-else label-position="top" autocomplete="off" @submit.prevent="submit"><ElFormItem :label="uiText('Code')"><ElInput v-model="answer" name="access_check" autocomplete="one-time-code" autocapitalize="none" :spellcheck="false" :maxlength="4" :disabled="pending || !session.challenge.value" autofocus /></ElFormItem><ElButton native-type="submit" type="primary" :loading="pending" :disabled="!answer || !session.challenge.value">{{ uiText("Open") }}</ElButton></ElForm>
  </section>
</template>
