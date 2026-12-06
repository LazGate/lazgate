package updates

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLocalResponseNeverSilentlyTruncatesJSON(t *testing.T) {
	for _, size := range []int{512 * 1024, 5 * 1024 * 1024} {
		raw := `{"output":"` + strings.Repeat("x", size) + `"}`
		result, err := readLocalResponse(&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))})
		if size > 4<<20 {
			if err == nil || result != "" {
				t.Fatal("oversized response returned truncated JSON")
			}
		} else if err != nil || !json.Valid([]byte(result)) || result != raw {
			t.Fatalf("bounded page damaged: %v", err)
		}
	}
}
