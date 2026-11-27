package store

import (
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/calendar"
	"strings"
	"time"

	"laz/internal/common/persistence"
)

// One UNION SELECT gives both SQL backends one consistent snapshot.
func (s *SQLStore) readTraffic(from int64, to int64, level int, user util.UUID, instance util.UUID) ([]trafficRollup, error) {
	return s.readTrafficView(from, to, level, user, instance, trafficView{time: true, user: true, instance: true, connections: true})
}

type trafficView struct {
	time, user, instance, connections bool
	splitTransit                      bool
	users                             []util.UUID
	top                               int
}

func (s *SQLStore) readTrafficView(from int64, to int64, level int, user util.UUID, instance util.UUID, view trafficView) ([]trafficRollup, error) {
	if from < 0 || to <= from || level < 0 || level > 2 {
		return nil, errors.New("invalid traffic range")
	}
	start, _ := calendar.CalendarBucket(time.UnixMilli(from), trafficLevels[level], s.trafficLocation())
	var values []string
	var args []any
	for cursor := start; view.time && cursor.UnixMilli() < to; {
		_, end := calendar.CalendarBucket(cursor, trafficLevels[level], s.trafficLocation())
		values = append(values, "(cast(? as bigint),cast(? as bigint))")
		args = append(args, cursor.UnixMilli(), end.UnixMilli())
		cursor = end
		if len(values) > 1500 {
			return nil, errors.New("traffic range exceeds 1500 buckets")
		}
	}
	var sources []string
	connectionColumn := ""
	if view.connections {
		connectionColumn = ",connections_json"
	}
	for i := level; i >= 0; i-- {
		q := "select user_id,node_instance_id,bucket_start_ms as at_ms,rx_bytes,tx_bytes" + connectionColumn + " from " + trafficTables[i]
		if i < level {
			q += " where aggregated=false"
		}
		sources = append(sources, q)
	}
	jsonSingle := "json_array(lower(substr(hex(r.connection_id),1,8)||'-'||substr(hex(r.connection_id),9,4)||'-'||substr(hex(r.connection_id),13,4)||'-'||substr(hex(r.connection_id),17,4)||'-'||substr(hex(r.connection_id),21,12)))"
	jsonMany := "json_group_array(distinct v.connections_json)"
	if s.dialect == persistence.DialectPostgres {
		jsonSingle = "cast(json_build_array(r.connection_id) as text)"
		jsonMany = "cast(json_agg(distinct v.connections_json) as text)"
	}
	connectionColumn = ""
	if view.connections {
		connectionColumn = "," + jsonSingle + " as connections_json"
	}
	sources = append(sources, "select c.user_id,r.node_instance_id,r.from_ms as at_ms,r.rx_bytes,r.tx_bytes"+connectionColumn+" from usage_records r join connections c on c.id=r.connection_id where r.aggregated=false")
	startColumn, endColumn, userColumn, instanceColumn := "0", "0", "NULL", "NULL"
	var groups []string
	if view.time {
		startColumn, endColumn = "b.start_ms", "b.end_ms"
		groups = append(groups, startColumn, endColumn)
	}
	if view.user {
		userColumn = "v.user_id"
		groups = append(groups, userColumn)
	}
	if view.instance {
		instanceColumn = "v.node_instance_id"
		groups = append(groups, instanceColumn)
	}
	if !view.connections {
		jsonMany = "'[]'"
	}
	transitColumn := "0"
	if view.splitTransit {
		transitColumn = `coalesce(u."system_user",0)`
		groups = append(groups, transitColumn)
	}
	cte := "with "
	if view.time {
		cte += "buckets(start_ms,end_ms) as (values " + strings.Join(values, ",") + "), "
	}
	q := cte + "samples as (" + strings.Join(sources, " union all ") + ") select " + startColumn + "," + endColumn + "," + userColumn + "," + instanceColumn + ",coalesce(sum(v.rx_bytes),0),coalesce(sum(v.tx_bytes),0)," + jsonMany + "," + transitColumn + " from samples v"
	if view.splitTransit {
		q += " left join users u on u.id=v.user_id"
	}
	if view.time {
		q += " join buckets b on v.at_ms>=b.start_ms and v.at_ms<b.end_ms"
	}
	q += " where v.at_ms>=? and v.at_ms<?"
	args = append(args, from, to)
	if !user.IsZero() {
		q += " and v.user_id=?"
		args = append(args, user)
	}
	if !instance.IsZero() {
		q += " and v.node_instance_id=?"
		args = append(args, instance)
	}
	if view.users != nil {
		if len(view.users) == 0 {
			q += " and 1=0"
		} else {
			q += " and v.user_id in (" + sqlPlaceholders(len(view.users)) + ")"
			for _, id := range view.users {
				args = append(args, id)
			}
		}
	}
	if view.top > 0 {
		q += ` and exists(select 1 from users u where u.id=v.user_id and u."system_user"=0)`
	}
	if len(groups) > 0 {
		q += " group by " + strings.Join(groups, ",")
		q += " order by "
		if view.top > 0 {
			q += "sum(v.rx_bytes+v.tx_bytes) desc,"
		}
		q += strings.Join(groups, ",")
	}
	if view.top > 0 {
		q += " limit ?"
		args = append(args, view.top)
	}
	rows, err := s.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []trafficRollup
	for rows.Next() {
		var r trafficRollup
		var raw string
		if err = rows.Scan(&r.Start, &r.End, &r.User, &r.Instance, &r.RX, &r.TX, &raw, &r.Transit); err != nil {
			return nil, err
		}
		var sets []string
		if err = json.Unmarshal([]byte(raw), &sets); err != nil {
			return nil, err
		}
		for _, set := range sets {
			var ids []util.UUID
			if err = json.Unmarshal([]byte(set), &ids); err != nil {
				return nil, err
			}
			r.Connections = mergeConnections(r.Connections, ids)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
