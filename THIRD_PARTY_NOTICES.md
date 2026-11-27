# Frontend Third-Party Notices

The frontend uses Element Plus and its official Vue icons under the MIT license,
and Apache ECharts under the Apache License 2.0. The Vue ECharts integration is
MIT-licensed. Other bundled dependencies retain their respective licenses.

Vite generates `internal/server/web/vue/dist/THIRD_PARTY_LICENSES.md` during
every production build. This file includes the bundled packages' copyright
notices and full license texts. It is embedded in the Go server alongside the
frontend assets and is available from the administrator menu under component
licenses (`<admin-prefix>/assets/vue/THIRD_PARTY_LICENSES.md`).

The generated notices must remain part of distributed server binaries/assets.
The project's own license is unchanged.
