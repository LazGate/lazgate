package native

import (
	"context"
	"errors"
	"laz/internal/common/util"
	agentprovisioning "laz/internal/server/agent/provisioning"

	"golang.org/x/crypto/ssh"
	yaml "gopkg.in/yaml.v3"
)

func (c *Client) StartService(ctx context.Context, conn *ssh.Client, serviceName string) error {

	if _, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Enable and start Hysteria2"), conn, "sudo systemctl daemon-reload && sudo systemctl enable "+util.ShellQuote(serviceName)+" && sudo systemctl start "+util.ShellQuote(serviceName)); err != nil {

		return c.SafeError(err)
	}

	return nil
}

func (c *Client) CheckService(ctx context.Context, conn *ssh.Client, serviceName string, statsEnabled bool, statsListen string) error {

	script := "sudo systemctl is-active --quiet " + util.ShellQuote(serviceName) + " && sudo -n test -s /etc/hysteria/config.yaml && hysteria version >/dev/null 2>&1"
	_, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Check the service, configuration and Hysteria2 binary"), conn, script)
	if err != nil || !statsEnabled {
		return err
	}
	raw, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Check the traffic statistics listener"), conn, "sudo cat "+util.ShellQuote(ConfigPath))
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
	return c.runSSH(agentprovisioning.WithActionName(ctx, "Read Hysteria2 service logs"), conn, "sudo journalctl -u "+util.ShellQuote(serviceName)+" -n 40 --no-pager")
}

func (c *Client) DetectService(ctx context.Context, conn *ssh.Client) (string, error) {
	for _, name := range []string{"hysteria-server", "hysteria"} {
		if _, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Locate the Hysteria2 systemd unit"), conn, "systemctl cat "+util.ShellQuote(name)+" >/dev/null 2>&1"); err == nil {
			return name, nil
		}
	}
	return "hysteria-server", nil
}

func (c *Client) CheckManagedCertificate(ctx context.Context, conn *ssh.Client, domain string) error {
	script := `set -eu
openssl x509 -in /etc/hysteria/certs/server.crt -noout -checkend 0 -checkhost ` + util.ShellQuote(domain) + `
cert=$(openssl x509 -in /etc/hysteria/certs/server.crt -pubkey -noout | sha256sum)
key=$(openssl pkey -in /etc/hysteria/certs/server.key -pubout | sha256sum)
test "$cert" = "$key"
`
	_, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Verify certificate validity, domain and key"), conn, agentprovisioning.ShellInput("sudo -n -u hysteria sh -s", script))
	return c.SafeError(err)
}
