export interface AppLink { name: string; url: string }

// Official download pages and store listings. Store availability may vary by region.
const links: Record<string, readonly AppLink[]> = {
  happ: [
    { name: 'Website', url: 'https://happ.su/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/happ-proxy-utility/id6504287215' },
    { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=com.happproxy' },
    { name: 'Windows', url: 'https://github.com/Happ-proxy/happ-desktop/releases' },
    { name: 'Download', url: 'https://github.com/Happ-proxy/happ-android/releases' },
  ],
  amnezia: [
    { name: 'Website', url: 'https://amnezia.org/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/amneziavpn/id1600529900' },
    { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=org.amnezia.vpn' },
    { name: 'Windows', url: 'https://github.com/amnezia-vpn/amnezia-client/releases' },
    { name: 'Download', url: 'https://amnezia.org/downloads' },
  ],
  hiddify: [
    { name: 'Website', url: 'https://hiddify.com/app/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/hiddify-proxy-vpn/id6596777532' },
    { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=app.hiddify.com' },
    { name: 'Windows', url: 'https://app.hiddify.com/windows' },
    { name: 'Download', url: 'https://github.com/hiddify/hiddify-app/releases' },
  ],
  'sing-box': [
    { name: 'Website', url: 'https://sing-box.sagernet.org/clients/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/sing-box-mt/id6785326793' },
    { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=io.nekohasekai.sfa' },
    { name: 'Windows', url: 'https://sing-box.sagernet.org/clients/desktop/' },
    { name: 'Download', url: 'https://github.com/SagerNet/sing-box/releases' },
  ],
  'clash-mi': [
    { name: 'Website', url: 'https://clashmi.app/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/clash-mi/id6744321968' },
    { name: 'Windows', url: 'https://clashmi.app/download#windows' },
    { name: 'Download', url: 'https://clashmi.app/download' },
  ],
  karing: [
    { name: 'Website', url: 'https://karing.app/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/karing/id6472431552' },
    { name: 'Windows', url: 'https://dot.karing.app/client.html?tag=windows-installer-stable' },
    { name: 'Download', url: 'https://karing.app/download' },
  ],
  v2box: [
    { name: 'Website', url: 'https://v2box.app/' },
    { name: 'App Store', url: 'https://apps.apple.com/us/app/v2box-v2ray-client/id6446814690' },
    { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=dev.hexasoftware.v2box' },
  ],
  hysteria: [
    { name: 'Website', url: 'https://v2.hysteria.network/' },
    { name: 'Windows', url: 'https://v2.hysteria.network/docs/getting-started/Installation/#executable-files' },
    { name: 'Download', url: 'https://v2.hysteria.network/docs/getting-started/Installation/' },
  ],
  'apple-relay': [
    { name: 'Website', url: 'https://support.apple.com/guide/deployment/use-network-relays-dep91a6e427d/web' },
  ],
};

export function clientAppLinks(client: string): readonly AppLink[] { return links[client] || [] }
