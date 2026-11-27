package amnezia

import (
	"context"
	"errors"
	"laz/internal/agent/amnezia/native"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"slices"
	"time"
)

// Apply loads all lists before touching live sets. Failed application restores the
// previously committed snapshot; its persistent file is never replaced on failure.
func (m *localVPN) applyFirewall(ctx context.Context, countries []string, protectInternal, refresh bool) error {
	return m.WithFirewallLock(ctx, func() error { return m.applyFirewallState(ctx, countries, protectInternal, refresh) })
}

func (m *localVPN) applyFirewallState(ctx context.Context, countries []string, protectInternal, refresh bool) error {
	codes, err := awgconfig.NormalizeCountries(countries)
	if err != nil {
		return err
	}
	previous, err := m.ReadFirewall()
	if err != nil {
		return err
	}
	next := previous
	if !slices.Equal(codes, previous.Countries) || refresh || previous.UpdatedAt.IsZero() {
		next = native.FirewallState{Cache: previous.Cache, Countries: codes, IPv4: []string{}, IPv6: []string{}, UpdatedAt: time.Now().UTC()}
		if next.Cache == nil {
			next.Cache = map[string]native.CountryNetworks{}
		}
		for _, code := range codes {
			cached, found := next.Cache[code]
			if found && !refresh {
				next.IPv4 = append(next.IPv4, cached.IPv4...)
				next.IPv6 = append(next.IPv6, cached.IPv6...)
				continue
			}
			cached = native.CountryNetworks{}
			for _, v6 := range []bool{false, true} {
				networks, err := m.DownloadCountry(ctx, code, v6)
				if err != nil {
					return err
				}
				if v6 {
					cached.IPv6 = networks
					next.IPv6 = append(next.IPv6, networks...)
				} else {
					cached.IPv4 = networks
					next.IPv4 = append(next.IPv4, networks...)
				}
			}
			next.Cache[code] = cached
		}
	}
	next.ProtectInternal = protectInternal
	if len(codes) == 0 && !protectInternal && previous.UpdatedAt.IsZero() {
		return nil
	}
	rollback := func(cause error) error {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return errors.Join(cause, m.InstallFirewall(rollbackCtx, previous))
	}
	if err := m.InstallFirewall(ctx, next); err != nil {
		return rollback(err)
	}
	if err := m.SaveFirewall(next); err != nil {
		return rollback(err)
	}
	return nil
}

func (m *localVPN) refreshFirewall(ctx context.Context) error {
	state, err := m.ReadFirewall()
	if err != nil || len(state.Countries) == 0 {
		return err
	}
	if time.Since(state.UpdatedAt) < 24*time.Hour {
		return nil
	}
	return m.applyFirewall(ctx, state.Countries, state.ProtectInternal, true)
}

// Restore uses only the local snapshot: boot never depends on the GeoIP provider.
func (m *localVPN) RestoreFirewall(ctx context.Context) error {
	return m.WithFirewallLock(ctx, func() error {
		state, err := m.ReadFirewall()
		if err != nil {
			return err
		}
		if state.UpdatedAt.IsZero() {
			return errors.New("GeoIP snapshot is missing; refusing unprotected VPN startup")
		}
		return m.InstallFirewall(ctx, state)
	})
}

func (m *localVPN) RefreshFirewall(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.BootConfigEnabled() {
		return nil
	}
	return m.refreshFirewall(ctx)
}

// RestoreFirewall is also used by the boot hook, without a server connection.
func RestoreFirewall(ctx context.Context, client *native.Client) error {
	return (&localVPN{Client: client}).RestoreFirewall(ctx)
}
