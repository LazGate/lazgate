package web

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/rand"
	"testing"
)

func TestAmneziaQRSeriesRoundTrip(t *testing.T) {
	for _, size := range []int{1, 850, 851, 1700, 3301} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			data := make([]byte, size)
			_, _ = rand.New(rand.NewSource(42)).Read(data)
			key := "vpn://" + base64.RawURLEncoding.EncodeToString(data)
			frames, err := AmneziaQRPayloadSeries(key)
			expected := (size + 849) / 850
			if err != nil || len(frames) != expected {
				t.Fatalf("expected %d QR parts, got %d: %v", expected, len(frames), err)
			}
			var restored bytes.Buffer
			for i, encoded := range frames {
				frame, err := base64.RawURLEncoding.DecodeString(encoded)
				if err != nil || len(frame) < 8 {
					t.Fatalf("invalid frame %d: %v", i, err)
				}
				if binary.BigEndian.Uint16(frame) != 1984 || int(frame[2]) != expected || int(frame[3]) != i ||
					int(binary.BigEndian.Uint32(frame[4:])) != len(frame)-8 || len(frame)-8 > 850 {
					t.Fatalf("invalid frame header at index %d", i)
				}
				restored.Write(frame[8:])
			}
			if got := "vpn://" + base64.RawURLEncoding.EncodeToString(restored.Bytes()); got != key {
				t.Fatal("QR series changed the import key")
			}
		})
	}
}
