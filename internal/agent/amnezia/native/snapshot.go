package native

import (
	"context"
	"errors"
	"fmt"
	"gopkg.in/ini.v1"
	"os"
	"path/filepath"
	"strings"
)

func LoadSnapshot(path string) (*ini.File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read native AWG snapshot: %w", err)
	}
	return parseSnapshot(raw)
}

func (c *Client) updateSnapshot(update func(*ini.File) error) error {
	if c.configPath == "" {
		return nil
	}
	cfg, err := LoadSnapshot(c.configPath)
	if err != nil {
		return err
	}
	if update != nil {
		if err := update(cfg); err != nil {
			return err
		}
	}
	return writeStateFile(c.configPath, encodeSnapshot(cfg), snapshotFile)
}

func (c *Client) PersistPeer(publicKey string, opts PeerOptions, remove bool) error {
	if err := singleLine(publicKey, opts.PresharedKey); err != nil {
		return err
	}
	return c.updateSnapshot(func(cfg *ini.File) error {
		peers, _ := cfg.SectionsByName("Peer")
		var target *ini.Section
		for index := len(peers) - 1; index >= 0; index-- {
			if peers[index].Key("PublicKey").Value() != publicKey {
				continue
			}
			if remove {
				if err := cfg.DeleteSectionWithIndex("Peer", index); err != nil {
					return err
				}
				continue
			}
			if target != nil {
				return errors.New("duplicate public key in native AWG snapshot")
			}
			target = peers[index]
		}
		if remove {
			return nil
		}
		if target == nil {
			target, _ = cfg.NewSection("Peer")
			target.Key("PublicKey").SetValue(publicKey)
		}
		if opts.AllowedIPs != nil {
			target.DeleteKey("AllowedIPs")
			target.Key("AllowedIPs").SetValue(strings.Join(opts.AllowedIPs, ","))
		}
		if opts.PresharedKey != "" {
			target.DeleteKey("PresharedKey")
			target.Key("PresharedKey").SetValue(strings.TrimSpace(opts.PresharedKey))
		}
		if opts.PersistentKeepalive > 0 {
			target.DeleteKey("PersistentKeepalive")
			target.Key("PersistentKeepalive").SetValue(fmt.Sprint(opts.PersistentKeepalive))
		}
		return nil
	})
}

func (c *Client) SnapshotInterface(ctx context.Context) error {
	if c.configPath == "" {
		return nil
	}
	result, err := c.runtime.RunSecretOutput(ctx, c.execArgv("awg", "showconf", c.iface))
	if err != nil {
		return err
	}
	runtimeConfig, err := parseSnapshot([]byte(result.Stdout))
	if err != nil {
		return errors.New("invalid native AWG showconf response")
	}
	// Runtime may be missing pending desired peers. Refresh only the interface.
	return c.updateSnapshot(func(cfg *ini.File) error {
		section := cfg.Section("Interface")
		for _, key := range section.Keys() {
			section.DeleteKey(key.Name())
		}
		for _, key := range runtimeConfig.Section("Interface").Keys() {
			for i, value := range key.ValueWithShadows() {
				if i == 0 {
					section.Key(key.Name()).SetValue(value)
				} else if err := section.Key(key.Name()).AddShadow(value); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// PrunePeers also removes pending desired peers that never reached runtime.
func (c *Client) PrunePeers(_ context.Context, keep map[string]bool) error {
	return c.updateSnapshot(func(cfg *ini.File) error {
		peers, _ := cfg.SectionsByName("Peer")
		for index := len(peers) - 1; index >= 0; index-- {
			if !keep[peers[index].Key("PublicKey").Value()] {
				if err := cfg.DeleteSectionWithIndex("Peer", index); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (c *Client) SnapshotEnabled() bool { return c.configPath != "" }

func (c *Client) ValidateAndPersistSnapshot() error { return c.updateSnapshot(nil) }

func (c *Client) ReadSnapshot() (*ini.File, error) { return LoadSnapshot(c.configPath) }

func (c *Client) SeedSnapshot(ctx context.Context) error {
	// Seed exactly once from the local interface, never from the control plane.
	// Existing desired snapshots always win over potentially stale runtime.
	result, runErr := c.runtime.RunSecretOutput(ctx, c.execArgv("awg", "showconf", c.iface))
	if runErr != nil {
		return errors.New("seed native AWG snapshot: local showconf failed")
	}
	cfg, err := parseSnapshot([]byte(result.Stdout))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.configPath), 0700); err != nil {
		return err
	}
	if err := writeStateFile(c.configPath, encodeSnapshot(cfg), snapshotFile); err != nil {
		return err
	}
	return nil
}

func (c *Client) ApplySnapshot(ctx context.Context, cfg *ini.File) error {
	raw := encodeSnapshot(cfg)
	secrets := []string{string(raw)}
	for _, section := range cfg.Sections() {
		for _, name := range []string{"PrivateKey", "PresharedKey", "HeaderProtectionKey"} {
			if key, err := section.GetKey(name); err == nil {
				secrets = append(secrets, key.Value())
			}
		}
	}
	_, err := c.runtime.Run(ctx, c.execArgv("awg", "syncconf", c.iface, "/dev/stdin"), raw, secrets...)
	if err != nil {
		return err
	}
	return nil
}
