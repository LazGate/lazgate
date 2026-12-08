package web

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

func (a *App) nodePublicAddresses(ctx context.Context, id util.UUID) (map[util.UUID]model.NodePublicAddress, error) {
	addresses, err := a.store.NodePublicAddresses(ctx, id)
	if err != nil {
		return nil, err
	}
	resolveNodePublicIPs(ctx, net.DefaultResolver, addresses)
	return addresses, nil
}

func resolveNodePublicIPs(ctx context.Context, resolver ddns.Resolver, addresses map[util.UUID]model.NodePublicAddress) {
	hosts := make(map[string][]util.UUID)
	for id, address := range addresses {
		if ip, err := netip.ParseAddr(address.EndpointHost); err == nil {
			if ddns.PublicIP(ip.String(), ip.Is4()) {
				if ip.Is4() {
					address.IPv4 = ip.String()
				} else {
					address.IPv6 = ip.String()
				}
				addresses[id] = address
			}
		} else if address.IPv4 == "" && address.IPv6 == "" {
			hosts[address.EndpointHost] = append(hosts[address.EndpointHost], id)
		}
	}
	// An unavailable resolver must not prevent the page from showing the VPN endpoints.
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var group errgroup.Group
	group.SetLimit(8)
	var mu sync.Mutex
	for host, ids := range hosts {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			ips, err := resolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil
			}
			var v4, v6 netip.Addr
			for _, ip := range ips {
				if !ddns.PublicIP(ip.String(), ip.Is4()) {
					continue
				}
				if ip.Is4() {
					if !v4.IsValid() || ip.Less(v4) {
						v4 = ip
					}
				} else if !v6.IsValid() || ip.Less(v6) {
					v6 = ip
				}
			}
			mu.Lock()
			defer mu.Unlock()
			for _, id := range ids {
				address := addresses[id]
				if v4.IsValid() {
					address.IPv4 = v4.String()
				}
				if v6.IsValid() {
					address.IPv6 = v6.String()
				}
				addresses[id] = address
			}
			return nil
		})
	}
	_ = group.Wait()
}

func addNodePublicAddress(item map[string]any, address model.NodePublicAddress) {
	if address.EndpointHost != "" {
		item["endpoint_host"] = address.EndpointHost
	}
	if address.IPv4 != "" {
		item["public_ipv4"] = address.IPv4
	}
	if address.IPv6 != "" {
		item["public_ipv6"] = address.IPv6
	}
}
