package managedweb

import (
	"errors"
	"strings"
)

// ParseProbe decodes the wire output of ProbeScript on either execution side.
func ParseProbe(output string) (bool, error) {
	switch strings.TrimSpace(output) {
	case "managed":
		return true, nil
	case "standalone":
		return false, nil
	default:
		return false, errors.New("invalid shared Caddy probe response")
	}
}
