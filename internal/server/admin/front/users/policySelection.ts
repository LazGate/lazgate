export interface PolicyChoice { id: string; name: string; allowed_node_ids: string[] | null; connection_limit: number }
export const noPolicy = '__none__';
export function normalizePolicySelection(next: string[], previous: string[]) {
  if (!next.length || (next.includes(noPolicy) && !previous.includes(noPolicy))) return [noPolicy];
  return next.filter(id => id !== noPolicy);
}
export function effectivePolicies(choices: PolicyChoice[], ids: string[]) {
  const selected = choices.filter(p => ids.includes(p.id));
  return {
    nodes: new Set(selected.flatMap(p => p.allowed_node_ids || [])),
    limit: selected.some(p => p.connection_limit === -1) ? -1 : Math.max(0, ...selected.map(p => p.connection_limit)),
  };
}
