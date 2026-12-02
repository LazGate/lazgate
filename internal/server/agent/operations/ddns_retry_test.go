package operations

import (
	"laz/internal/server/common/ddns"
	"testing"
	"time"
)

func TestDNSProviderWaitPreservesRetryAfter(t *testing.T) {
	at := time.Now().Add(time.Minute)
	r, ok := DNSProviderWait(&ddns.ProviderError{Status: 429, RetryAt: at, Reason: "rate limited"})
	if !ok || !r.RetryAt.Equal(at) || r.PublicReason == "" {
		t.Fatal(r, ok)
	}
	if _, ok = DNSProviderWait(&ddns.ProviderError{Status: 429}); ok {
		t.Fatal("invented retry time")
	}
}
