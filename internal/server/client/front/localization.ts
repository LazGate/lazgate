import { computed, shallowRef } from 'vue';
import { uiText, serverMessage } from '@shared/uiText';
import { publicError } from '@shared/error';
import type { ClientProfile } from './model';

const builtInDescriptions: Record<string, readonly string[]> = {
  all: ["All internet traffic through VPN; local networks directly", "Subscription without filtering"],
  'blocked-tg': ["Subscription with a routing profile"],
  'blocked-social-ai': ['Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn'],
};

export function profileDescription(profile: ClientProfile) {
  const description = profile.description || '';
  return profile.protocol === 'hysteria2' && profile.kind === 'hp_subscription' && profile.client === 'happ'
    && builtInDescriptions[profile.slug]?.includes(serverMessage(description)) ? uiText(description) : description;
}

export class ClientUIError extends Error {}

// Keep the error source so an already-visible message follows language changes.
export function useClientError(t: (key: string, args?: Record<string, string>) => string) {
  const error = shallowRef<unknown>('');
  const errorText = computed(() => typeof error.value === 'string' ? uiText(error.value) : error.value instanceof ClientUIError ? uiText(error.value.message) : publicError(error.value, t));
  return { error, errorText };
}
