package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"laz/internal/server/common/ddns"
)

// ResolveDDNSAddresses inspects the VPN host, never the browser or control server.
func ResolveDDNSAddresses(ctx context.Context, in *ddns.Installation, run func(context.Context, string) (string, error)) error {
	if in == nil {
		return nil
	}
	if err := in.Validate(); err != nil {
		return err
	}
	if in.IPv4 != "auto" && in.IPv6 != "auto" {
		return nil
	}
	var resolved ddns.Installation
	if SnapshotValue(ctx, "resolved_ddns", &resolved) && resolved.EntryID == in.EntryID && resolved.Subdomain == in.Subdomain && resolved.IPMode == in.IPMode {
		if in.IPv4 == "auto" {
			in.IPv4 = resolved.IPv4
		}
		if in.IPv6 == "auto" {
			in.IPv6 = resolved.IPv6
		}
		return in.Validate()
	}
	output, err := run(ctx, "ip -j address show scope global")
	if err != nil {
		return errors.New("DDNS: не удалось прочитать сетевые адреса сервера")
	}
	return ResolveDDNSInventory(in, []byte(output))
}
func ResolveDDNSInventory(in *ddns.Installation, raw []byte) error {
	var devices []struct {
		Operstate string `json:"operstate"`
		Addresses []struct {
			Local      string   `json:"local"`
			Scope      string   `json:"scope"`
			Temporary  bool     `json:"temporary"`
			Deprecated bool     `json:"deprecated"`
			Tentative  bool     `json:"tentative"`
			DADFailed  bool     `json:"dadfailed"`
			Flags      []string `json:"flags"`
		} `json:"addr_info"`
	}
	if json.Unmarshal(raw, &devices) != nil {
		return errors.New("DDNS: не удалось прочитать сетевые адреса сервера")
	}
	candidates := map[bool]map[string]bool{true: {}, false: {}}
	for _, dev := range devices {
		if dev.Operstate == "DOWN" {
			continue
		}
		for _, a := range dev.Addresses {
			if a.Scope != "global" || a.Temporary || a.Deprecated || a.Tentative || a.DADFailed {
				continue
			}
			invalid := false
			for _, flag := range []string{"temporary", "deprecated", "tentative", "dadfailed"} {
				invalid = invalid || slices.Contains(a.Flags, flag)
			}
			if invalid {
				continue
			}
			ip, err := netip.ParseAddr(a.Local)
			if err == nil && ddns.PublicIP(a.Local, ip.Is4()) {
				candidates[ip.Is4()][ip.String()] = true
			}
		}
	}
	v4, v6 := in.IPv4, in.IPv6
	for _, family := range []bool{true, false} {
		value := &v6
		if family {
			value = &v4
		}
		if *value != "auto" {
			continue
		}
		if len(candidates[family]) == 0 {
			if family {
				return errors.New("DDNS: не удалось определить публичный IPv4. Укажите адрес явно")
			}
			return errors.New("DDNS: не удалось определить публичный IPv6. Укажите адрес явно или выберите только IPv4")
		}
		if len(candidates[family]) != 1 {
			if family {
				return errors.New("DDNS: найдено несколько публичных IPv4. Укажите адрес явно")
			}
			return errors.New("DDNS: найдено несколько публичных IPv6. Укажите адрес явно")
		}
		for ip := range candidates[family] {
			*value = ip
		}
	}
	in.IPv4, in.IPv6 = v4, v6
	return nil
}

func NeedsDDNSResolution(in *ddns.Installation) bool {
	return in != nil && (in.IPv4 == "auto" || in.IPv6 == "auto")
}

// CheckEndpointDomain uses the same address match for installation and edits.
// A DNS failure must not trigger an ACME request or replace the running site.
func CheckEndpointDomain(ctx context.Context, domain, host string, lookup func(context.Context, string) ([]string, error)) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if lookup == nil {
		lookup = net.DefaultResolver.LookupHost
	}
	addresses, err := lookup(ctx, domain)
	if err != nil {
		return addresses, err
	}
	target := net.ParseIP(host)
	for _, address := range addresses {
		if target != nil && target.Equal(net.ParseIP(address)) {
			return addresses, nil
		}
	}
	return addresses, fmt.Errorf("public domain resolves to %s, not %s", strings.Join(addresses, ", "), host)
}
