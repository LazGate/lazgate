package calendar

import (
	"testing"
	"time"
)

func TestCalendarDST(t *testing.T) {
	for _, tc := range []struct {
		zone       string
		month      time.Month
		day, hours int
	}{{"Europe/Berlin", 3, 29, 23}, {"Europe/Berlin", 10, 25, 25}, {"Asia/Kolkata", 3, 29, 24}} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, tc.month, tc.day, 12, 0, 0, 0, loc)
		start, end := CalendarBucket(at, "day", loc)
		if end.Sub(start) != time.Duration(tc.hours)*time.Hour {
			t.Fatal(start, end)
		}
		count := 0
		for cursor := start; cursor.Before(end); {
			a, b := CalendarBucket(cursor, "hour", loc)
			if !a.Equal(cursor) || !b.After(a) || b.After(end) {
				t.Fatal(a, b)
			}
			cursor = b
			count++
		}
		if count != tc.hours {
			t.Fatal(count)
		}
	}
}
