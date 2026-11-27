import { uiText } from '@shared/uiText';
import { computed, onUnmounted, ref, watch, type Ref } from 'vue';
import { parseIP } from './model';
import { formatRegion, regionOptions } from '@shared/region';

export function useCountry(ip: Ref<string>, locale: Ref<string>) {
  const codes = JSON.parse(document.getElementById('country-codes')?.textContent || '[]') as string[];
  const label = (code: string) => formatRegion(code, locale.value);
  const countries = computed(() => regionOptions(codes, locale.value));
  const choice = ref('auto'), detected = ref(''), loading = ref(false), attempted = ref(false);
  let timer: ReturnType<typeof setTimeout> | undefined, controller: AbortController | undefined;
  const cache = new Map<string, string>();
  async function lookup() {
    controller?.abort(); clearTimeout(timer);
    const address = parseIP(ip.value); detected.value = ''; attempted.value = false;
    if (choice.value !== 'auto' || !address) return;
    const host = address.toString();
    if (cache.has(host)) { detected.value = cache.get(host)!; attempted.value = true; return }
    if (address.range() !== 'unicast') { attempted.value = true; return }
    const current = new AbortController(); controller = current; loading.value = true;
    const timeout = setTimeout(() => current.abort(), 4000);
    try {
      const response = await fetch(`https://ipwho.is/${encodeURIComponent(host)}?fields=success,country_code`, { credentials: 'omit', referrerPolicy: 'no-referrer', signal: current.signal });
      if (!response.ok) throw Error('Geo lookup failed');
      const body = await response.json(), country = String(body.country_code || '').toUpperCase();
      if (body.success && codes.includes(country) && current === controller) { cache.set(host, country); detected.value = country }
    } catch { /* Informational only; installation does not depend on geo service. */ }
    finally { clearTimeout(timeout); if (current === controller) { loading.value = false; attempted.value = true } }
  }
  watch([ip, choice], () => { clearTimeout(timer); controller?.abort(); controller = undefined; loading.value = false; detected.value = ''; attempted.value = false; if (choice.value === 'auto') timer = setTimeout(lookup, 450) });
  onUnmounted(() => { clearTimeout(timer); controller?.abort() });
  const region = computed(() => choice.value === 'auto' ? detected.value : choice.value);
  const autoLabel = computed(() => loading.value ? uiText("Detecting country… (auto)") : detected.value ? `${label(detected.value)} (auto)` : attempted.value ? uiText("Not detected (auto)") : uiText("Automatic"));
  return { choice, countries, region, autoLabel, lookup };
}
