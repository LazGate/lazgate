package provisioning

import (
	"context"
	"laz/internal/common/networkprobe"
)

type OutgoingIPv6Mode = networkprobe.OutgoingIPv6Mode

const (
	IPv6Auto = networkprobe.IPv6Auto
	IPv6On   = networkprobe.IPv6On
	IPv6Off  = networkprobe.IPv6Off
)

func DetectOutgoingIPv6(ctx context.Context, mode OutgoingIPv6Mode, run func(context.Context, string) (string, error)) (bool, error) {
	return networkprobe.DetectOutgoingIPv6(ctx, mode, run)
}
