package native

import (
	"context"
)

type TrafficRecord struct {
	NativeAuthID string `json:"native_auth_id"`
	TXBytes      int64  `json:"tx_bytes"`
	RXBytes      int64  `json:"rx_bytes"`
}

type OnlineRecord struct {
	NativeAuthID string `json:"native_auth_id"`
	Count        int    `json:"count"`
}

func (c *Client) Traffic(ctx context.Context) ([]TrafficRecord, error) {
	u := c.baseURL + "/traffic"
	var raw map[string]struct {
		TX int64 `json:"tx"`
		RX int64 `json:"rx"`
	}
	if err := c.get(ctx, u, &raw); err != nil {
		return nil, err
	}
	out := make([]TrafficRecord, 0, len(raw))
	for id, rec := range raw {
		out = append(out, TrafficRecord{NativeAuthID: id, TXBytes: rec.TX, RXBytes: rec.RX})
	}
	return out, nil
}

func (c *Client) Online(ctx context.Context) ([]OnlineRecord, error) {
	var raw map[string]int
	if err := c.get(ctx, c.baseURL+"/online", &raw); err != nil {
		return nil, err
	}
	out := make([]OnlineRecord, 0, len(raw))
	for id, count := range raw {
		out = append(out, OnlineRecord{NativeAuthID: id, Count: count})
	}
	return out, nil
}
