package store

import (
	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"strings"
)

func (s *SQLStore) UserListPage(status model.UserStatus, search string, limit, offset int) ([]model.UserListEntry, int, error) {
	where := "status<>?"
	args := []any{model.UserStatusDeleted}
	if status != "" {
		where = "status=?"
		args = []any{status}
	}
	if search != "" {
		lower := "lower"
		if s.dialect == persistence.DialectSQLite {
			lower = "laz_lower"
		}
		where += ` and ` + lower + `(coalesce(nullif(display_name,''),username)) like ? escape '!'`
		search = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(search))
		args = append(args, "%"+search+"%")
	}
	limit = max(1, min(limit, 200))
	offset = max(0, offset)
	query := `select id,coalesce(nullif(display_name,''),username),"system_user",status,created_at,count(*) over() from users where ` + where + ` order by username,id limit ? offset ?`
	rows, err := s.query(query, append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	out := []model.UserListEntry{}
	total := 0
	for rows.Next() {
		var v model.UserListEntry
		var created string
		if err := rows.Scan(&v.ID, &v.Name, &v.System, &v.Access, &created, &total); err != nil {
			rows.Close()
			return nil, 0, err
		}
		v.CreatedAt = parseTS(created)
		v.ConnectionNames = []string{}
		out = append(out, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		if offset > 0 {
			err = s.queryRow(`select count(*) from users where `+where, args...).Scan(&total)
		}
		return out, total, err
	}
	ids := make([]any, len(out))
	positions := map[util.UUID]int{}
	for i, v := range out {
		ids[i] = v.ID
		positions[v.ID] = i
	}
	filter := `user_id in (` + sqlPlaceholders(len(ids)) + `)`
	if status != model.UserStatusDeleted {
		filter += ` and (desired_status<>'deleted' or desired_version_ms>applied_version_ms or desired_status<>applied_status)`
	}
	rows, err = s.query(`select user_id,name,n from (select user_id,name,count(*) over(partition by user_id) as n,row_number() over(partition by user_id order by created_at,id) as rn from connections where `+filter+`) ranked where rn<=3 order by user_id,rn`, ids...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id util.UUID
		var name string
		var n int
		if err := rows.Scan(&id, &name, &n); err != nil {
			return nil, 0, err
		}
		i := positions[id]
		out[i].ConnectionCount = n
		out[i].ConnectionNames = append(out[i].ConnectionNames, name)
	}
	return out, total, rows.Err()
}
func (s *SecureStore) UserListPage(status model.UserStatus, search string, limit, offset int) ([]model.UserListEntry, int, error) {
	return s.inner.UserListPage(status, search, limit, offset)
}

func (s *SQLStore) UserTrafficTotalsFor(from, to int64, ids []util.UUID) (map[util.UUID]model.UserTrafficTotals, error) {
	return s.userTrafficTotals(from, to, ids)
}
func (s *SecureStore) UserTrafficTotalsFor(from, to int64, ids []util.UUID) (map[util.UUID]model.UserTrafficTotals, error) {
	return s.inner.UserTrafficTotalsFor(from, to, ids)
}
