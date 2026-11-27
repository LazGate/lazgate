package native

import (
	"context"
	"fmt"
	hy2web "laz/internal/common/managedweb"
	"os"
	"strings"
)

func managedWebPresent() (bool, error) {
	for _, path := range []string{hy2web.RootConfig, "/opt/lazgate/.lazgate-installation", "/opt/lazgate/caddy-sites", "/opt/lazgate/bin/caddy", "/etc/systemd/system/lazgate-caddy.service"} {
		if _, err := os.Lstat(path); err == nil {
			return true, nil
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return false, nil
}

func (c *Client) webScript(ctx context.Context, script string) ([]byte, error) {
	out, err := c.run(ctx, "sudo", "sh", "-c", script)
	if err != nil {
		return nil, fmt.Errorf("shared Caddy operation failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (c *Client) ManagedWebPresent() (bool, error) { return c.webPresent() }

func (c *Client) ProbeWeb(ctx context.Context) (bool, error) {
	out, err := c.webScript(ctx, hy2web.ProbeScript)
	if err != nil {
		return false, err
	}
	return hy2web.ParseProbe(string(out))
}

func (c *Client) BackupWeb(ctx context.Context, existing bool) ([]byte, error) {
	script := hy2web.BackupScript
	if existing {
		script = hy2web.ReadBackupScript
	}
	return c.webScript(ctx, script)
}

func (c *Client) ApplyWeb(ctx context.Context, domain string, proxy bool) error {
	script, err := hy2web.ApplyScript(domain, proxy)
	if err != nil {
		return err
	}
	_, err = c.webScript(ctx, script)
	return err
}

func (c *Client) RestoreWeb(ctx context.Context, previous []byte) error {
	_, err := c.webScript(ctx, hy2web.RestoreScript(previous))
	return err
}

func (c *Client) ClearWebBackup(ctx context.Context) error {
	_, err := c.webScript(ctx, hy2web.ClearBackupScript)
	return err
}
