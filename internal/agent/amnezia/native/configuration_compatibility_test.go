package native

import (
	"context"
	"encoding/base64"
	"fmt"
	"testing"
)

func TestPrepareInterfaceProtectionCompatibility(t *testing.T) {
	const keyError = "interface header protection key must be a base64-encoded 32-byte key and private key must be single-line"
	for _, size := range []int{0, 31, 32, 33} {
		t.Run(fmt.Sprintf("key/%d", size), func(t *testing.T) {
			c := InterfaceConfig{PrivateKey: "private", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, size)), S1: 12, S2: 12, S3: 12, S4: 12}
			_, err := (&Client{}).PrepareInterface(c)
			if size == 32 {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != keyError {
				t.Fatalf("got %v, want %s", err, keyError)
			}
		})
	}
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprintf("padding/%d", i), func(t *testing.T) {
			c := InterfaceConfig{PrivateKey: "private", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), S1: 12, S2: 12, S3: 12, S4: 12}
			fields := []*int{&c.S1, &c.S2, &c.S3, &c.S4}
			*fields[i] = 11
			_, err := (&Client{}).PrepareInterface(c)
			if err == nil || err.Error() != "interface S1-S4 must be at least 12 with header protection" {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestInterfacePortRejectedBeforeExecution(t *testing.T) {
	for _, port := range []int{-1, 0, 65536} {
		err := (&Client{}).SetInterfaceConfig(context.Background(), InterfaceCommand{config: InterfaceConfig{ListenPort: port}})
		if err == nil || err.Error() != "interface listen port must be between 1 and 65535" {
			t.Fatalf("port %d: %v", port, err)
		}
	}
}
