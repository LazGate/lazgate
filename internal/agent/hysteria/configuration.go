package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/hysteria/native"
	digest "laz/internal/common/digest"
	"laz/internal/common/protocol"
	hy2config "laz/internal/common/protocol/hysteria/config"

	"laz/internal/common/util"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"time"
)

// localVPN serializes configuration (including rollback) and manual restart.
// Native commands within a locked scenario do not acquire this mutex again.
type localVPN struct {
	*native.Client
	mu sync.Mutex
}

type Reconciler struct {
	nodeID util.UUID
	vpn    *localVPN
}

func newConfiguration(nodeID util.UUID, vpn *localVPN) *Reconciler {
	return &Reconciler{nodeID: nodeID, vpn: vpn}
}
func (r *Reconciler) EditServerConfig(ctx context.Context, command *hysteriaproto.EditServerConfig) *commonproto.ServerConfigApplyResult {
	result := &commonproto.ServerConfigApplyResult{Status: "failed"}
	if command == nil {
		result.Status = "rejected"
		result.Error = "edit server config command is required"
		return result
	}
	result.NodeId = command.GetNodeId()
	result.DesiredRevision = command.GetRevision()
	var err error
	var port int
	if protocol.UUIDValue(command.GetNodeId()) != r.nodeID || command.GetRevision() == 0 || command.GetServerConfig() == nil || (r.vpn == nil || r.vpn.Client == nil) {
		err = errors.New("invalid Hysteria configuration command")
	} else {
		c := command.GetServerConfig()
		var idErr error
		id, idErr := protocol.OptionalFromProtoHash(c.GetMasqueradeFilesetId())
		if idErr != nil {
			err = idErr
		} else {
			port, err = r.vpn.ApplyConfiguration(ctx, Configuration{SettingsJSON: c.GetSettingsJson(), EndpointHost: c.GetEndpointHost(), MasqueradeFileSetID: id, MasqueradeArchive: c.GetMasqueradeArchive()})
		}
	}
	if err != nil {
		result.Error = err.Error()
		result.Failure = agentcommon.ConfigFailure(commonproto.ServerConfigFailure_VALIDATE, port, err)
		return result
	}
	result.Status = "applied"
	result.AppliedRevision = command.GetRevision()
	return result
}

type Configuration struct {
	SettingsJSON        []byte
	EndpointHost        string
	MasqueradeFileSetID digest.SHA256
	MasqueradeArchive   []byte
}

