package native

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type stateFileKind uint8

const (
	snapshotFile stateFileKind = iota
	firewallFile
)

// writeStateFile preserves each existing durability contract: both kinds fsync
// file contents before rename; native snapshots additionally fsync the directory.
func writeStateFile(path string, raw []byte, kind stateFileKind) error {
	prefix := ".geoip-"
	if kind == snapshotFile {
		prefix = ".awg-snapshot-*"
	}
	contextual := func(action string, err error) error {
		if err != nil && kind == snapshotFile {
			return fmt.Errorf("%s native AWG snapshot: %w", action, err)
		}
		return err
	}
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, prefix)
	if err != nil {
		return contextual("create", err)
	}
	name := file.Name()
	defer os.Remove(name)
	defer file.Close()
	fail := func(action string, err error) error {
		if kind == snapshotFile {
			return contextual(action, err)
		}
		return errors.Join(err, file.Close())
	}
	if _, err = file.Write(raw); err != nil {
		return fail("write", err)
	}
	if err = file.Sync(); err != nil {
		return fail("sync", err)
	}
	if err = file.Close(); err != nil {
		return contextual("close", err)
	}
	if err = os.Rename(name, path); err != nil {
		return contextual("replace", err)
	}
	if kind == firewallFile {
		return nil
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
