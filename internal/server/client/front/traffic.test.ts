import { expect, it } from 'vitest';
import { trafficSeries, type TrafficPeriod } from './traffic';

it('counts each report once across group and protocol views, filling empty intervals', () => {
  const period: TrafficPeriod = {
    from_ms: 12345, to_ms: 12345+86400000, width_ms:3600000, cutoff_ms:0, detail_cutoff_ms:0,
    points:[
      { group_id:'1', name:'Phone', protocol:'hysteria2', bucket:0, rx_bytes:3, tx_bytes:7 },
      { group_id:'1', name:'Phone', protocol:'amneziawg', bucket:1, rx_bytes:2, tx_bytes:6 },
      { group_id:'2', name:'Laptop', protocol:'amneziawg', bucket:1, rx_bytes:1, tx_bytes:2 },
    ],
  };
  const overall = trafficSeries(period,'traffic').total;
  expect(overall).toMatchObject({rx:6,tx:15,total:21});
  expect(overall.buckets).toHaveLength(24);
  expect(overall.buckets[23]).toMatchObject({total_bytes:0,bucket_start_ms:12345+23*3600000});
  expect(trafficSeries(period,'connections').groups.map(g=>[g.name,g.total])).toEqual([['Phone',18],['Laptop',3]]);
  expect(trafficSeries(period,'protocols').groups.map(g=>[g.name,g.total])).toEqual([['AmneziaWG',11],['Hysteria2',10]]);
});
