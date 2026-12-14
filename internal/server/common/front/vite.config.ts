import { defineConfig } from 'vitest/config';
import vue from '@vitejs/plugin-vue';
import { fileURLToPath, URL } from 'node:url';

export default defineConfig({
  plugins: [vue()],
  base: './',
  resolve: {
    alias: [
      { find: '/admin-front', replacement: fileURLToPath(new URL('../../admin/front', import.meta.url)) },
      { find: '@shared', replacement: fileURLToPath(new URL('./src/shared', import.meta.url)) },
      { find: /^(vue|vue-router|vue-i18n|vue-echarts|element-plus|echarts|ipaddr.js|luxon|@element-plus\/icons-vue|@lucide\/vue)(.*)$/, replacement: fileURLToPath(new URL('./node_modules', import.meta.url)) + '/$1$2' },
    ],
  },
  build: {
    outDir: '../web/vue/dist',
    emptyOutDir: true,
    manifest: 'manifest.json',
    cssCodeSplit: false,
    license: { fileName: 'THIRD_PARTY_LICENSES.md' },
    rolldownOptions: {
      input: {
        auth: fileURLToPath(new URL('../../admin/front/auth.ts', import.meta.url)),
        admin: fileURLToPath(new URL('../../admin/front/main.ts', import.meta.url)),
        client: fileURLToPath(new URL('../../client/front/main.ts', import.meta.url)),
      },
      output: {
        entryFileNames: '[name].js',
        chunkFileNames: 'chunks/[name]-[hash].js',
        assetFileNames: '[name][extname]',
        codeSplitting: {
          groups: [{ name: 'zrender', test: /[\\/]node_modules[\\/]zrender[\\/]/ }],
        },
      },
    },
  },
  server: {
    host: 'admin.localhost',
    fs: { allow: [fileURLToPath(new URL('../../..', import.meta.url))] },
    proxy: {
      '/admin/api': 'http://127.0.0.1:18088',
      '/admin/assets': 'http://127.0.0.1:18088',
      '^/admin/(?:$|users?(?:/|$)|nodes(?:/|$)|cascades(?:/|$)|administration(?:/|$)|deleted$)': 'http://127.0.0.1:18088',
    },
  },
  test: { root: '../..', include: ['{admin,client}/front/**/*.test.ts', 'common/front/src/**/*.test.ts'], environment: 'jsdom', clearMocks: true },
});
