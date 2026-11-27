import type { InjectionKey } from 'vue';
import type { createAuthService } from './service';

export interface AuthContext {
  name: string;
  service: ReturnType<typeof createAuthService>;
  enter: () => void;
}
export const authContext: InjectionKey<AuthContext> = Symbol('admin-auth');
