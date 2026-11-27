// Package token defines fixed-size random access tokens.
package token

import (
	"crypto/rand"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"laz/internal/common/digest"
)

type Token [32]byte

func (token Token) Bytes() []byte { return append([]byte(nil), token[:]...) }
func New() (Token, error) {
	var token Token
	_, err := rand.Read(token[:])
	return token, err
}
func Parse(value string) (Token, error) {
	if len(value) != 43 {
		return Token{}, fmt.Errorf("token must contain 43 base64url characters")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) != 32 {
		return Token{}, fmt.Errorf("invalid token encoding")
	}
	token := Token(raw)
	if token.IsZero() {
		return Token{}, fmt.Errorf("token must not be zero")
	}
	return token, nil
}
func (token Token) Hash() digest.SHA256          { return digest.Sum256([]byte(token.String())) }
func (token Token) String() string               { return base64.RawURLEncoding.EncodeToString(token[:]) }
func (token Token) IsZero() bool                 { return token == Token{} }
func (token Token) MarshalText() ([]byte, error) { return []byte(token.String()), nil }
func (token *Token) UnmarshalText(value []byte) error {
	parsed, err := Parse(string(value))
	if err == nil {
		*token = parsed
	}
	return err
}
func (token Token) MarshalJSON() ([]byte, error) {
	if token.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(token.String())
}
func (token *Token) UnmarshalJSON(value []byte) error {
	if string(value) == "null" {
		*token = Token{}
		return nil
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return err
	}
	return token.UnmarshalText([]byte(text))
}
func (token Token) Value() (driver.Value, error) {
	if token.IsZero() {
		return nil, nil
	}
	return append([]byte(nil), token[:]...), nil
}
func (token *Token) Scan(value any) error {
	if value == nil {
		*token = Token{}
		return nil
	}
	raw, ok := value.([]byte)
	if !ok || len(raw) != 32 {
		return fmt.Errorf("token storage must contain exactly 32 bytes")
	}
	parsed := Token(raw)
	if parsed.IsZero() {
		return fmt.Errorf("token must not be zero")
	}
	*token = parsed
	return nil
}
