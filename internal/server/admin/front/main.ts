import { createApp } from 'vue';
import { createRouter, createWebHistory } from 'vue-router';
import AdminApp from './AdminApp.vue';
import UsersPage from './users/UsersPage.vue';
import { createAdminSession } from './session';
import { adminContext } from './context';
import { createAppI18n } from '@shared/i18n';
import '@shared/theme';

const prefix = document.body.dataset.webPrefix || '/admin';
const session = createAdminSession(prefix);
const router = createRouter({
  history: createWebHistory(`${prefix}/`),
  routes: [
    { path: '/', component: () => import('./dashboard/DashboardPage.vue') },
    { path: '/users', component: UsersPage },
    { path: '/users/deleted', component: UsersPage },
    { path: '/user/:id', component: () => import('./users/UserPage.vue') },
    { path: '/user/:id/connections', component: UsersPage },
    { path: '/user/:id/deleted-connections', component: UsersPage },
    { path: '/nodes', component: () => import('./nodes/NodesPage.vue') },
    { path: '/nodes/operations/:operationId?', component: () => import('./nodes/OperationsPage.vue') },
    { path: '/nodes/install/:protocol(hysteria|amnezia|masque|shoes)', component: () => import('./install/InstallPage.vue') },
    { path: '/nodes/:id', component: () => import('./nodes/NodePage.vue') },
    { path: '/nodes/:id/settings', component: () => import('./settings/SettingsPage.vue') },
	{ path: '/cascades', component: () => import('./cascades/CascadesPage.vue') },
	{ path: '/cascades/new', component: () => import('./cascades/CascadeEditor.vue') },
	{ path: '/cascades/:id', component: () => import('./cascades/CascadePage.vue') },
	{ path: '/cascades/:id/edit', component: () => import('./cascades/CascadeEditor.vue') },
    { path: '/administration/updates', component: () => import('./administration/UpdatesPage.vue') },
    { path: '/administration', component: () => import('./administration/SystemPage.vue') },
    { path: '/administration/invites', component: () => import('./administration/AdministrationPage.vue') },
    { path: '/administration/settings', component: () => import('./administration/ApplicationSettingsPage.vue') },
    { path: '/administration/audit', component: () => import('./administration/AuditPage.vue') },
    { path: '/administration/policies', component: () => import('./administration/PoliciesPage.vue') },
    { path: '/administration/admins', component: () => import('./administration/AdministrationPage.vue') },
  ],
});
const app = createApp(AdminApp);
app.provide(adminContext, session);
app.use(createAppI18n());
app.use(router);
router.isReady().then(() => app.mount('#app'));
