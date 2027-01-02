package model

import (
	"testing"
	"time"
)

func TestShoesCertificateStatus(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for seconds, want := range map[int64]string{-1: "error", 0: "error", 1: "warning", 72 * 3600: "warning", 72*3600 + 1: "ok"} {
		expiry := now.Unix() + seconds
		if got := (NodeRuntime{CertificateExpiresAt: &expiry}).CertificateStatus(now); got != want {
			t.Errorf("%d: %s", seconds, got)
		}
	}
	if (NodeRuntime{}).CertificateStatus(now) != "pending" || (NodeRuntime{CertificateCollectionFailed: true}).CertificateStatus(now) != "unavailable" {
		t.Fatal("missing certificate must differ from failed collection")
	}
}
