package store

import (
	"context"
	"errors"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Read both sides of the retention handoff in one snapshot. Raw reports are
// counted by from_ms, just like dashboard traffic, including deleted connections.
func (s *SQLStore) ClientTraffic(ctx context.Context, user util.UUID, from, to, width int64) ([]model.ClientTrafficPoint, error) {
	if user.IsZero() || from < 0 || to <= from || to-from > int64(30*24*time.Hour/time.Millisecond) || width < 60000 {
		return nil, errors.New("invalid client traffic range")
	}
	const query = `with owned as (
 select c.id,g.id as group_id,g.name,c.protocol from connections c
 join connection_group_members m on m.connection_id=c.id
 join connection_groups g on g.id=m.group_id and g.user_id=c.user_id
 where c.user_id=?
 ), samples as (
 select o.group_id,o.name,o.protocol,r.from_ms as at_ms,r.rx_bytes,r.tx_bytes from owned o
 join usage_records r on r.connection_id=o.id where r.from_ms>=? and r.from_ms<?
 union all
 select o.group_id,o.name,o.protocol,a.start_ms,a.rx_bytes,a.tx_bytes from owned o
 join connection_traffic_archive a on a.connection_id=o.id where a.start_ms>=? and a.start_ms<?
 )
 select group_id,name,protocol,(at_ms-cast(? as bigint))/cast(? as bigint),sum(rx_bytes),sum(tx_bytes)
 from samples group by 1,2,3,4 order by 2,1,3,4`
	rows, err := s.db.QueryContext(ctx, s.rebind(query), s.sqlArgs(user, from, to, from, to, from, width)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := []model.ClientTrafficPoint{}
	for rows.Next() {
		var p model.ClientTrafficPoint
		if err := rows.Scan(&p.GroupID, &p.Name, &p.Protocol, &p.Bucket, &p.RX, &p.TX); err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	return points, rows.Err()
}
func (s *SecureStore) ClientTraffic(ctx context.Context, user util.UUID, from, to, width int64) ([]model.ClientTrafficPoint, error) {
	return s.inner.ClientTraffic(ctx, user, from, to, width)
}
