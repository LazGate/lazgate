package model

import (
	"laz/internal/common/util"
)

type UsageRecord struct {
	UserID            util.UUID
	ActiveConnections []util.UUID
	RequestID         util.UUID
	ConnectionID      util.UUID
	NodeInstanceID    util.UUID
	FromMS            int64
	ToMS              int64
	TXBytes           int64
	RXBytes           int64
}

type DashboardUsage struct {
	UsageRecord
	Transit bool
}

type ConnectionUsageTotal struct {
	ConnectionID util.UUID
	TXBytes      int64
	RXBytes      int64
	UpdatedAtMS  int64
}

type NodeConnectionUsage struct {
	ConnectionID   util.UUID
	UserName       string
	ConnectionName string
	TXBytes        int64
	RXBytes        int64
}

type NodeUsageSummary struct {
	TXBytes int64
	RXBytes int64
	Hourly  []UsageRecord
	Users   []NodeUserUsage
}

type UserTelemetry struct {
	LastSeenMS int64
	TXBytes    int64
	RXBytes    int64
	Hourly     []UsageRecord
}

type UserTrafficTotals struct {
	TodayBytes   int64
	AllTimeBytes int64
}

type NodeUserUsage struct {
	UserID      util.UUID
	UserName    string
	Connections []NodeConnectionUsage
	TXBytes     int64
	RXBytes     int64
}

func (r UsageRecord) TotalBytes() int64 { return r.TXBytes + r.RXBytes }
