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

## Optional VPN runtime dependencies

Native Amnezia provisioning downloads AmneziaWG tools and the separately licensed
Linux kernel module as pinned Ubuntu packages. The kernel module is GPL-2.0.
Its compatibility source correction by VaisVaisov is fetched from
[amnezia-vpn/amneziawg-linux-kernel-module, commit 62189503fa51bc049d826e226fdb49ee683f53f2](https://github.com/amnezia-vpn/amneziawg-linux-kernel-module/commit/62189503fa51bc049d826e226fdb49ee683f53f2)
and verified before being installed in the module's source tree. This source is
not embedded in the LazGate executable. The module's original copyright and
license notices remain in its source/package.

The MIT-licensed [bivlked/amneziawg-installer v6.4.0](https://github.com/bivlked/amneziawg-installer/releases/tag/v6.4.0)
(Ivan Bondarev) was consulted for compatibility analysis. Its installer and
management scripts are not bundled or executed by native provisioning.

The installer downloads existing Linux binaries of the MIT-licensed
ro-gri/laz-hysteria release app/v2.0.1+hy.2.14.0, without building or patching it.
IDNA lookup normalization is implemented in the fork itself.
Upstream copyright: 2023 Toby. The source and its MIT license
are available at https://github.com/ro-gri/laz-hysteria.
The release URL is pinned in internal/server/agent/hysteria/native/installation.go;
SHA-256 checksums are read from hashes.txt in the same release.
Dependencies retain their own licenses.

The panel uses the upstream `github.com/apernet/hysteria/extras/v2/obfs` package
(v2.14.0, MIT) for external Hysteria listener checks.

Hysteria license:

Copyright 2023 Toby

Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the “Software”), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED “AS IS”, WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
