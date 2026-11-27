package admin

import "laz/internal/common/util"

func testID(name string) util.UUID {
	names := []string{"old", "current", "instance", "node", "one", "two", "deleted", "i-one", "i-two", "c-one", "c-two", "same-user", "agent-one", "agent-two", "stale", "inactive-vpn", "agent", "a", "b", "a1", "a2", "a3", "b1"}
	for i, value := range names {
		if value == name {
			id := util.MustParse("10000000-0000-4000-8000-000000000001")
			id[15] = byte(i + 1)
			return id
		}
	}
	panic("unknown test UUID fixture: " + name)
}
