package native

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/pelletier/go-toml/v2"

	commonpb "laz/generated/nodeproto/agentcommon"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/common/configfile"
	"laz/internal/common/networkprobe"
	masqueconfig "laz/internal/common/protocol/masque/config"
)

const readinessPath = "/readyz"

func (c *Client) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "sudo" {
		args = append([]string{"-n"}, args...)
	}
	r, err := c.runtime.RunSecretOutput(ctx, append([]string{name}, args...))
	return []byte(r.Stdout), err
}

func (c *Client) ApplyConfiguration(ctx context.Context, raw []byte, domain string, outgoingIPv6 bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	settings, err := masqueconfig.Decode(raw)
	if err != nil {
		return err
	}
	i := c.options.Integration
	i.Domain, i.OutgoingIPv6 = domain, outgoingIPv6
	content, err := masqueconfig.Render(settings, i)
	if err != nil {
		return err
	}
	if c.options.ConfigPath == "" || c.options.BinaryPath == "" {
		return errors.New("MASQUE configuration paths are missing")
	}
	if settings.IP.Enabled {
		for _, family := range []struct {
			flag, pool string
			enabled    bool
		}{{"-4", settings.IP.IPv4Pool, true}, {"-6", settings.IP.IPv6Pool, outgoingIPv6}} {
			if !family.enabled {
				continue
			}
			routes, e := c.run(ctx, "sudo", "ip", family.flag, "-j", "route", "show", "table", "all")
			if e == nil {
				e = networkprobe.CheckRouteOverlap(routes, "masque0", netip.MustParsePrefix(family.pool))
			}
			if e != nil {
				return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_VALIDATE, e)
			}
		}
	}
	certRaw, err := c.run(ctx, "sudo", "cat", i.CertificatePath)
	if err != nil {
		return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_TLS, errors.New("cannot read MASQUE TLS certificate"))
	}
	block, _ := pem.Decode(certRaw)
	if block == nil {
		return errors.New("invalid MASQUE TLS certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return errors.New("invalid MASQUE TLS certificate")
	}
	if err = cert.VerifyHostname(domain); err != nil {
		return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_TLS, errors.New("endpoint is not covered by the local TLS certificate"))
	}
	now := time.Now()
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_TLS, errors.New("MASQUE TLS certificate is not currently valid"))
	}
	file := configfile.File{Path: c.options.ConfigPath, Run: c.run}
	return file.Apply(ctx, content, func(ctx context.Context, path string) error {
		_, err := c.run(ctx, "sudo", c.options.BinaryPath, "--config", path, "check-config")
		return err
	}, func(ctx context.Context) error {
		current, err := file.Read(ctx, false)
		if err != nil {
			return err
		}
		network, err := masqueconfig.NetworkFromNative(current)
		if err != nil {
			return err
		}
		if _, err = c.runtime.Run(ctx, []string{"sudo", "-n", "sh", "-s"}, []byte(network)); err != nil {
			return fmt.Errorf("configure MASQUE host network: %w", err)
		}
		_, err = c.run(ctx, "sudo", "systemctl", "restart", c.options.ServiceName)
		if err != nil {
			return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_RESTART, err)
		}
		return nil
	}, func(ctx context.Context) error {
		current, err := file.Read(ctx, false)
		if err != nil {
			return err
		}
		var state struct {
			IP struct {
				Enabled bool `toml:"enabled"`
			} `toml:"ip_proxy"`
		}
		if err = toml.Unmarshal(current, &state); err != nil {
			return errors.New("cannot read current MASQUE IP proxy state")
		}
		return c.healthy(ctx, state.IP.Enabled)
	})
}

func (c *Client) healthy(ctx context.Context, requireIP bool) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	path := readinessPath
	if requireIP {
		path = "/readyz/connect-ip"
	}
	stable := 0
	for ctx.Err() == nil {
		ready, err := c.probeReadiness(ctx, path)
		if err != nil {
			return err
		}
		if ready {
			stable++
		} else {
			stable = 0
		}
		if stable >= 3 {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return agentcommon.ConfigPhaseError(commonpb.ServerConfigFailure_VERIFY, fmt.Errorf("MASQUE readiness check failed: %w", ctx.Err()))
}

func (c *Client) probeReadiness(ctx context.Context, path string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+c.options.Integration.HealthAddress+path, nil)
	if err != nil {
		return false, err
	}
	response, err := c.http.Do(req)
	if err != nil {
		return false, nil
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK, nil
}
