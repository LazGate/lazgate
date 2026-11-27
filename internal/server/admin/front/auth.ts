import { componentLanguage } from '@shared/languages';
import { createApp, h } from 'vue';
import { createRouter, createWebHistory, RouterView } from 'vue-router';
import { ElConfigProvider } from 'element-plus';
import { uiLanguage } from '@shared/uiText';
import AuthView from './auth/AuthView.vue';
import { authContext } from './auth/context';
import { createAuthService } from './auth/service';
import { createAppI18n } from '@shared/i18n';
import { serviceName } from '@shared/serviceName';
import '@shared/theme';

const prefix = document.body.dataset.webPrefix || '/admin';
const router = createRouter({
  history: createWebHistory(`${prefix}/`),
  routes: [
    { path: '/login', name: 'login', component: AuthView },
    { path: '/invite/:token', name: 'invite', component: AuthView },
    { path: '/:pathMatch(.*)*', redirect: '/login' },
  ],
});
const app = createApp({ render: () => h(ElConfigProvider, { locale: componentLanguage(uiLanguage.value) }, { default: () => h(RouterView) }) });
app.provide(authContext, {
  name: serviceName.value,
  service: createAuthService(prefix),
  enter: () => window.location.assign(`${prefix}/`),
});
app.use(createAppI18n());
app.use(router);
router.isReady().then(() => app.mount('#app'));
