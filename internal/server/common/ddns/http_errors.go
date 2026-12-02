package ddns

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// ProviderError contains locally generated context, sanitized diagnostics and safe metadata.
// Raw provider bodies, request headers and credentials are never retained.
type ProviderError struct {
	Status   int
	RetryAt  time.Time
	Reason   string
	Method   string
	Resource string
}

func (e *ProviderError) Error() string {
	text := fmt.Sprintf("DDNS: HTTP %d: %s", e.Status, e.Reason)
	if e.Method != "" {
		text += " (" + e.Method + " " + e.Resource + ")"
	}
	if !e.RetryAt.IsZero() {
		text += "; повторить после " + e.RetryAt.UTC().Format(time.RFC3339)
	}
	return text
}
func retryAfter(value string, now time.Time) time.Time {
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds >= 0 {
		return now.Add(time.Duration(seconds) * time.Second)
	}
	if at, err := http.ParseTime(value); err == nil {
		return at
	}
	return time.Time{}
}
