import type { TrafficBucket } from '@shared/traffic';
import { protocolName } from './groupSelection';

export interface TrafficPeriod {
  partial?: boolean; from_ms: number; to_ms: number; width_ms: number; cutoff_ms: number; detail_cutoff_ms: number;
  points: {group_id: string; name: string; protocol: string; bucket: number; rx_bytes: number; tx_bytes: number}[];
}
export function trafficSeries(period: TrafficPeriod, view: 'traffic' | 'connections' | 'protocols') {
  function series(node_id: string, name: string) {
    const buckets: TrafficBucket[] = Array.from({length: Math.ceil((period.to_ms-period.from_ms)/period.width_ms)}, (_,i)=>({
      bucket_start_ms: period.from_ms+i*period.width_ms, bucket_label: '', rx_bytes: 0, tx_bytes: 0, total_bytes: 0,
    }));
    return {node_id, name, buckets, rx:0, tx:0, total:0};
  }
  const total = series('total','');
  const groups = new Map<string,typeof total>();
  for (const point of period.points) {
    const id = view==='protocols' ? point.protocol : point.group_id;
    if (view!=='traffic' && !groups.has(id)) groups.set(id,series(id,view==='protocols' ? protocolName(id) : point.name));
    for (const row of [total,groups.get(id)]) {
      if (!row) continue;
      const bucket=row.buckets[point.bucket]!;
      bucket.rx_bytes+=point.rx_bytes;
      bucket.tx_bytes+=point.tx_bytes;
      bucket.total_bytes+=point.rx_bytes+point.tx_bytes;
      row.rx+=point.rx_bytes;
      row.tx+=point.tx_bytes;
      row.total=row.rx+row.tx;
    }
  }
  return {total,groups:[...groups.values()].sort((a,b)=>b.total-a.total)};
}
