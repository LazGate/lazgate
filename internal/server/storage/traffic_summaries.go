package store

import (
	"sort"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) NodeUsageSummary(instance util.UUID, from int64, to int64, section string) (model.NodeUsageSummary, error) {
	result := model.NodeUsageSummary{}
	rows, err := s.readTrafficView(from, to, 0, util.UUID{}, instance, trafficView{time: section == "traffic", user: section == "usage", connections: section == "usage"})
	if err != nil {
		return result, err
	}
	users := map[util.UUID]*model.NodeUserUsage{}
	ids := map[util.UUID]map[util.UUID]bool{}
	hours := map[int64]*model.UsageRecord{}
	connectionNames := map[util.UUID]string{}
	userNames := map[util.UUID]string{}
	if section == "usage" {
		metadata, e := s.query(`select c.id,c.name,c.user_id,coalesce(nullif(u.display_name,''),u.username) from connections c join users u on u.id=c.user_id join node_instances i on i.node_id=c.node_id where i.id=?`, instance)
		if e != nil {
			return result, e
		}
		for metadata.Next() {
			var id, user util.UUID
			var name, label string
			if e = metadata.Scan(&id, &name, &user, &label); e != nil {
				metadata.Close()
				return result, e
			}
			connectionNames[id] = name
			userNames[user] = label
		}
		e = metadata.Err()
		metadata.Close()
		if e != nil {
			return result, e
		}
	}
	for _, r := range rows {
		result.RXBytes += r.RX
		result.TXBytes += r.TX
		if section == "traffic" {
			h := hours[r.Start]
			if h == nil {
				h = &model.UsageRecord{FromMS: r.Start}
				hours[r.Start] = h
			}
			h.RXBytes += r.RX
			h.TXBytes += r.TX
		}
		if section == "usage" {
			u := users[r.User]
			if u == nil {
				u = &model.NodeUserUsage{UserID: r.User, UserName: userNames[r.User]}
				users[r.User] = u
				ids[r.User] = map[util.UUID]bool{}
			}
			u.RXBytes += r.RX
			u.TXBytes += r.TX
			for _, id := range r.Connections {
				ids[r.User][id] = true
			}
		}
	}
	for _, u := range users {
		for id := range ids[u.UserID] {
			u.Connections = append(u.Connections, model.NodeConnectionUsage{ConnectionID: id, ConnectionName: connectionNames[id], UserName: u.UserName})
		}
		sort.Slice(u.Connections, func(i int, j int) bool {
			return u.Connections[i].ConnectionID.String() < u.Connections[j].ConnectionID.String()
		})
		result.Users = append(result.Users, *u)
	}
	sort.Slice(result.Users, func(i int, j int) bool {
		a, b := result.Users[i], result.Users[j]
		if a.TXBytes+a.RXBytes == b.TXBytes+b.RXBytes {
			return a.UserID.String() < b.UserID.String()
		}
		return a.TXBytes+a.RXBytes > b.TXBytes+b.RXBytes
	})
	for _, h := range hours {
		result.Hourly = append(result.Hourly, *h)
	}
	sort.Slice(result.Hourly, func(i int, j int) bool { return result.Hourly[i].FromMS < result.Hourly[j].FromMS })
	return result, nil
}

func (s *SQLStore) UserTelemetry(user util.UUID, from int64, to int64, hourly bool) (model.UserTelemetry, error) {
	result := model.UserTelemetry{}
	rows, err := s.readTrafficView(from, to, 0, user, util.UUID{}, trafficView{time: hourly})
	if err != nil {
		return result, err
	}
	hours := map[int64]*model.UsageRecord{}
	for _, r := range rows {
		result.TXBytes += r.TX
		result.RXBytes += r.RX
		if hourly {
			h := hours[r.Start]
			if h == nil {
				h = &model.UsageRecord{FromMS: r.Start}
				hours[r.Start] = h
			}
			h.TXBytes += r.TX
			h.RXBytes += r.RX
		}
	}
	for _, h := range hours {
		result.Hourly = append(result.Hourly, *h)
	}
	sort.Slice(result.Hourly, func(i int, j int) bool { return result.Hourly[i].FromMS < result.Hourly[j].FromMS })
	if !hourly {
		err = s.queryRow("select coalesce(max(last_seen_ms),0) from user_activity where user_id=?", user).Scan(&result.LastSeenMS)
	}
	return result, err
}

func (s *SQLStore) UserTrafficTotals(from int64, to int64) (map[util.UUID]model.UserTrafficTotals, error) {
	return s.userTrafficTotals(from, to, nil)
}
func (s *SQLStore) userTrafficTotals(from, to int64, ids []util.UUID) (map[util.UUID]model.UserTrafficTotals, error) {
	result := map[util.UUID]model.UserTrafficTotals{}
	if ids != nil && len(ids) == 0 {
		return result, nil
	}
	rows, err := s.readTrafficView(from, to, 0, util.UUID{}, util.UUID{}, trafficView{user: true, users: ids})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		v := result[r.User]
		v.TodayBytes += r.TX + r.RX
		result[r.User] = v
	}
	query := `select c.user_id,sum(t.tx_bytes+t.rx_bytes) from connection_usage_totals t join connections c on c.id=t.connection_id`
	var args []any
	if ids != nil {
		query += ` where c.user_id in (` + sqlPlaceholders(len(ids)) + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	query += ` group by c.user_id`
	totals, err := s.query(query, args...)
	if err != nil {
		return nil, err
	}
	defer totals.Close()
	for totals.Next() {
		var user util.UUID
		var count int64
		if err = totals.Scan(&user, &count); err != nil {
			return nil, err
		}
		v := result[user]
		v.AllTimeBytes = count
		result[user] = v
	}
	return result, totals.Err()
}
