package awgconfig

import (
	"encoding/base64"
	"fmt"
)

const (
	MaxParameterValue   = 65535
	minProtectedPadding = 12
)

// ValidPacketValue checks the shared range of Jc, Jmin, Jmax and S1-S4.
func ValidPacketValue(value int) bool {
	return value >= 0 && value <= MaxParameterValue
}

func ValidateJunkRange(minimum, maximum int) error {
	if minimum > maximum {
		return fmt.Errorf("jmin must be <= jmax")
	}
	return nil
}

func ValidateHeaderProtectionPadding(enabled bool, padding [4]int) error {
	if !enabled {
		return nil
	}
	for _, size := range padding {
		if size < minProtectedPadding {
			return fmt.Errorf("3.1 S1-S4 must be >= %d", minProtectedPadding)
		}
	}
	return nil
}

// ValidateHeaderProtectionKey validates an optional key. Decoders that did not
// previously validate key encoding need not call it; padding is a separate rule.
func ValidateHeaderProtectionKey(value string) error {
	if value == "" {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return fmt.Errorf("header protection key must encode 32 bytes")
	}
	return nil
}

func ValidatePort(port int) error {
	if port < 1 || port > MaxParameterValue {
		return fmt.Errorf("must be between 1 and %d", MaxParameterValue)
	}
	return nil
}

// ValidateMTU checks an inner IP packet size accepted by the managed interface.
func ValidateMTU(mtu int, ipv6 bool) error {
	minimum := 68
	if ipv6 {
		minimum = 1280
	}
	if mtu < minimum || mtu > MaxParameterValue {
		return fmt.Errorf("Amnezia MTU %d must be in %d..%d (inner IPv6 enabled: %t)", mtu, minimum, MaxParameterValue, ipv6)
	}
	return nil
}
