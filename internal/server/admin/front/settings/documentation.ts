type DocumentationLink = { label: string; href: string };
const hysteria = 'https://v2.hysteria.network/docs/advanced/Full-Server-Config/';
const amnezia = 'https://docs.amnezia.org/documentation/amnezia-wg/';
const wireguard = 'https://www.wireguard.com/quickstart/';

const hysteriaDocs: Partial<Record<string, DocumentationLink[]>> = {
  main: [
    { label: "Hysteria2 port", href: hysteria + '#listen' },
    { label: "TLS and ACME", href: hysteria + '#tls' },
    { label: "Address blocking (ACL: CIDR and GeoIP)", href: 'https://v2.hysteria.network/docs/advanced/ACL/#address-types' },
  ],
  obfs: [{ label: "Obfuscation", href: hysteria + '#obfuscation' }],
  masquerade: [{ label: "Masquerade", href: hysteria + '#masquerade' }],
  speed: [{ label: "Congestion control algorithms", href: hysteria + '#congestion' }, { label: "Brutal limits", href: hysteria + '#bandwidth' }],
  quic: [{ label: "QUIC parameters", href: hysteria + '#quic-parameters' }],
  dns: [{ label: "DNS settings", href: hysteria + '#resolver' }],
  udp: [{ label: 'UDP', href: hysteria + '#udp' }, { label: "Domain detection", href: hysteria + '#protocol-sniffing' }],
  routing: [{ label: "ACL rules", href: 'https://v2.hysteria.network/docs/advanced/ACL/' }, { label: "Outbound connections", href: hysteria + '#outbounds' }],
};
const amneziaDocs: Partial<Record<string, DocumentationLink[]>> = {
  main: [
    { label: "Public address and UDP port (Endpoint, ListenPort)", href: 'https://git.zx2c4.com/wireguard-tools/about/src/man/wg.8' },
    { label: "Client DNS (DNS)", href: 'https://git.zx2c4.com/wireguard-tools/about/src/man/wg-quick.8' },
  ],
  protocol: [
    { label: "AmneziaWG parameters", href: amnezia + '#configuration-parameters' },
    { label: "I1–I5 signature format", href: 'https://github.com/amnezia-vpn/amneziawg-go/blob/master/README.md#custom-signature-packets' },
  ],
  advanced: [{ label: "AmneziaWG parameters", href: amnezia + '#configuration-parameters' }],
  network: [
    { label: "Address, prefix and MTU (Address, MTU)", href: 'https://git.zx2c4.com/wireguard-tools/about/src/man/wg-quick.8' },
    { label: "Keepalive packets", href: wireguard + '#nat-and-firewall-traversal-persistence' },
  ],
  routes: [{ label: "Client routes (AllowedIPs)", href: 'https://github.com/bivlked/amneziawg-installer/blob/main/ADVANCED.en.md#allowedips' }],
};

export function sectionDocumentation(awg: boolean, section: string) {
  return (awg ? amneziaDocs : hysteriaDocs)[section] ?? [];
}
