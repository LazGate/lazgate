package admin

import (
	"sort"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type DowntimeInterval struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
	Ongoing bool  `json:"ongoing"`
}

type DowntimeWindow struct {
	FromMS    int64              `json:"from_ms"`
	ToMS      int64              `json:"to_ms"`
	Observed  bool               `json:"observed"`
	Intervals []DowntimeInterval `json:"intervals"`
	States    []StateInterval    `json:"states"`
}

type StateInterval struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	State   string `json:"state"`
}

func NodeDowntimeWindow(fromMS, toMS int64, intervals []model.NodeStatusInterval, runtime model.NodeRuntime, installationID util.UUID, now time.Time) DowntimeWindow {
	intervals = append([]model.NodeStatusInterval(nil), intervals...)
	for i := range intervals {
		if intervals[i].VPNObserved && intervals[i].EndedAtMS == 0 {
			intervals[i].EndedAtMS = min(now.UnixMilli(), runtime.LastHeartbeatAt.Add(runtime.HeartbeatFreshness()).UnixMilli())
		}
	}
	window := DowntimeWindow{FromMS: fromMS, ToMS: toMS, Intervals: []DowntimeInterval{}}
	for _, interval := range intervals {
		end := interval.EndedAtMS
		if end == 0 && !installationID.IsZero() && interval.AgentInstallationID == installationID {
			end = now.UnixMilli()
		}
		if interval.StartedAtMS < toMS && end > fromMS {
			window.Observed = true
			break
		}
	}
	for _, item := range DowntimeTimeline(intervals, runtime, installationID, now) {
		if item.StartMS < toMS && item.EndMS > fromMS {
			window.Intervals = append(window.Intervals, item)
			window.Observed = true
		}
	}
	window.States = stateTimeline(fromMS, toMS, intervals, window.Intervals, installationID, now.UnixMilli())
	return window
}

func stateTimeline(from, to int64, intervals []model.NodeStatusInterval, downtime []DowntimeInterval, installationID util.UUID, now int64) []StateInterval {
	sources := []StateInterval{}
	points := []int64{from, to}
	add := func(start, end int64, state string) {
		start, end = max(start, from), min(end, to, now)
		if end <= start {
			return
		}
		sources = append(sources, StateInterval{start, end, state})
		points = append(points, start, end)
	}
	for _, interval := range intervals {
		if interval.Status != "online" {
			continue
		}
		end := interval.EndedAtMS
		if end == 0 && !installationID.IsZero() && interval.AgentInstallationID == installationID {
			end = now
		}
		add(interval.StartedAtMS, end, "online")
	}
	for _, interval := range downtime {
		add(interval.StartMS, interval.EndMS, "offline")
	}
	if now > from && now < to {
		points = append(points, now)
	}
	sort.Slice(points, func(i, j int) bool { return points[i] < points[j] })
	result := []StateInterval{}
	for i := 1; i < len(points); i++ {
		start, end := points[i-1], points[i]
		if start >= end {
			continue
		}
		state := "unknown"
		if start >= now {
			state = "future"
		} else {
			for _, source := range sources {
				if source.StartMS <= start && source.EndMS >= end {
					state = source.State
					if state == "offline" {
						break
					}
				}
			}
		}
		if len(result) > 0 && result[len(result)-1].State == state {
			result[len(result)-1].EndMS = end
		} else {
			result = append(result, StateInterval{start, end, state})
		}
	}
	return result
}

func DowntimeTimeline(intervals []model.NodeStatusInterval, runtime model.NodeRuntime, installationID util.UUID, now time.Time) []DowntimeInterval {
	items := make([]DowntimeInterval, 0, len(intervals)+1)
	nowMS := now.UnixMilli()
	vpnObserved := false
	for _, interval := range intervals {
		vpnObserved = vpnObserved || interval.VPNObserved
		if interval.Status == "online" || interval.Status == "unknown" {
			continue
		}
		end := interval.EndedAtMS
		ongoing := end == 0
		if ongoing {
			if installationID.IsZero() || interval.AgentInstallationID != installationID {
				continue
			}
			end = nowMS
		}
		if end > interval.StartedAtMS {
			items = append(items, DowntimeInterval{StartMS: interval.StartedAtMS, EndMS: end, Ongoing: ongoing})
		}
	}
	if !vpnObserved && !installationID.IsZero() && !runtime.LastHeartbeatAt.IsZero() {
		start := runtime.LastHeartbeatAt.Add(runtime.HeartbeatFreshness()).UnixMilli()
		if start < nowMS {
			items = append(items, DowntimeInterval{StartMS: start, EndMS: nowMS, Ongoing: true})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].StartMS < items[j].StartMS })
	merged := items[:0]
	for _, item := range items {
		if len(merged) > 0 && merged[len(merged)-1].EndMS >= item.StartMS {
			last := &merged[len(merged)-1]
			last.EndMS = max(last.EndMS, item.EndMS)
			last.Ongoing = last.Ongoing || item.Ongoing
		} else {
			merged = append(merged, item)
		}
	}
	return merged
}
