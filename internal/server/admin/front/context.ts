import type { InjectionKey } from 'vue';
import type { AdminSession } from './session';
export const adminContext: InjectionKey<AdminSession> = Symbol('admin');
