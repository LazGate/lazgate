package hysteria

import (
	"context"
	"fmt"
	"net"
	"strings"

	"golang.org/x/crypto/ssh"

	digest "laz/internal/common/digest"
	hy2web "laz/internal/common/managedweb"
	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
)

type InstallInput struct {
	ManagedCertificate  bool                               `json:"managed_certificate,omitempty"`
	OutgoingIPv6        agentprovisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	DDNS                *ddns.Installation                 `json:"ddns,omitempty"`
	FileSetID           digest.SHA256                      `json:"file_set_id"`
	Settings            *hy2config.Config                  `json:"settings,omitempty"`
	SSHHost             string                             `json:"ssh_host"`
	SSHPort             int                                `json:"ssh_port"`
	NodeName            string                             `json:"node_name"`
	Region              string                             `json:"region"`
	PublicDomain        string                             `json:"public_domain"`
	HysteriaPort        int                                `json:"hysteria_port"`
	MasqueradeURL       string                             `json:"masquerade_url"`
	InstallVersion      string                             `json:"install_version"`
	ACMEEmail           string                             `json:"acme_email"`
	ObfsEnabled         bool                               `json:"obfs_enabled"`
	ObfsType            string                             `json:"obfs_type"`
	TrafficStatsEnabled bool                               `json:"traffic_stats_enabled"`
	TrafficStatsListen  string                             `json:"traffic_stats_listen"`
	ServerURL           string                             `json:"server_url"`
	AgentGRPCTarget     string                             `json:"agent_grpc_target"`
	AgentDownloadBase   string                             `json:"agent_download_base"`
}

func (r *runner) VerifyDomainResolves() error {
	ips, err := net.LookupHost(r.Input.PublicDomain)
	if err != nil {
		return fmt.Errorf("public domain does not resolve: %w", err)
	}
	target := net.ParseIP(r.Input.SSHHost)
	if target == nil {
		return nil
	}
	for _, ip := range ips {
		if net.ParseIP(ip).Equal(target) {
			return nil
		}
	}
	return fmt.Errorf("public domain resolves to %s, not %s", strings.Join(ips, ", "), target)
}

func (r *runner) AgentConfig(nodeID util.UUID, installationID util.UUID, agentType string, serviceName string, statsSecret string) (string, error) {
	config := fmt.Sprintf(`node_id: %q
installation_id: %q
agent_type: %q
server_url: %q
agent_grpc_target: %q
state_path:
transport_path: "/var/lib/lazgate-hysteria-agent/transport.db"
mtls:
  ca_file: "/etc/lazgate-hysteria-agent/server-ca.crt"
  cert_file: "/etc/lazgate-hysteria-agent/node.crt"
  key_file: "/etc/lazgate-hysteria-agent/node.key"
hysteria2:
  auth_listen: "127.0.0.1:28262"
  stats_url: %q
  stats_secret: %q
  service_name: %q
  config_path: "/etc/hysteria/config.yaml"
sync:
  auth_sync_interval_seconds: 30
  reconnect_min_backoff_seconds: 1
  reconnect_max_backoff_seconds: 300
`, nodeID, installationID, agentType, r.Input.ServerURL, r.Input.AgentGRPCTarget, "http://"+r.Input.TrafficStatsListen, statsSecret, serviceName)
	settings, err := agentprovisioning.PrepareAgentSettings(r.installer.store, installationID)
	if err != nil {
		return "", err
	}
	return agentprovisioning.WithAgentSettings(config, settings)
}

func resolvedHysteriaMasquerade(m hy2config.Masquerade, shared bool) hy2config.Masquerade {
	if shared && m.WebMode == "auto" {
		m.WebMode = "manual"
		m.ListenHTTP, m.ListenHTTPS, m.ForceHTTPS = hy2web.HTTPAddress, "", false
	}
	return m
}

func checkHysteriaACMEPort(shared bool, inventory []native.TCPListener) error {
	address := ":80"
	if shared {
		address = hy2web.ACMEAddress
	}
	return checkHysteriaWebPorts(hy2config.Masquerade{Type: "string", WebMode: "manual", ListenHTTP: address}, inventory)
}

// checkHysteriaWebPorts checks the VPS after SSH access is established.
func checkHysteriaWebPorts(m hy2config.Masquerade, inventory []native.TCPListener) error {
	httpAddress, httpsAddress, _ := m.WebListeners()
	for _, requested := range []string{httpAddress, httpsAddress} {
		if requested == "" {
			continue
		}
		for _, listener := range inventory {
			if listener.Overlaps(requested) {
				return fmt.Errorf("TCP-адрес %s уже занят. Автонастройка поддерживает только Caddy, установленный LazGate; проверьте занятой порт или выберите другой адрес", requested)
			}
		}
	}
	return nil
}

