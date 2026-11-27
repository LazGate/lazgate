package web

import (
	"laz/internal/server/common/calendar"
	"time"
)

func (a *App) timezoneLocation() *time.Location {
	if a.store == nil {
		return time.UTC
	}
	loc, err := time.LoadLocation(a.store.TelemetryTimezone())
	if err != nil {
		return time.UTC
	}
	return loc
}
func (a *App) calendarDay(t time.Time) (time.Time, time.Time) {
	return calendar.CalendarBucket(t, "day", a.timezoneLocation())
}
