package store

import (
	"context"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// NodePublicAddresses reads public endpoint metadata without loading protocol secrets.
// A zero node ID selects all nodes.
func (s *SQLStore) NodePublicAddresses(ctx context.Context, id util.UUID) (map[util.UUID]model.NodePublicAddress, error) {
	query := `with endpoints as (
		select n.id, coalesce(h.endpoint_host, a.endpoint_host, m.endpoint_host) as host
		from nodes n
		left join hysteria2_node_configs h on h.node_id = n.id and n.type in (?,?)
		left join amneziawg_node_configs a on a.node_id = n.id and n.type = ?
		left join masque_node_configs m on m.node_id = n.id and n.type = ?`
	args := []any{model.NodeTypeNativeHy2, model.NodeTypeNativeShoes, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque}
	if !id.IsZero() {
		query += ` where n.id = ?`
		args = append(args, id)
	}
	query += `)
		select e.id, e.host, coalesce(d.ipv4, ''), coalesce(d.ipv6, '')
		from endpoints e
		left join ddns_hosts d on d.name = e.host and d.node_id = e.id and d.ready = true
		where e.host <> ''`
	rows, err := s.db.QueryContext(ctx, s.rebind(query), s.sqlArgs(args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	addresses := make(map[util.UUID]model.NodePublicAddress)
	for rows.Next() {
		var nodeID util.UUID
		var address model.NodePublicAddress
		if err := rows.Scan(&nodeID, &address.EndpointHost, &address.IPv4, &address.IPv6); err != nil {
			return nil, err
		}
		addresses[nodeID] = address
	}
	return addresses, rows.Err()
}

func (s *SecureStore) NodePublicAddresses(ctx context.Context, id util.UUID) (map[util.UUID]model.NodePublicAddress, error) {
	return s.inner.NodePublicAddresses(ctx, id)
}
