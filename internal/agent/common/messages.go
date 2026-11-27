package common

import (
	"laz/internal/common/diagnostics"
	"strings"
)

// SanitizeMessage applies the same conservative diagnostic policy to both protocols.
// Marker matching deliberately hides the entire message, including multiline output.
func SanitizeMessage(value string) string {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	for _, marker := range []string{"privatekey", "private_key", "presharedkey", "headerprotectionkey", "header_protection_key", "header-protection-key", "header protection key", "token", "secret", "password", "passwd", "authorization", "env"} {
		if strings.Contains(lower, marker) {
			return "<redacted>"
		}
	}
	return diagnostics.Text(value)
}
