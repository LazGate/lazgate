import { computed, shallowRef } from 'vue';
import { uiText, serverMessage } from '@shared/uiText';
import { publicError } from '@shared/error';
import type { ClientProfile } from './model';

const builtInDescriptions: Record<string, readonly string[]> = {
  all: ["All internet traffic through VPN; local networks directly", "Subscription without filtering", "Supported connections through the server; local domain names directly"],
  'blocked-tg': ["Subscription with a routing profile", "Selected domains through the server; other connections directly"],
  'blocked-social-ai': ['Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', "Selected domains through the server; other connections directly"],
};

export function profileDescription(profile: ClientProfile) {
  const description = profile.description || '';
  return builtInDescriptions[profile.slug]?.includes(serverMessage(description)) ? uiText(description) : description;
}

export class ClientUIError extends Error {}

// Keep the error source so an already-visible message follows language changes.
export function useClientError(t: (key: string, args?: Record<string, string>) => string) {
  const error = shallowRef<unknown>('');
  const errorText = computed(() => typeof error.value === 'string' ? uiText(error.value) : error.value instanceof ClientUIError ? uiText(error.value.message) : publicError(error.value, t));
  return { error, errorText };
}

const builtInGroups = new Set(["5db3958f-9f8f-5e8e-85b0-512144489737", "2ca4d7d6-dc8c-51bb-a43a-334cdba35c59", "9ed00321-0467-50bb-90b4-c0942fb1866a"]);

export function profileName(profile: ClientProfile) {
  return (profile.id.startsWith('b8153482-bb50-4b70-81fa-') || builtInGroups.has(profile.group_id || '')) && ['All', 'Telegram', 'Social AI'].includes(profile.name)
    ? uiText(profile.name) : profile.name || profile.slug;
}
