package common

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	pb "laz/generated/nodeproto/agentcommon"
)

func TestSanitizeMessagePreservesUTF8AtByteLimit(t *testing.T) {
	for _, symbol := range []string{"я", "界", "🙂"} {
		for remaining := 0; remaining <= len(symbol); remaining++ {
			t.Run(fmt.Sprintf("%s/%d", symbol, remaining), func(t *testing.T) {
				prefix := strings.Repeat("a", 8000-remaining)
				input := prefix + symbol + "z"
				want := prefix
				if remaining == len(symbol) {
					want += symbol
				}
				want += "...<truncated>"
				got := SanitizeMessage(input)
				if got != want || !utf8.ValidString(got) {
					t.Fatalf("invalid truncation: bytes=%d valid=%v", len(got), utf8.ValidString(got))
				}
				if _, err := proto.Marshal(&pb.RuntimeCommandResult{Status: "ok", Message: got}); err != nil {
					t.Fatalf("result cannot be sent: %v", err)
				}
			})
		}
		exact := strings.Repeat("a", 8000-len(symbol)) + symbol
		if got := SanitizeMessage(exact); got != exact {
			t.Fatal("message at byte limit changed")
		}
	}
}
