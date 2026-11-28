import type { ClientConnection, ClientRepresentation, ClientSummary } from './model';

export const combinedProtocol = 'hysteria2+amneziawg';
export const protocolName = (value: string) => ({ hysteria2: 'Hysteria2', amneziawg: 'AmneziaWG', masque: 'MASQUE', [combinedProtocol]: 'Hysteria2+AmneziaWG' }[value] || value);
export function connectionGroups(summary?: ClientSummary) {
  return summary?.connection_groups ?? (summary?.connections || []).map(item => ({ id: item.connection.id, name: item.connection.name, connection_ids: [item.connection.id] }));
}
export function groupProtocols(items: ClientConnection[]) {
  const protocols = [...new Set(items.map(item => item.connection.protocol))];
  if (protocols.includes('hysteria2') && protocols.includes('amneziawg')) protocols.push(combinedProtocol);
  return protocols;
}
export function matchesProtocol(item: ClientConnection, protocol: string) {
  return item.connection.protocol === protocol || protocol === combinedProtocol && ['hysteria2', 'amneziawg'].includes(item.connection.protocol);
}
const groupChoices = (items: ClientRepresentation[]) => items.flatMap(item => item.group ? [{ ...item.group, unavailable_reason: item.unavailable_reason || item.group.unavailable_reason }] : []);
export function combinedRepresentations(items: ClientConnection[], catalog: Record<string, ClientRepresentation[]> = {}) {
  if (!items.length) return [];
  let choices = groupChoices(catalog[items[0].connection.id] || []);
  for (const item of items.slice(1)) {
    const available = groupChoices(catalog[item.connection.id] || []);
    choices = choices.flatMap(choice => {
      const candidate = available.find(value => value.id === choice.id);
      return candidate ? [{ ...choice, unavailable_reason: choice.unavailable_reason || candidate.unavailable_reason }] : [];
    });
  }
  return choices;
}
