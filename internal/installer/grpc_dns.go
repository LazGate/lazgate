package installer

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Use the VPS's recursive DNS servers directly. Address lookup via NSS may
// include /etc/hosts entries or omit AAAA on an IPv4-only machine.
func publishedGRPCAddresses(ctx context.Context, host string) ([]netip.Addr, error) {
	config, err := dns.ClientConfigFromFile("/etc/resolv.conf")
	if err != nil {
		return nil, err
	}
	servers := make([]string, 0, len(config.Servers))
	for _, server := range config.Servers {
		servers = append(servers, net.JoinHostPort(server, config.Port))
	}
	return resolveGRPCAddresses(ctx, servers, host)
}

func resolveGRPCAddresses(ctx context.Context, servers []string, host string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var last error
	for i, server := range servers {
		attempt, stop := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(servers)-i))
		addresses, err := grpcAddressesAt(attempt, server, host)
		stop()
		if err == nil {
			return addresses, nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("no DNS resolver configured")
	}
	return nil, last
}

func grpcAddressesAt(ctx context.Context, server, host string) ([]netip.Addr, error) {
	var all []netip.Addr
	for _, kind := range []uint16{dns.TypeA, dns.TypeAAAA} {
		records, err := grpcDNSRecord(ctx, server, host, kind)
		if err != nil {
			return nil, err
		}
		all = append(all, records...)
	}
	slices.SortFunc(all, netip.Addr.Compare)
	return slices.Compact(all), nil
}

func grpcDNSRecord(ctx context.Context, server, host string, kind uint16) ([]netip.Addr, error) {
	name := dns.Fqdn(host)
	for range 8 {
		query := new(dns.Msg)
		query.SetQuestion(name, kind)
		response, _, err := new(dns.Client).ExchangeContext(ctx, query, server)
		if err == nil && response.Truncated {
			response, _, err = (&dns.Client{Net: "tcp"}).ExchangeContext(ctx, query, server)
		}
		if err != nil {
			return nil, err
		}
		switch response.Rcode {
		case dns.RcodeNameError:
			return nil, nil
		case dns.RcodeSuccess:
		default:
			return nil, fmt.Errorf("DNS returned %s", dns.RcodeToString[response.Rcode])
		}
		var records []netip.Addr
		next := ""
		for _, rr := range response.Answer {
			if !strings.EqualFold(name, rr.Header().Name) {
				continue
			}
			switch r := rr.(type) {
			case *dns.A:
				if kind == dns.TypeA {
					records = append(records, netip.AddrFrom4([4]byte(r.A.To4())))
				}
			case *dns.AAAA:
				if kind == dns.TypeAAAA {
					records = append(records, netip.AddrFrom16([16]byte(r.AAAA.To16())))
				}
			}
			if alias, ok := rr.(*dns.CNAME); ok {
				next = alias.Target
			}
		}
		if len(records) > 0 || next == "" {
			return records, nil
		}
		name = next
	}
	return nil, fmt.Errorf("DNS alias chain too long")
}
