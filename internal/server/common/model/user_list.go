package model

import (
	"laz/internal/common/util"
	"time"
)

type UserListEntry struct {
	ID              util.UUID  `json:"id"`
	Name            string     `json:"name"`
	System          bool       `json:"system"`
	Access          UserStatus `json:"access"`
	CreatedAt       time.Time  `json:"created_at"`
	ConnectionNames []string   `json:"connection_names"`
	ConnectionCount int        `json:"connection_count"`
	TodayBytes      int64      `json:"traffic_today_bytes"`
	AllTimeBytes    int64      `json:"traffic_all_time_bytes"`
}
