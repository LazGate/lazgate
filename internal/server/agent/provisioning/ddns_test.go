package provisioning

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"strings"
	"testing"
)

func TestDDNSAddresses(t *testing.T) {
	raw := `[{"operstate":"UP","addr_info":[{"local":"8.8.8.8","scope":"global"},{"local":"10.0.0.1","scope":"global"},{"local":"2001:4860::1","scope":"global"},{"local":"2001:4860::2","scope":"global","temporary":true}]}]`
	in := &ddns.Installation{EntryID: util.New(), Subdomain: "test", IPMode: "dual", IPv4: "auto", IPv6: "auto"}
	if err := ResolveDDNSInventory(in, []byte(raw)); err != nil || in.IPv4 != "8.8.8.8" || in.IPv6 != "2001:4860::1" {
		t.Fatal(in, err)
	}
	in.IPv4, in.IPv6 = "auto", "auto"
	if err := ResolveDDNSInventory(in, []byte(strings.ReplaceAll(raw, `,"temporary":true`, ""))); err == nil || in.IPv4 != "auto" {
		t.Fatal("ambiguous IPv6 accepted or partial addresses committed", in, err)
	}
	in.IPMode = "v4"
	in.IPv4 = "1.1.1.1"
	in.IPv6 = ""
	if err := ResolveDDNSAddresses(context.Background(), in, func(context.Context, string) (string, error) {
		t.Fatal("explicit addresses must not be detected")
		return "", nil
	}); err != nil {
		t.Fatal(err)
	}
	in.IPMode = "dual"
	in.IPv4, in.IPv6 = "auto", "auto"
	if err := ResolveDDNSInventory(in, []byte(`[{"addr_info":[{"local":"8.8.8.8","scope":"global"}]}]`)); err == nil || !strings.Contains(err.Error(), "IPv6") {
		t.Fatal(err)
	}
}
