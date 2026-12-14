import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';

const [server, modulePath] = process.argv.slice(2);
const port = new URL(server).port;
const base = 'http://admin.localhost:' + port;
const client = 'http://client.localhost:' + port;
const { chromium } = await import(pathToFileURL(modulePath).href);
const browser = await chromium.launch();
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aE1kAAAAASUVORK5CYII=', 'base64');
const token = Buffer.alloc(32, 1).toString('base64url');
const preview = `<style>body { color: rgb(12, 34, 56) }</style><p>Preview</p><img src="https://example.com/preview.png"><script>parent.previewEscaped = true</script>`;
const summary = {
  user: { id: 'user-1', username: 'test', display_name: 'CSP user' },
  connections: [{ connection: { id: 'conn-1', node_id: 'node-1', name: 'VPN', protocol: 'amneziawg', desired_status: 'active', applied_status: 'active' }, node: { id: 'node-1', name: 'Node' } }],
  connection_groups: [{ id: 'group-1', name: 'VPN', connection_ids: ['conn-1'] }],
  representations: { 'conn-1': [{ id: 'amnezia-vpn', name: 'AmneziaVPN', client: 'amnezia', kind: 'amnezia_vpn', qr: true, import_scheme: 'vpn' }] },
  profiles: [], nodes: [], policy: { connection_limit: 2, allowed_node_ids: [] }, pin_enabled: true,
};
try {
  // This order is intentional: observe the candidate before testing enforcement.
  for (const mode of ['report', 'enforce', 'styles']) {
    const context = await browser.newContext({ locale: 'ru-RU' });
    const page = await context.newPage();
    page.setDefaultTimeout(15000);
    const errors = [], violations = [], styleReports = [];
    let geoRequests = 0, proofs = 0, qrKind = 'blob';
    page.on('pageerror', error => errors.push(error.message));
    page.on('console', message => {
      // Scripts cannot run in the sandbox, including a DOM event listener.
      // Chromium still logs inherited CSP violations from that frame.
      if (message.text().includes("style-src 'self'") && message.text().includes('report-only')) styleReports.push(message.text());
    });
    await page.exposeFunction('cspViolation', value => violations.push(value));
    await page.addInitScript(() => {
      if (window === window.top) localStorage.setItem('laz_admin_csrf:/admin', 'fixture');
      window.cspEvents = [];
      document.addEventListener('securitypolicyviolation', event => window.cspViolation({
        directive: event.effectiveDirective, blocked: event.blockedURI, disposition: event.disposition,
      }));
      const NativeEventSource = window.EventSource;
      window.EventSource = class extends NativeEventSource {
        constructor(...args) { super(...args); this.addEventListener('message', e => window.cspEvents.push(e.data)); }
      };
    });
    await page.route('**/*', async route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.hostname === 'ipwho.is') {
        geoRequests++;
        return route.fulfill({ json: { success: true, country_code: 'FI' }, headers: { 'Access-Control-Allow-Origin': '*' } });
      }
      if (url.hostname === 'example.com') return route.fulfill({ contentType: 'image/png', body: png });
      if (url.origin !== base && url.origin !== client) throw new Error(`Unexpected external request: ${url.origin}`);
      if (request.isNavigationRequest() && request.frame() === page.mainFrame()) {
        const response = await route.fetch(), headers = response.headers();
        const candidate = headers['content-security-policy-report-only'] || headers['content-security-policy'];
        assert.match(candidate, /script-src 'nonce-[^']+' 'strict-dynamic'/, `${path}: ${response.status()}`);
        delete headers['content-security-policy-report-only'];
        if (mode === 'report') {
          headers['content-security-policy'] = "frame-ancestors 'none'; base-uri 'self'; object-src 'none'";
          headers['content-security-policy-report-only'] = candidate;
        } else {
          headers['content-security-policy'] = candidate;
          if (mode === 'styles') headers['content-security-policy-report-only'] = "style-src 'self'";
        }
        return route.fulfill({ response, headers });
      }
      if (path.endsWith('/events')) return route.fulfill({ contentType: 'text/event-stream', body: 'data: {"id":"csp-event","message":"CSP event"}\n\n' });
      if (url.origin === base && path.includes('/api/v1/')) {
        if (path.endsWith('/auth/me')) return route.fulfill({ json: { principal: { name: 'CSP admin', role: 'owner', permissions: ['settings:write', 'nodes:write', 'users:write'] } } });
        if (path.endsWith('/auth/preferences')) return route.fulfill({ json: { language: 'ru', theme: 'light' } });
        if (path.endsWith('/status')) return route.fulfill({ json: { online_nodes: 0, total_nodes: 0, online_connections: 0, updated_at_ms: Date.now() } });
        if (path.endsWith('/updates')) return route.fulfill({ json: { releases: [] } });
        if (path.endsWith('/system/summary')) return route.fulfill({ json: { name: 'CSP app', version: 'test', started_at: new Date().toISOString(), uptime_seconds: 10, timezone: 'UTC', backend: 'sqlite', databases: [], public_url: base } });
        if (path.includes('/dashboard/')) return route.fulfill({ json: { summary: { online_nodes: 1, total_nodes: 1, online_users: 1, total_traffic_bytes: 30, availability_percent: 100, offline_duration_ms: 0 }, range: { bucket: 'hour' }, traffic_over_time: [1, 2].map(i => ({ bucket_start_ms: Date.now() - i * 3600000, rx_bytes: 10, tx_bytes: 20, total_bytes: 30 })), nodes: [], top_users_by_traffic: [] } });
        if (path.endsWith('/application-settings')) return route.fulfill({ json: { settings: { name: 'CSP app', blank_page_html: preview, telemetry_retention_days: 14, availability_retention_days: 30, traffic_retention_days: 30, telemetry_interval_seconds: 30, heartbeat_interval_seconds: 20 }, deployment: { timezone: 'UTC' } } });
        return route.fulfill({ json: [] });
      }
      if (path === '/api/v1/configs') {
        if (request.postDataJSON().answer) {
          assert.match(request.postDataJSON().pow_nonce, /^\d+$/); proofs++;
          return route.fulfill({ json: summary });
        }
        return route.fulfill({ json: { challenge: { start: 0, length: 8, signature: 'fixture', expires_at: Math.floor(Date.now() / 1000) + 300 }, pow_difficulty: 1 } });
      }
      if (path === '/api/v1/representation' || path === '/api/v1/representation/qr') {
        assert.equal(request.postDataJSON().connection_id, 'conn-1');
        assert.equal(request.postDataJSON().representation, 'amnezia-vpn');
        if (path === '/api/v1/representation') {
          return route.fulfill({ json: { body: 'vpn://test', content_type: 'text/plain', import_url: 'vpn://test' } });
        }
        return qrKind === 'blob'
          ? route.fulfill({ contentType: 'image/png', body: png })
          : route.fulfill({ json: { items: [`data:image/png;base64,${png.toString('base64')}`] } });
      }
      return route.continue();
    });

    await page.goto(`${base}/admin/login`);
    await page.locator('input').first().waitFor();
    assert.ok(await page.locator('#app').innerText());
    await page.goto(`${base}/admin/`);
    await page.locator('.traffic-chart svg').waitFor();
    await page.locator('.traffic-chart').hover();
    await page.goto(`${base}/admin/nodes`);
    await page.getByRole('heading', { name: 'Серверы', exact: true }).waitFor();
    await page.waitForFunction(() => window.cspEvents.length > 0);
    // Real SPA navigation loads a dynamic module from a nonced entry point.
    await page.getByRole('menuitem', { name: /Администрирование/ }).click();
    await page.getByRole('button', { name: 'Действия', exact: true }).click();
    await page.getByRole('menuitem', { name: /Настройки/ }).click();
    await page.getByRole('tab', { name: 'Публичная страница' }).click();
    const frame = page.frameLocator('iframe');
    await frame.getByText('Preview', { exact: true }).waitFor();
    assert.equal(await page.locator('iframe').getAttribute('sandbox'), '');
    assert.equal(await frame.locator('body').evaluate(el => getComputedStyle(el).color), 'rgb(12, 34, 56)');
    await frame.locator('img').evaluate(img => img.decode());
    assert.equal(await page.evaluate(() => window.previewEscaped), undefined);

    await page.goto(`${base}/admin/administration/updates?node_id=fixture-node`);
    const updatesHeading = page.getByRole('heading', { name: 'Обновления', exact: true });
    await updatesHeading.waitFor();
    await page.reload();
    await updatesHeading.waitFor();

    await page.goto(`${base}/admin/nodes/install/amnezia`);
    await page.locator('input').first().waitFor();
    // Exercise the application's geo lookup, not a synthetic fetch.
    await page.getByLabel('IP', { exact: true }).fill('8.8.8.8');
    await page.waitForFunction(() => document.body.innerText.includes('Финляндия'));
    assert.ok(geoRequests > 0);

    await page.goto(`${client}/${token}`);
    await page.locator('input[name="access_check"]').fill('test');
    await page.getByRole('button', { name: 'Открыть', exact: true }).click();
    await page.getByRole('heading', { name: 'Конфигурации', level: 1 }).waitFor();
    await page.getByText('CSP user', { exact: true }).first().waitFor();
    assert.equal(proofs, 1);
    const vpnFormat = page.getByRole('button', { name: '.vpn', exact: true });
    for (const kind of ['blob', 'data']) {
      qrKind = kind;
      await vpnFormat.click();
      const img = page.locator('.client-qr');
      await img.waitFor();
      await img.evaluate(image => image.decode());
      assert.ok((await img.getAttribute('src')).startsWith(`${kind}:`));
      assert.equal(await page.getByRole('link', { name: 'Открыть', exact: true }).getAttribute('href'), 'vpn://test');
      await vpnFormat.click();
      await img.waitFor({ state: 'detached' });
    }
    await page.waitForTimeout(100);
    assert.deepEqual(errors, []);
    if (mode === 'styles') {
      assert.ok(styleReports.length > 0, 'style audit must observe the inline preview styles');
      assert.ok(violations.every(v => v.disposition === 'report' && v.directive.startsWith('style-src')), JSON.stringify(violations));
    } else assert.deepEqual(violations, []);
    console.log(mode, 'application checks passed', JSON.stringify({ violations, inlineStyleReports: styleReports.length }));

    if (mode !== 'styles') {
      // Parser-inserted, untrusted script must be reported/blocked. No addScriptTag
      // here: strict-dynamic intentionally trusts non-parser-inserted loaders.
      await page.evaluate(() => {
        const nonce = document.querySelector('script[nonce]').nonce;
        const frame = document.createElement('iframe');
        frame.srcdoc = `<script nonce="${nonce}">try { new Function('parent.cspEval = true')() } catch { parent.cspEvalBlocked = true }<\/script><script>parent.cspInjected = true<\/script><img src=x onerror="parent.cspHandler = true">`;
        document.body.append(frame);
      });
      await page.waitForTimeout(200);
      assert.ok(violations.some(v => v.blocked === 'eval'));
      assert.equal(await page.evaluate(() => window.cspEval === true), mode === 'report');
      assert.equal(await page.evaluate(() => window.cspEvalBlocked === true), mode === 'enforce');
      assert.ok(violations.some(v => v.directive === 'script-src-elem'));
      assert.ok(violations.some(v => v.directive === 'script-src-attr'));
      assert.equal(await page.evaluate(() => window.cspInjected === true), mode === 'report');
      assert.equal(await page.evaluate(() => window.cspHandler === true), mode === 'report');
    }
    await context.close();
  }
} finally { await browser.close(); }
