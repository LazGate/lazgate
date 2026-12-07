package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"laz/internal/common/hostlock"
	contract "laz/internal/common/protocol/cascade"
)

type Runtime struct {
	Directory string
	// LockFD allows the installer to hold the same lock while replacing input files.
	LockFD int
	Run    func(context.Context, string) error
	Output io.Writer
	HTTP   *http.Client
	GeoURL string
}

func (r Runtime) root() string {
	if r.Directory != "" {
		return r.Directory
	}
	return Directory
}

func (r Runtime) locked(ctx context.Context, fn func() error) error {
	root := r.root()
	if root == Directory {
		release, err := hostlock.Acquire(ctx)
		if err != nil {
			return err
		}
		defer release()
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if r.LockFD > 0 {
		var actual, expected unix.Stat_t
		if err = unix.Fstat(r.LockFD, &actual); err != nil {
			return err
		}
		if err = unix.Fstat(int(f.Fd()), &expected); err != nil {
			return err
		}
		if actual.Dev != expected.Dev || actual.Ino != expected.Ino {
			return errors.New("inherited lock does not belong to cascade directory")
		}
		if err = unix.Flock(r.LockFD, unix.LOCK_EX|unix.LOCK_NB); err != nil {
			return err
		}
		return fn()
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return fn()
}

func (r Runtime) Collect(ctx context.Context) (path string, err error) {
	err = r.locked(ctx, func() error { path, err = r.collect(ctx); return err })
	return
}
func (r Runtime) transportOwner() string {
	return filepath.Join(r.root(), contract.TransportOwnerFile)
}

func (r Runtime) Update(ctx context.Context) (path string, err error) {
	err = r.locked(ctx, func() error {
		path, err = r.collect(ctx)
		if err != nil {
			return err
		}
		if err = r.apply(ctx, path); err != nil {
			return err
		}
		path = filepath.Join(r.root(), "conf.json")
		return nil
	})
	return
}
func (r Runtime) Apply(ctx context.Context, path string) error {
	return r.locked(ctx, func() error { return r.apply(ctx, path) })
}

func (r Runtime) collect(ctx context.Context) (string, error) {
	snapshot, err := r.geoSnapshot(ctx, nil)
	if err != nil {
		return "", err
	}
	return r.writeCandidate(snapshot)
}

func (r Runtime) writeCandidate(snapshot Snapshot) (string, error) {
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(r.root(), fmt.Sprintf("conf_%d.json", time.Now().UnixNano()))
	if _, err = os.Lstat(path); err == nil {
		return "", errors.New("candidate already exists")
	}
	if err = atomicWrite(path, append(data, '\n')); err != nil {
		return "", err
	}
	return path, nil
}

func atomicWrite(path string, data []byte) error {
	return atomicWriteMode(path, data, 0600)
}

func atomicWriteMode(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".cascade-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (r Runtime) run(ctx context.Context, script string) error {
	if r.Run != nil {
		return r.Run(ctx, script)
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-eu")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("routing commands failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if r.Output != nil && len(out) > 0 {
		_, _ = r.Output.Write(out)
	}
	return nil
}

func (r Runtime) CheckTransport(ctx context.Context) error {
	return r.locked(ctx, func() error {
		if _, _, err := loadSnapshot(filepath.Join(r.root(), "conf.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return r.run(ctx, "set -eu\n"+transportRulesScript(r.transportOwner())+"transport_check\n")
	})
}

func (r Runtime) RemoveTransport(ctx context.Context) error {
	return r.locked(ctx, func() error {
		return r.run(ctx, "set -eu\n"+transportRulesScript(r.transportOwner())+"transport_remove\n")
	})
}

// VerifyTransport is read-only so a dependent systemd service can run it
// during startup while its caller holds the host lock.
func (r Runtime) VerifyTransport(ctx context.Context) error {
	config, _, err := loadSnapshot(filepath.Join(r.root(), "conf.json"))
	if err != nil {
		return err
	}
	if len(config.Sources) == 0 {
		return errors.New("shared cascade transport is not configured; apply the host update")
	}
	return r.run(ctx, "set -eu\n"+transportRulesScript(r.transportOwner())+"transport_verify_rules\n"+verifyTransportHooks()+verifyTransportRouteScript())
}

func (r Runtime) apply(ctx context.Context, path string) error {
	current := filepath.Join(r.root(), "conf.json")
	candidate, data, err := loadSnapshot(path)
	if err != nil {
		return err
	}
	previous, old, err := loadSnapshot(current)
	hadPrevious := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot read last working configuration: %w", err)
	}
	guards := append([]LinuxSource{}, candidate.Sources...)
	for _, src := range previous.Sources {
		found := false
		for _, g := range guards {
			found = found || g.Name == src.Name
		}
		if !found {
			guards = append(guards, src)
		}
	}
	script, err := routingScript(candidate.Sources, nil, candidate.IPv6, guards, r.transportOwner(), r.root() == Directory)
	if err != nil {
		return err
	}
	if r.root() == Directory && len(candidate.Sources) > 0 {
		if err = r.run(ctx, "set -eu\n"+transportProducersScript(candidate.Sources)); err != nil {
			return fmt.Errorf("transport preflight failed before changing routing: %w", err)
		}
	}
	err = r.run(ctx, script)
	if err == nil {
		if filepath.Clean(path) == filepath.Clean(current) {
			return nil
		}
		err = atomicWrite(current, data)
		if err == nil {
			return nil
		}
	}
	// A cancelled update still restores the previous working state before returning.
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	// Promotion can fail after rename (for example during directory fsync).
	// Restore the last committed file even when kernel rollback also fails.
	if hadPrevious {
		if writeErr := atomicWrite(current, old); writeErr != nil {
			err = errors.Join(err, writeErr)
		}
	} else if removeErr := os.Remove(current); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		err = errors.Join(err, removeErr)
	}
	if hadPrevious {
		restore, _ := routingScript(previous.Sources, nil, previous.IPv6, guards, r.transportOwner(), r.root() == Directory)
		if r.root() == Directory && len(previous.Sources) > 0 {
			restore = "set -eu\n" + transportProducersScript(previous.Sources) + restore
		}
		if restoreErr := r.run(recovery, restore); restoreErr == nil {
			if writeErr := atomicWrite(current, old); writeErr == nil {
				return fmt.Errorf("apply failed; previous configuration restored: %w", err)
			} else {
				err = errors.Join(err, writeErr)
			}
		} else {
			err = errors.Join(err, fmt.Errorf("rollback failed: %w", restoreErr))
		}
	}
	guardErr := r.run(recovery, "set -eu\n"+guardScript(guards, true))
	if guardErr != nil {
		return errors.Join(err, fmt.Errorf("could not enforce traffic guard: %w", guardErr))
	}
	return fmt.Errorf("apply failed; traffic remains blocked: %w", err)
}
