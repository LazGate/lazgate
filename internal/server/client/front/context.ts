import type { InjectionKey } from 'vue';
import type { ClientSession } from './session';
export const clientContext: InjectionKey<ClientSession> = Symbol('client-session');
