package calendar

import (
	"time"
	_ "time/tzdata"
)

// CalendarBucket uses local calendar boundaries but returns absolute instants.
func CalendarBucket(t time.Time, level string, loc *time.Location) (time.Time, time.Time) {
	t = t.In(loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	switch level {
	case "month":
		start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		return start, start.AddDate(0, 1, 0)
	case "day":
		return day, day.AddDate(0, 0, 1)
	default:
		// Walk absolute hours from local midnight, splitting at offset changes and
		// midnight. Repeated wall-clock hours retain distinct Unix timestamps.
		endDay := day.AddDate(0, 0, 1)
		for start := day; start.Before(endDay); {
			end := start.Add(time.Hour)
			_, zoneEnd := start.ZoneBounds()
			if !zoneEnd.IsZero() && zoneEnd.After(start) && zoneEnd.Before(end) {
				end = zoneEnd
			}
			if end.After(endDay) {
				end = endDay
			}
			if t.Before(end) {
				return start, end
			}
			start = end
		}
		return day, endDay
	}
}
