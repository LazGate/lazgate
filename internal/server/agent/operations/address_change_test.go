package operations

import (
	"context"
	"laz/internal/common/queue"
	"testing"
)

func TestAddressDetectionFailureDoesNotChangeVPNOrDNS(t *testing.T) {
	h := SettingsUpdateHandler{Prepare: func(context.Context, *SettingsUpdate) (string, error) {
		return "Не удалось проверить сеть VPN-сервера", nil
	}}
	p := SettingsUpdate{AddressChange: &AddressChange{IPv4: "auto", IPMode: "v4"}}
	r, err := h.Handle(context.Background(), p.Message(SettingsNetwork))
	if err != nil || r.Status != queue.StatusFailed || len(r.Next) != 0 || r.KeepOperationLock {
		t.Fatal(r, err)
	}
}
