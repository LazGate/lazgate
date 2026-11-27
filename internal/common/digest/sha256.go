// Package digest defines typed SHA-256 digests for arbitrary data.
package digest

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type SHA256 [32]byte

func (hash SHA256) Bytes() []byte { return append([]byte(nil), hash[:]...) }
func FromBytes(value []byte) (SHA256, error) {
	if len(value) != 32 {
		return SHA256{}, fmt.Errorf("SHA-256 must contain exactly 32 bytes")
	}
	return SHA256(value), nil
}

func ParseSHA256(value string) (SHA256, error) {
	if len(value) != 64 {
		return SHA256{}, fmt.Errorf("SHA-256 hash must contain 64 hexadecimal characters")
	}
	raw, err := hex.DecodeString(value)
	if err != nil {
		return SHA256{}, fmt.Errorf("invalid SHA-256 hash encoding")
	}
	return SHA256(raw), nil
}
func Sum256(value []byte) SHA256                 { return SHA256(sha256.Sum256(value)) }
func (hash SHA256) String() string               { return hex.EncodeToString(hash[:]) }
func (hash SHA256) IsZero() bool                 { return hash == SHA256{} }
func (hash SHA256) MarshalText() ([]byte, error) { return []byte(hash.String()), nil }
func (hash *SHA256) UnmarshalText(value []byte) error {
	parsed, err := ParseSHA256(string(value))
	if err == nil {
		*hash = parsed
	}
	return err
}
func (hash SHA256) MarshalJSON() ([]byte, error) {
	if hash.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(hash.String())
}
func (hash *SHA256) UnmarshalJSON(value []byte) error {
	if string(value) == "null" {
		*hash = SHA256{}
		return nil
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return err
	}
	return hash.UnmarshalText([]byte(text))
}
func (hash SHA256) Value() (driver.Value, error) {
	if hash.IsZero() {
		return nil, nil
	}
	return append([]byte(nil), hash[:]...), nil
}
func (hash *SHA256) Scan(value any) error {
	if value == nil {
		*hash = SHA256{}
		return nil
	}
	raw, ok := value.([]byte)
	if !ok || len(raw) != 32 {
		return fmt.Errorf("SHA-256 storage must contain exactly 32 bytes")
	}
	*hash = SHA256(raw)
	return nil
}