func (r *localVPN) ApplyConfiguration(ctx context.Context, config Configuration) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	phase := commonproto.ServerConfigFailure_VALIDATE
	var port int
	if err := r.apply(ctx, config, &phase, &port); err != nil {
		return port, agentcommon.ConfigPhaseError(agentcommon.ConfigFailure(phase, port, err).GetPhase(), err)
	}
	return port, nil
}
func (r *localVPN) apply(ctx context.Context, config Configuration, phase *commonproto.ServerConfigFailure_Phase, port *int) error {
	if r.Client.ConfigPath() == "" {
		return errors.New("invalid Hysteria configuration command")
	}
	c := hy2config.Defaults()
	d := json.NewDecoder(strings.NewReader(string(config.SettingsJSON)))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return err
	}
	if err := hy2config.Validate(c); err != nil {
		return err
	}
	*port = c.ListenPort
	domain := config.EndpointHost
	if !hy2config.Domain(domain) {
		return errors.New("invalid endpoint domain")
	}
	*phase = commonproto.ServerConfigFailure_READ_CURRENT
	original, err := r.Client.ReadConfiguration(ctx, false)
	if err != nil {
		return errors.New("cannot read Hysteria configuration")
	}
	backupErr := r.Client.ConfigurationBackupStatus()
	if backupErr == nil {
		original, err = r.Client.ReadConfiguration(ctx, true)
		if err != nil {
			return errors.New("cannot read pending rollback configuration")
		}
	}
	current, err := native.DecodeConfiguration(original)
	if err != nil {
		return err
	}
	managed, err := r.Client.ManagedWebPresent()
	if err != nil {
		return err
	}
	var previousRoute []byte
	if managed {
		managed, err = r.Client.ProbeWeb(ctx)
		if err != nil {
			return err
		}
		if managed {
			previousRoute, err = r.Client.BackupWeb(ctx, backupErr == nil)
			if err != nil {
				return err
			}
		}
	}
	previousDir := current.MasqueradeDirectory
	if !current.ACME {
		*phase = commonproto.ServerConfigFailure_TLS
		if err := r.Client.VerifyCertificate(ctx, current.CertificatePath, domain); err != nil {
			return err
		}
	}
	*phase = commonproto.ServerConfigFailure_PREPARE_FILES
	activeDir := ""
	id := config.MasqueradeFileSetID
	if !id.IsZero() {
		if c.Masquerade.Type != "file" {
			return errors.New("file set supplied for non-file masquerade")
		}
		activeDir, err = r.Client.StageMasquerade(ctx, id, config.MasqueradeArchive)
		if err != nil {
			return err
		}
		c.Masquerade.Dir = activeDir
	} else if len(config.MasqueradeArchive) > 0 {
		return errors.New("file set ID is required")
	}
	*phase = commonproto.ServerConfigFailure_VALIDATE
	raw, err := current.Render(c, domain, managed)
	if err != nil {
		return err
	}
	applyRoutes := func() error {
		if !managed {
			return nil
		}
		return r.Client.ApplyWeb(ctx, domain, c.Masquerade.Type != "off" && c.Masquerade.WebMode == "auto")
	}
	if string(raw) == string(original) && backupErr != nil {
		*phase = commonproto.ServerConfigFailure_VERIFY
		if err := applyRoutes(); err != nil {
			return err
		}
		if err := r.healthy(ctx); err != nil {
			if managed {
				rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if e := r.Client.RestoreWeb(rollbackCtx, previousRoute); e != nil {
					return fmt.Errorf("health check failed: %v; route rollback failed: %w", err, e)
				}
			}
			return err
		}
		if managed {
			err = r.Client.ClearWebBackup(ctx)
		}
		return err
	}
	*phase = commonproto.ServerConfigFailure_WRITE_CONFIG
	metadata, err := r.Client.ConfigurationMetadata()
	if err != nil {
		return err
	}
	write := func(ctx context.Context, content []byte) error {
		return r.Client.WriteConfiguration(ctx, content, metadata)
	}

	if backupErr != nil {
		if err = r.Client.BackupConfiguration(ctx); err != nil {
			return errors.New("cannot preserve rollback configuration")
		}
	}
	if err = write(ctx, raw); err != nil {
		return err
	}
	restart := func(ctx context.Context) error {
		if _, err := r.Client.Restart(ctx); err != nil {
			if errors.Is(err, syscall.EADDRINUSE) {
				return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_RESTART, syscall.EADDRINUSE)
			}
			return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_RESTART, fmt.Errorf("Hysteria restart failed: %w", err))
		}
		if err := r.healthy(ctx); err != nil {
			return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_VERIFY, err)
		}
		return nil
	}
	err = applyRoutes()
	if err == nil {
		err = restart(ctx)
	}
	if err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if e := write(rollbackCtx, original); e != nil {
			*phase = commonproto.ServerConfigFailure_RESTORE
			return fmt.Errorf("apply failed and configuration rollback failed: %w", e)
		}
		if managed {
			if e := r.Client.RestoreWeb(rollbackCtx, previousRoute); e != nil {
				*phase = commonproto.ServerConfigFailure_RESTORE
				return fmt.Errorf("apply failed: %v; route rollback failed: %w", err, e)
			}
		}
		if e := restart(rollbackCtx); e != nil {
			return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_RESTORE, fmt.Errorf("apply failed and service rollback failed: %w", e))
		}
		if e := r.Client.ClearConfigurationBackup(rollbackCtx); e != nil {
			return fmt.Errorf("cannot finalize configuration rollback: %w", e)
		}
		if managed {
			if e := r.Client.ClearWebBackup(rollbackCtx); e != nil {
				return e
			}
		}
		return fmt.Errorf("Hysteria did not become healthy; previous settings restored: %w", err)
	}
	if err = r.Client.ClearConfigurationBackup(ctx); err != nil {
		return errors.New("cannot finalize configuration apply")
	}
	if managed {
		if err = r.Client.ClearWebBackup(ctx); err != nil {
			return err
		}
	}
	if err := r.Client.CleanupMasquerade(ctx, activeDir, previousDir); err != nil {
		slog.Warn("masquerade file cleanup failed", "error", err)
	}
	return nil
}

func (r *localVPN) healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	stable := 0
	for ctx.Err() == nil {
		err := r.Client.CheckHealth(ctx)
		if err == nil {
			stable++
			if stable >= 3 {
				return nil
			}
		} else {
			stable = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return errors.New("Hysteria health check timed out")
}
