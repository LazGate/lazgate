package model

import "laz/internal/common/util"

type ClientTrafficPoint struct {
	GroupID  util.UUID `json:"group_id"`
	Name     string    `json:"name"`
	Protocol Protocol  `json:"protocol"`
	Bucket   int       `json:"bucket"`
	RX       int64     `json:"rx_bytes"`
	TX       int64     `json:"tx_bytes"`
}
