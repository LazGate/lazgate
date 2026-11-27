package native

import (
	"context"
	"laz/internal/agent/common/configfile"
)

func (c *Client) configurationFile() configfile.File {
	return configfile.File{Path: c.options.ConfigPath, Run: c.run}
}
func (c *Client) ConfigPath() string               { return c.options.ConfigPath }
func (c *Client) ConfigurationBackupStatus() error { return c.configurationFile().BackupStatus() }
func (c *Client) ReadConfiguration(ctx context.Context, backup bool) ([]byte, error) {
	return c.configurationFile().Read(ctx, backup)
}
func (c *Client) BackupConfiguration(ctx context.Context) error {
	return c.configurationFile().Backup(ctx)
}
func (c *Client) ClearConfigurationBackup(ctx context.Context) error {
	return c.configurationFile().ClearBackup(ctx)
}

type ConfigurationMetadata = configfile.Metadata

func (c *Client) ConfigurationMetadata() (ConfigurationMetadata, error) {
	return c.configurationFile().Metadata()
}
func (c *Client) WriteConfiguration(ctx context.Context, content []byte, metadata ConfigurationMetadata) error {
	return c.configurationFile().Write(ctx, content, metadata)
}
