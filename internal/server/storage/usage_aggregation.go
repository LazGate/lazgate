package store

import (
	"errors"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) AggregateUsage(from int64, to int64, bucket string) ([]model.UsageRecord, error) {
	if bucket != "hour" && bucket != "day" && bucket != "month" {
		return nil, errors.New("invalid traffic bucket")
	}
	level := 0
	if bucket == "month" {
		level = 2
	} else if bucket == "day" {
		level = 1
	}
	rows, err := s.readTraffic(from, to, level, util.UUID{}, util.UUID{})
	if err != nil {
		return nil, err
	}
	out := make([]model.UsageRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.UsageRecord{UserID: r.User, NodeInstanceID: r.Instance, FromMS: r.Start, ToMS: r.End, RXBytes: r.RX, TXBytes: r.TX, ActiveConnections: r.Connections})
	}
	return out, nil
}
func (s *SecureStore) AggregateUsage(from int64, to int64, bucket string) ([]model.UsageRecord, error) {
	return s.inner.AggregateUsage(from, to, bucket)
}

func (s *SQLStore) DashboardTraffic(from, to int64, bucket, section string, limit int) ([]model.DashboardUsage, error) {
	level := 0
	switch bucket {
	case "hour":
	case "day":
		level = 1
	case "month":
		level = 2
	default:
		return nil, errors.New("invalid traffic bucket")
	}
	view := trafficView{}
	switch section {
	case "summary":
		view.splitTransit = true
	case "traffic":
		view.time = true
		view.splitTransit = true
	case "traffic-servers":
		view.time = true
		view.instance = true
	case "servers":
		view.instance = true
	case "top":
		view.user = true
		view.top = max(1, limit)
	default:
		view = trafficView{time: true, user: true, instance: true, splitTransit: true}
	}
	rows, err := s.readTrafficView(from, to, level, util.UUID{}, util.UUID{}, view)
	if err != nil {
		return nil, err
	}
	out := make([]model.DashboardUsage, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.DashboardUsage{UsageRecord: model.UsageRecord{UserID: r.User, NodeInstanceID: r.Instance, FromMS: r.Start, ToMS: r.End, RXBytes: r.RX, TXBytes: r.TX}, Transit: r.Transit})
	}
	return out, nil
}
func (s *SecureStore) DashboardTraffic(from, to int64, bucket, section string, limit int) ([]model.DashboardUsage, error) {
	return s.inner.DashboardTraffic(from, to, bucket, section, limit)
}
