package operations

import (
	"errors"
	"laz/internal/server/common/ddns"
	"time"
)

// DNSProviderWait preserves a documented retry time before protocol handlers
// turn errors into terminal results. The queue's existing deadline bounds retries.
func DNSProviderWait(err error) (Result, bool) {
	var provider *ddns.ProviderError
	if !errors.As(err, &provider) || provider.RetryAt.IsZero() || !provider.RetryAt.After(time.Now()) {
		return Result{}, false
	}
	return Result{RetryAt: provider.RetryAt, PublicReason: provider.Error()}, true
}
