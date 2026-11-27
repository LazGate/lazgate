package networkprobe

import (
	"context"
	"fmt"
	"testing"
)

func TestAddressesOnlyDoesNotProbeIPv6(t *testing.T) {
	calls := 0
	result, err := InspectWith(context.Background(), func(_ context.Context, script string) (string, error) {
		calls++
		if script != "ip -j address show scope global" {
			return "", fmt.Errorf("unexpected IPv6 probe")
		}
		return `[]`, nil
	}, false)
	if err != nil || calls != 1 || string(result.Inventory) != "[]" {
		t.Fatal(result, calls, err)
	}
}