func (r *runner) prepareWeb(ctx context.Context, conn *ssh.Client) error {
	shared, err := r.Client.ProbeWeb(ctx, conn)
	if err != nil {
		return err
	}
	r.SharedCaddy = shared
	if shared {
		return r.Client.PrepareWeb(ctx, conn)
	}
	return nil
}
func (r *runner) preflightCommands(ctx context.Context, conn *ssh.Client) error {
	if err := r.Client.CheckHost(ctx, conn); err != nil {
		return err
	}
	if r.Input.DDNS == nil {
		if err := r.VerifyDomainResolves(); err != nil {
			return r.SafeError(err)
		}
	}
	if err := r.prepareWeb(ctx, conn); err != nil {

		return r.SafeError(err)
	}
	if err := r.Client.CheckUDPPort(ctx, conn, r.Input.HysteriaPort); err != nil {
		return err
	}
	inventory, err := r.Client.TCPListeners(ctx, conn)
	if err == nil {
		err = checkHysteriaACMEPort(r.SharedCaddy, inventory)
	}
	if err != nil {

		return r.SafeError(err)
	}
	if r.Input.Settings != nil && r.Input.Settings.Masquerade.Type != "off" {
		m := resolvedHysteriaMasquerade(r.Input.Settings.Masquerade, r.SharedCaddy)
		err = checkHysteriaWebPorts(m, inventory)
		if err != nil {

			return r.SafeError(err)
		}
	}

	return nil
}

func (r *runner) writeConfiguration(ctx context.Context, conn *ssh.Client, obfsPassword, statsSecret string, prepareSharedHTTPS func() error) (string, error) {
	if err := r.prepareWeb(ctx, conn); err != nil {
		return "", r.SafeError(err)
	}
	service, err := r.Client.DetectService(ctx, conn)
	if err != nil {
		return "", r.SafeError(err)
	}
	config, err := native.RenderConfiguration(native.ConfigurationOptions{
		ManagedCertificate: r.Input.ManagedCertificate, Settings: r.Input.Settings, PublicDomain: r.Input.PublicDomain, ListenPort: r.Input.HysteriaPort,
		ACMEEmail: r.Input.ACMEEmail, ObfsEnabled: r.Input.ObfsEnabled, ObfsType: r.Input.ObfsType,
		ObfsPassword: obfsPassword, MasqueradeURL: r.Input.MasqueradeURL,
		TrafficStatsEnabled: r.Input.TrafficStatsEnabled, TrafficStatsListen: r.Input.TrafficStatsListen,
		StatsSecret: statsSecret, SharedCaddy: r.SharedCaddy,
	})
	if err != nil {
		return "", err
	}
	if err := r.Client.WriteConfig(ctx, conn, config); err != nil {
		return "", err
	}
	if r.SharedCaddy {
		if err := prepareSharedHTTPS(); err != nil {
			return "", err
		}
		proxy := r.Input.Settings == nil || (r.Input.Settings.Masquerade.Type != "off" && r.Input.Settings.Masquerade.WebMode == "auto")
		if err := r.Client.ApplyWeb(ctx, conn, r.Input.PublicDomain, proxy); err != nil {
			return "", r.SafeError(err)
		}
	}
	return service, nil
}
func (r *runner) readSettings(ctx context.Context, conn *ssh.Client) (hy2config.Config, error) {
	settings, err := r.Client.ReadSettings(ctx, conn)
	if err != nil {
		return settings, err
	}
	if r.SharedCaddy {
		settings.Masquerade.WebMode = "auto"
		settings.Masquerade.ListenHTTP = ""
		settings.Masquerade.ListenHTTPS = ""
		settings.Masquerade.ForceHTTPS = false
	}
	return settings, nil
}
func (r *runner) installAgentCommand(ctx context.Context, conn *ssh.Client, nodeID, installationID util.UUID, agentType, serviceName, statsSecret string, certs agentprovisioning.MTLSFiles) error {
	config, err := r.AgentConfig(nodeID, installationID, agentType, serviceName, statsSecret)
	if err != nil {
		return err
	}
	return r.Client.InstallAgent(ctx, conn, agentprovisioning.AgentInstallScriptInput{AgentDownloadBase: r.Input.AgentDownloadBase, AgentConfig: config, CAPEM: certs.CAPEM, ServerCAPEM: r.ServerCAPEM, NodeCertPEM: certs.NodeCertPEM, NodeKeyPEM: certs.NodeKeyPEM})
}
