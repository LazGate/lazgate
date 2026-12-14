// Package subcode defines the wire format of short subscription credentials.
package subcode

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"math/bits"
	"strings"

	"laz/internal/common/security/token"
)

const baseLength = 12

// Length uses a one-based issuance number. The first 64 codes have 78 bits.
func Length(ordinal int64) int {
	return baseLength + max(1, (bits.Len64(uint64(ordinal-1))+5)/6)
}

// Derive uses the existing encrypted random token as a per-subscription key.
// The URL contains neither the ordinal nor a prefix of the secret key.
func Derive(key token.Token, ordinal int64, attempt uint32) string {
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("subscription-code-v1"))
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(ordinal)))
	mac.Write(binary.BigEndian.AppendUint32(nil, attempt))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:Length(ordinal)]
}

func Valid(s string) bool {
	if len(s) < baseLength+1 || len(s) > baseLength+11 {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}
