package native

import (
	"context"
	"fmt"

	"golang.org/x/crypto/ssh"

	hy2web "laz/internal/common/managedweb"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) ProbeWeb(ctx context.Context, conn *ssh.Client) (bool, error) {
	out, err := c.runSSH(ctx, conn, "sudo sh -c "+agentprovisioning.ShellQuote(hy2web.ProbeScript))
	if err != nil {
		return false, fmt.Errorf("проверка совместной установки Caddy: %w", err)
	}
	managed, err := hy2web.ParseProbe(out)
	if err != nil {
		return false, fmt.Errorf("неизвестный результат проверки Caddy: %q", out)
	}
	return managed, nil
}

func (c *Client) PrepareWeb(ctx context.Context, conn *ssh.Client) error {
	_, err := c.runSSH(ctx, conn, "sudo sh -c "+agentprovisioning.ShellQuote(hy2web.PrepareScript))
	if err != nil {
		return fmt.Errorf("подготовка общего Caddy: %w", err)
	}
	return nil
}

func (c *Client) ApplyWeb(ctx context.Context, conn *ssh.Client, domain string, proxy bool) error {
	script, err := hy2web.ApplyScript(domain, proxy)
	if err != nil {
		return err
	}
	_, err = c.runSSH(ctx, conn, "sudo sh -c "+agentprovisioning.ShellQuote(script))
	return err
}

func (c *Client) RemoveWeb(ctx context.Context, conn *ssh.Client) error {
	_, err := c.runSSH(ctx, conn, "sudo sh -c "+agentprovisioning.ShellQuote(hy2web.RemoveScript))
	if err != nil {
		return fmt.Errorf("не удалось удалить маршруты Hysteria из Caddy: %w", err)
	}
	return nil
}
