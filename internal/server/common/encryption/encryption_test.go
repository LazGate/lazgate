package encryption

import (
	"bytes"
	"errors"
	"testing"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

type failedRandom struct{}

func (failedRandom) Read([]byte) (int, error) { return 0, errors.New("random unavailable") }
func TestRoundTripAndFailures(t *testing.T) {
	if _, err := New("password"); err == nil {
		t.Fatal("weak key accepted")
	}
	box, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range [][]byte{[]byte("secret"), []byte("enc:v1:untrusted-input"), nil} {
		sealed, err := box.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := box.Decrypt(sealed)
		if err != nil || !bytes.Equal(raw, plain) {
			t.Fatal("round trip", err)
		}
	}
	sealed, _ := box.Encrypt([]byte("secret"))
	other, _ := New("101102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if _, err := other.Decrypt(sealed); !errors.Is(err, ErrCiphertext) {
		t.Fatal("wrong key accepted")
	}
	for _, v := range []string{"enc:v1:bad!", "enc:v2:invalid", "enc:v1:AA"} {
		if _, err := box.Decrypt([]byte(v)); !errors.Is(err, ErrCiphertext) {
			t.Fatal(v, err)
		}
	}
	box.random = failedRandom{}
	if _, err := box.Encrypt([]byte("secret")); err == nil {
		t.Fatal("nonce error ignored")
	}
}
