package common

import "time"

// NewProcessorConfig maps shared agent settings to processor intervals.
func NewProcessorConfig(cfg Config, serviceName, version, protocolVersion string) ProcessorConfig {
	return ProcessorConfig{
		ServiceName:            serviceName,
		AgentSettings:          cfg.AgentSettings.Value,
		Identity:               cfg.Identity(),
		AgentVersion:           version,
		ProtocolVersion:        protocolVersion,
		CredentialSyncInterval: time.Duration(cfg.Sync.AuthSyncIntervalSeconds) * time.Second,
		ReconnectMinBackoff:    time.Duration(cfg.Sync.ReconnectMinBackoffSeconds) * time.Second,
		ReconnectMaxBackoff:    time.Duration(cfg.Sync.ReconnectMaxBackoffSeconds) * time.Second,
	}
}
