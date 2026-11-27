package admin

import "time"

func NewForTest(st DashboardStore, now func() time.Time) *Dashboard {
	return &Dashboard{store: st, now: now}
}
