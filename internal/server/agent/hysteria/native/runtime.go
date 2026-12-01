package native

import (
	"context"
	"errors"

	"golang.org/x/crypto/ssh"
	yaml "gopkg.in/yaml.v3"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) StartService(ctx context.Context, conn *ssh.Client, serviceName string) error {

	if _, err := c.runSSH(ctx, conn, "sudo systemctl daemon-reload && sudo systemctl enable "+agentprovisioning.ShellQuote(serviceName)+" && sudo systemctl start "+agentprovisioning.ShellQuote(serviceName)); err != nil {

		return c.SafeError(err)
	}

	return nil
}

func (c *Client) CheckService(ctx context.Context, conn *ssh.Client, serviceName string, statsEnabled bool, statsListen string) error {

	script := "sudo systemctl is-active --quiet " + agentprovisioning.ShellQuote(serviceName) + " && sudo -n test -s /etc/hysteria/config.yaml && hysteria version >/dev/null 2>&1"
	_, err := c.runSSH(ctx, conn, script)
	if err != nil || !statsEnabled {
		return err
	}
	raw, err := c.runSSH(ctx, conn, "sudo cat "+agentprovisioning.ShellQuote(ConfigPath))
	if err != nil {
		return c.SafeError(err)
	}
	var config struct {
		TrafficStats struct {
			Listen string `yaml:"listen"`
		} `yaml:"trafficStats"`
	}
	if err := yaml.Unmarshal([]byte(raw), &config); err != nil {
		return errors.New("cannot parse Hysteria configuration for traffic statistics verification")
	}
	if config.TrafficStats.Listen != statsListen {
		return errors.New("Hysteria traffic statistics listener does not match the installation settings")
	}
	return nil
}

func (c *Client) Logs(ctx context.Context, conn *ssh.Client, serviceName string) (string, error) {
	return c.runSSH(ctx, conn, "sudo journalctl -u "+agentprovisioning.ShellQuote(serviceName)+" -n 40 --no-pager")
}

func (c *Client) DetectService(ctx context.Context, conn *ssh.Client) (string, error) {
	for _, name := range []string{"hysteria-server", "hysteria"} {
		if _, err := c.runSSH(ctx, conn, "systemctl cat "+agentprovisioning.ShellQuote(name)+" >/dev/null 2>&1"); err == nil {
			return name, nil
		}
	}
	return "hysteria-server", nil
}

func (c *Client) CheckManagedCertificate(ctx context.Context, conn *ssh.Client, domain string) error {
	script := `set -eu
openssl x509 -in /etc/hysteria/certs/server.crt -noout -checkend 0 -checkhost ` + agentprovisioning.ShellQuote(domain) + `
cert=$(openssl x509 -in /etc/hysteria/certs/server.crt -pubkey -noout | sha256sum)
key=$(openssl pkey -in /etc/hysteria/certs/server.key -pubout | sha256sum)
test "$cert" = "$key"
`
	_, err := c.runSSH(ctx, conn, "sudo -n -u hysteria sh -c "+agentprovisioning.ShellQuote(script))
	return c.SafeError(err)
}
