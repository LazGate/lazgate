package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type BootstrapInviteStore interface {
	ListAdminIdentityProfiles() []model.AdminIdentityProfile
	FindActiveSystemOwnerInvite(now time.Time) (model.AdminInvite, error)
	RevokeAdminInvite(inviteID util.UUID) (model.AdminInvite, error)
}

type BootstrapInviteCreator func(role model.AdminRole, ttl time.Duration, note string, invitedByID util.UUID, invitedByLogin string) (BootstrapInvite, error)

type BootstrapInvite struct {
	ID        util.UUID
	URL       string
	Code      string
	ExpiresAt time.Time
}

func EnsureBootstrapOwnerInvite(store BootstrapInviteStore, create BootstrapInviteCreator) (BootstrapInvite, bool, error) {
	if store == nil || create == nil || activeOwnerExists(store.ListAdminIdentityProfiles()) {
		return BootstrapInvite{}, false, nil
	}
	if existing, err := store.FindActiveSystemOwnerInvite(time.Now().UTC()); err == nil {
		_, _ = store.RevokeAdminInvite(existing.ID)
	}
	invite, err := create(model.AdminRoleOwner, 24*time.Hour, "bootstrap owner invite", util.UUID{}, "system")
	if err != nil {
		return BootstrapInvite{}, false, err
	}
	return invite, true, nil
}

func LogBootstrapOwnerInvite(invite BootstrapInvite, logger *slog.Logger) {
	displayBootstrapOwnerInvite(invite, logger, os.Getenv("LAZ_BOOTSTRAP_INVITE_FILE"), filepath.Join("data", "bootstrap-invite.json"), func() (io.WriteCloser, error) {
		return os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	})
}

func displayBootstrapOwnerInvite(invite BootstrapInvite, logger *slog.Logger, exportPath, fallbackPath string, openTerminal func() (io.WriteCloser, error)) {
	if logger == nil {
		logger = slog.Default()
	}
	if exportPath != "" {
		// Preserve the explicit export contract used by deployment tooling.
		if err := exportBootstrapInvite(invite, exportPath); err != nil {
			logger.Error("cannot export bootstrap invitation")
		} else {
			logger.Info("bootstrap invitation exported to protected file")
		}
		return
	}
	if terminal, err := openTerminal(); err == nil {
		_, writeErr := fmt.Fprintf(terminal, "LazGate bootstrap owner invite: %s\nInvite code: %s\nExpires at: %s\n", invite.URL, invite.Code, invite.ExpiresAt.Format(time.RFC3339))
		closeErr := terminal.Close()
		if writeErr == nil && closeErr == nil {
			return
		}
	}
	path, err := filepath.Abs(fallbackPath)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0700)
	}
	if err == nil {
		err = exportBootstrapInvite(invite, path)
	}
	if err != nil {
		logger.Error("cannot export bootstrap invitation to protected file")
		return
	}
	logger.Info("bootstrap invitation saved to protected file", "path", path)
}

func exportBootstrapInvite(invite BootstrapInvite, path string) error {
	b, err := json.Marshal(invite)
	if err != nil {
		return err
	}
	// CreateTemp uses 0600. Atomic replacement preserves restrictive permissions
	// even when replacing an older, more permissive file or a symlink.
	f, err := os.CreateTemp(filepath.Dir(path), ".bootstrap-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func activeOwnerExists(items []model.AdminIdentityProfile) bool {
	for _, item := range items {
		if item.Identity.Status == model.StatusActive && item.Profile.Status == model.StatusActive && item.Profile.Role == model.AdminRoleOwner {
			return true
		}
	}
	return false
}
