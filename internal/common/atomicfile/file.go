// Package atomicfile publishes complete local files by same-directory rename.
package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Replace syncs the contents before publication. Readers see either version.
func Replace(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Write additionally syncs the directory entry for recovery after a reboot.
// A directory sync error can occur after the new file is already visible.
func Write(path string, data []byte, mode os.FileMode) error {
	if err := Replace(path, data, mode); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func WritePrivate(path string, data []byte) error { return Write(path, data, 0600) }
