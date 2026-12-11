package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"laz/internal/common/atomicfile"
	"laz/internal/server/common/storageerrors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type BootstrapInviteStore interface {
	ListAdminIdentityProfilesChecked() ([]model.AdminIdentityProfile, error)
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
	if store == nil || create == nil {
		return BootstrapInvite{}, false, nil
	}
	profiles, err := store.ListAdminIdentityProfilesChecked()
	if err != nil || activeOwnerExists(profiles) {
		return BootstrapInvite{}, false, err
	}
	existing, err := store.FindActiveSystemOwnerInvite(time.Now().UTC())
	if err == nil {
		if _, err := store.RevokeAdminInvite(existing.ID); err != nil {
			return BootstrapInvite{}, false, err
		}
	} else if !errors.Is(err, storageerrors.ErrNotFound) {
		return BootstrapInvite{}, false, err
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
		_, writeErr := fmt.Fprintf(terminal, "Panel bootstrap owner invite: %s\nInvite code: %s\nExpires at: %s\n", invite.URL, invite.Code, invite.ExpiresAt.Format(time.RFC3339))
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
	return atomicfile.Replace(path, b, 0600)
}

func activeOwnerExists(items []model.AdminIdentityProfile) bool {
	for _, item := range items {
		if item.Identity.Status == model.StatusActive && item.Profile.Status == model.StatusActive && item.Profile.Role == model.AdminRoleOwner {
			return true
		}
	}
	return false
}
