package config

import (
	"errors"
	"path/filepath"

	agentcommon "laz/internal/agent/common"
)

const (
	AgentType        = "shoes"
	AuthSocket       = "/run/lazgate-shoes-agent/auth.sock"
	ManagementSocket = "/run/shoes/management.sock"
	ConfigPath       = "/etc/shoes/config.yaml"
	ServiceName      = "shoes.service"
)

type Config struct {
	agentcommon.Config `yaml:",inline" json:",inline"`
	Shoes              Settings `yaml:"shoes" json:"shoes"`
}
type Settings struct {
	AuthSocket       string `yaml:"auth_socket" json:"auth_socket"`
	ManagementSocket string `yaml:"management_socket" json:"management_socket"`
	ConfigPath       string `yaml:"config_path" json:"config_path"`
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
	c.Config = agentcommon.WithCommonDefaults(c.Config)
	if c.Shoes.AuthSocket == "" {
		c.Shoes.AuthSocket = AuthSocket
	}
	if c.Shoes.ManagementSocket == "" {
		c.Shoes.ManagementSocket = ManagementSocket
	}
	if c.Shoes.ConfigPath == "" {
		c.Shoes.ConfigPath = ConfigPath
	}
	return c
}
func Validate(c Config) error {
	if err := agentcommon.ValidateCommon(c.Config); err != nil {
		return err
	}
	if c.AgentType != AgentType {
		return errors.New("invalid Shoes agent type")
	}
	paths := map[string]bool{}
	for _, p := range []string{c.Shoes.AuthSocket, c.Shoes.ManagementSocket, c.Shoes.ConfigPath} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || paths[p] || p == "/" {
			return errors.New("invalid Shoes service path")
		}
		paths[p] = true
	}
	return nil
}
