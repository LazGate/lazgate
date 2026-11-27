package store

import (
	"sort"

	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"laz/internal/server/storage/postgresuuid"
)

func (s *SQLStore) sqlArgs(args ...any) []any {
	for i, arg := range args {
		if id, ok := arg.(util.UUID); ok {
			if s.dialect == persistence.DialectPostgres {
				args[i] = postgresuuid.Value(id)
			} else {
				args[i], _ = id.Value()
			}
		}
	}
	return args
}

func sortUUIDs(ids []util.UUID) {
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
}
