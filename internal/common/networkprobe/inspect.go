package networkprobe

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
)

type Result struct {
	Inventory    json.RawMessage `json:"inventory"`
	OutgoingIPv6 bool            `json:"outgoing_ipv6"`
}

// Inspect accepts no remote commands or destinations. All probes are fixed.
func Inspect(ctx context.Context, checkIPv6 bool) (Result, error) {
	run := func(ctx context.Context, script string) (string, error) {
		raw, err := exec.CommandContext(ctx, "sh", "-c", script).Output()
		return string(raw), err
	}
	return InspectWith(ctx, run, checkIPv6)
}
func InspectWith(ctx context.Context, run func(context.Context, string) (string, error), checkIPv6 bool) (Result, error) {
	raw, err := run(ctx, "ip -j address show scope global")
	if err != nil {
		return Result{}, err
	}
	result := Result{Inventory: json.RawMessage(raw)}
	if !json.Valid(result.Inventory) {
		return Result{}, errors.New("invalid network inventory")
	}
	if checkIPv6 {
		result.OutgoingIPv6, err = DetectOutgoingIPv6(ctx, IPv6Auto, run)
	}
	return result, err
}
