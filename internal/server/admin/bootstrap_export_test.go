package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBootstrapFileExportDoesNotLogSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invite.json")
	t.Setenv("LAZ_BOOTSTRAP_INVITE_FILE", path)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	invite := BootstrapInvite{ID: util.New(), URL: "https://example.test/register", Code: "private-invitation-code", ExpiresAt: time.Now().UTC()}
	LogBootstrapOwnerInvite(invite, logger)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got BootstrapInvite
	if err = json.Unmarshal(b, &got); err != nil || got.Code != invite.Code {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	if strings.Contains(logs.String(), invite.Code) || strings.Contains(logs.String(), invite.URL) {
		t.Fatal("secret in log")
	}
	invite.Code = "replacement-invitation"
	LogBootstrapOwnerInvite(invite, logger)
	b, _ = os.ReadFile(path)
	if !bytes.Contains(b, []byte(invite.Code)) {
		t.Fatal("export not refreshed")
	}
}

type bootstrapTestTerminal struct {
	bytes.Buffer
	failWrite bool
	closed    bool
}

func (t *bootstrapTestTerminal) Write(p []byte) (int, error) {
	if t.failWrite {
		return 0, io.ErrClosedPipe
	}
	return t.Buffer.Write(p)
}

func (t *bootstrapTestTerminal) Close() error {
	t.closed = true
	return nil
}

func TestBootstrapTerminalAndFallback(t *testing.T) {
	for _, mode := range []string{"terminal", "no terminal", "write failure", "explicit export", "export failure"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "data", "invite.json")
			explicit := ""
			if mode == "explicit export" {
				path = filepath.Join(dir, "explicit.json")
				explicit = path
			}
			if mode == "export failure" {
				if err := os.WriteFile(filepath.Dir(path), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			invite := BootstrapInvite{ID: util.New(), URL: "https://example.test/register?token=private-token", Code: "private-code", ExpiresAt: time.Now().UTC()}
			var logs bytes.Buffer
			terminal := &bootstrapTestTerminal{failWrite: mode == "write failure"}
			opened := false
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			displayBootstrapOwnerInvite(invite, logger, explicit, path, func() (io.WriteCloser, error) {
				opened = true
				if mode == "no terminal" || mode == "export failure" {
					return nil, errors.New("no controlling terminal")
				}
				return terminal, nil
			})
			for _, secret := range []string{invite.URL, invite.Code} {
				if strings.Contains(logs.String(), secret) {
					t.Fatal("invitation leaked into logs")
				}
			}
			if mode == "terminal" {
				if !terminal.closed || !strings.Contains(terminal.String(), invite.URL) || !strings.Contains(terminal.String(), invite.Code) {
					t.Fatal("invitation not displayed in terminal")
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("unexpected fallback file")
				}
				return
			}
			if mode == "export failure" {
				if !strings.Contains(logs.String(), "cannot export") {
					t.Fatal("export failure not reported")
				}
				return
			}
			if mode == "explicit export" && opened {
				t.Fatal("explicit installer export must not open terminal")
			}
			if mode == "write failure" && !terminal.closed {
				t.Fatal("terminal not closed on failure")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var got BootstrapInvite
			if err := json.Unmarshal(data, &got); err != nil || got.URL != invite.URL || got.Code != invite.Code {
				t.Fatal("incorrect fallback invitation")
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("fallback file not protected")
			}
			if mode != "explicit export" && !strings.Contains(logs.String(), path) {
				t.Fatal("fallback path not logged")
			}
		})
	}
}

type unavailableBootstrapStore struct {
	profiles, lookup, revoke error
}

func (s unavailableBootstrapStore) ListAdminIdentityProfilesChecked() ([]model.AdminIdentityProfile, error) {
	return nil, s.profiles
}
func (s unavailableBootstrapStore) FindActiveSystemOwnerInvite(time.Time) (model.AdminInvite, error) {
	return model.AdminInvite{}, s.lookup
}
func (s unavailableBootstrapStore) RevokeAdminInvite(util.UUID) (model.AdminInvite, error) {
	return model.AdminInvite{}, s.revoke
}

func TestBootstrapRequiresSuccessfulOwnershipChecks(t *testing.T) {
	failure := errors.New("storage unavailable")
	for _, st := range []unavailableBootstrapStore{{profiles: failure}, {lookup: failure}, {revoke: failure}} {
		_, created, err := EnsureBootstrapOwnerInvite(st, func(model.AdminRole, time.Duration, string, util.UUID, string) (BootstrapInvite, error) {
			t.Fatal("issued owner invitation after a storage failure")
			return BootstrapInvite{}, nil
		})
		if created || !errors.Is(err, failure) {
			t.Fatalf("created=%v err=%v", created, err)
		}
	}
}
