import { describe, expect, it } from 'vitest';
import { clientAppLinks } from './appLinks';

describe('application links', () => {
  it.each(['happ', 'amnezia', 'hiddify', 'sing-box', 'clash-mi', 'karing', 'v2box', 'hysteria', 'apple-relay'])('has official HTTPS links for %s', client => {
    const links = clientAppLinks(client);
    expect(links[0]?.name).toBe('Website');
    expect(new Set(links.map(link => link.name)).size).toBe(links.length);
    for (const link of links) expect(new URL(link.url).protocol).toBe('https:');
  });
  it.each(['happ', 'amnezia', 'hiddify', 'sing-box', 'v2box'])('keeps store links regardless of the browser region: %s', client => {
    const links = clientAppLinks(client);
    expect(new URL(links.find(link => link.name === 'App Store')!.url).hostname).toBe('apps.apple.com');
    expect(new URL(links.find(link => link.name === 'Google Play')!.url).hostname).toBe('play.google.com');
  });
  it('does not invent downloads for built-in or unspecified clients', () => {
    expect(clientAppLinks('apple-relay').map(link => link.name)).toEqual(['Website']);
    expect(clientAppLinks('masque-json')).toEqual([]);
    expect(clientAppLinks('unknown')).toEqual([]);
  });
});
