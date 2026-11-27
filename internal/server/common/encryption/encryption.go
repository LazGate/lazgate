package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const Prefix = "enc:v1:"

var ErrCiphertext = errors.New("invalid encrypted data or encryption key")

type Cipher struct {
	aead     cipher.AEAD
	random   io.Reader
	verifier string
}

func ParseKey(value string) ([]byte, error) {
	for _, decode := range []func(string) ([]byte, error){base64.RawStdEncoding.DecodeString, base64.StdEncoding.DecodeString, hex.DecodeString} {
		raw, err := decode(strings.TrimSpace(value))
		if err == nil && len(raw) == 32 {
			return raw, nil
		}
	}
	return nil, errors.New("encryption key must be exactly 32 random bytes encoded as base64 or hex")
}
func New(key string) (*Cipher, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	raw, err := ParseKey(key)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte("lazgate-key-verifier-v1:"), raw...))
	return &Cipher{aead: aead, random: rand.Reader, verifier: hex.EncodeToString(digest[:])}, nil
}
func (b *Cipher) Verifier() string {
	if b == nil {
		return ""
	}
	return b.verifier
}
func (b *Cipher) Encrypt(raw []byte) ([]byte, error) {
	if b == nil || len(raw) == 0 {
		return raw, nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(b.random, nonce); err != nil {
		return nil, fmt.Errorf("generate encryption nonce: %w", err)
	}
	return []byte(Prefix + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, raw, nil))), nil
}
func (b *Cipher) Decrypt(raw []byte) ([]byte, error) {
	value := string(raw)
	if len(raw) == 0 {
		return raw, nil
	}
	if b == nil && !strings.HasPrefix(value, "enc:") {
		return raw, nil
	}
	if b == nil || !strings.HasPrefix(value, Prefix) {
		return nil, ErrCiphertext
	}
	payload, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, Prefix))
	if err != nil || len(payload) < b.aead.NonceSize()+b.aead.Overhead() {
		return nil, ErrCiphertext
	}
	plain, err := b.aead.Open(nil, payload[:b.aead.NonceSize()], payload[b.aead.NonceSize():], nil)
	if err != nil {
		return nil, ErrCiphertext
	}
	return plain, nil
}
