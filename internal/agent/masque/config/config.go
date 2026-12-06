package config

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	agentcommon "laz/internal/agent/common"
	masqueconfig "laz/internal/common/protocol/masque/config"
)

const AgentType = "masque"

type Config struct {
	agentcommon.Config `yaml:",inline" json:",inline"`
	Masque             Masque `yaml:"masque" json:"masque"`
}
type Masque struct {
	AuthListen      string `yaml:"auth_listen" json:"auth_listen"`
	StatsURL        string `yaml:"stats_url" json:"stats_url"`
	ServiceName     string `yaml:"service_name" json:"service_name"`
	ConfigPath      string `yaml:"config_path" json:"config_path"`
	BinaryPath      string `yaml:"binary_path" json:"binary_path"`
	HealthAddress   string `yaml:"health_address" json:"health_address"`
	CertificatePath string `yaml:"certificate_path" json:"certificate_path"`
	PrivateKeyPath  string `yaml:"private_key_path" json:"private_key_path"`
	ClientCAPath    string `yaml:"client_ca_path" json:"client_ca_path"`
	BindIPv6        bool   `yaml:"bind_ipv6" json:"bind_ipv6"`
}

func LoadFile(path string) (Config, error) {
	var c Config
	if err := agentcommon.LoadYAMLFile(path, &c); err != nil {
		return c, err
	}
	c = WithDefaults(c)
	return c, Validate(c)
}
func WithDefaults(c Config) Config {
	if c.AgentType == "" {
		c.AgentType = AgentType
	}
	if c.StatePath == "" {
		c.StatePath = "/var/lib/lazgate-masque-agent/state.db"
	}
	c.Config = agentcommon.WithCommonDefaults(c.Config)
	if c.Masque.AuthListen == "" {
		c.Masque.AuthListen = masqueconfig.DefaultAuthorizationAddress
	}
	if c.Masque.StatsURL == "" {
		c.Masque.StatsURL = "http://127.0.0.1:9091"
	}
	if c.Masque.ServiceName == "" {
		c.Masque.ServiceName = "laz-masque"
	}
	if c.Masque.ConfigPath == "" {
		c.Masque.ConfigPath = "/etc/masque/masque.toml"
	}
	if c.Masque.BinaryPath == "" {
		c.Masque.BinaryPath = "/usr/local/bin/laz-masque-server"
	}
	if c.Masque.HealthAddress == "" {
		c.Masque.HealthAddress = "127.0.0.1:9090"
	}
	if c.Masque.CertificatePath == "" {
		c.Masque.CertificatePath = "/etc/masque/certs/server.crt"
	}
	if c.Masque.PrivateKeyPath == "" {
		c.Masque.PrivateKeyPath = "/etc/masque/certs/server.key"
	}
	if c.Masque.ClientCAPath == "" {
		c.Masque.ClientCAPath = "/etc/masque/certs/client-ca.pem"
	}
	return c
}
func Validate(c Config) error {
	if err := agentcommon.ValidateCommon(c.Config); err != nil {
		return err
	}
	if c.AgentType != AgentType {
		return errors.New("agent_type must be masque")
	}
	if !loopback(c.Masque.AuthListen) {
		return errors.New("masque.auth_listen must be a loopback IP and nonzero port")
	}
	if !loopback(c.Masque.HealthAddress) {
		return errors.New("masque.health_address must be a loopback IP and nonzero port")
	}
	for _, path := range []string{c.Masque.ConfigPath, c.Masque.BinaryPath, c.Masque.CertificatePath, c.Masque.PrivateKeyPath, c.Masque.ClientCAPath} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "\x00\r\n") {
			return errors.New("MASQUE paths must be absolute and clean")
		}
	}
	u, err := url.Parse(c.Masque.StatsURL)
	if err != nil || u.Scheme != "http" || !loopback(u.Host) || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("masque.stats_url must be a loopback HTTP origin with an explicit port")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]*$`).MatchString(c.Masque.ServiceName) || strings.Contains(c.Masque.ServiceName, "..") {
		return errors.New("invalid masque.service_name")
	}
	if c.Runtime.LogLines < 1 || c.Runtime.LogLines > 1000 {
		return errors.New("runtime.log_lines must be between 1 and 1000")
	}
	return nil
}
func loopback(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	n, e := strconv.Atoi(port)
	return err == nil && ip.Zone() == "" && ip.IsLoopback() && e == nil && n > 0 && n <= 65535
}
