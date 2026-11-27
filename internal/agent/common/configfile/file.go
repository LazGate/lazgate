// Package configfile provides privileged, atomic configuration file operations.
package configfile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

type Run func(context.Context, string, ...string) ([]byte, error)
type File struct {
	Path string
	Run  Run
}
type Metadata struct {
	Mode     os.FileMode
	UID, GID uint32
}

func (f File) BackupPath() string  { return f.Path + ".lazgate-settings-previous" }
func (f File) BackupStatus() error { _, err := os.Stat(f.BackupPath()); return err }
func (f File) Read(ctx context.Context, backup bool) ([]byte, error) {
	path := f.Path
	if backup {
		path = f.BackupPath()
	}
	return f.Run(ctx, "sudo", "cat", path)
}
func (f File) Backup(ctx context.Context) error {
	_, err := f.Run(ctx, "sudo", "cp", "-p", f.Path, f.BackupPath())
	return err
}
func (f File) ClearBackup(ctx context.Context) error {
	_, err := f.Run(ctx, "sudo", "rm", "-f", f.BackupPath())
	return err
}
func (f File) Metadata() (Metadata, error) {
	info, err := os.Stat(f.Path)
	if err != nil {
		return Metadata{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return Metadata{}, errors.New("cannot determine config ownership")
	}
	return Metadata{info.Mode().Perm(), stat.Uid, stat.Gid}, nil
}

// Write stages on the destination filesystem before rename. Callers serialize
// configuration changes; permissions and ownership survive apply and rollback.
func (f File) Write(ctx context.Context, content []byte, metadata Metadata) error {
	tmp, err := os.CreateTemp("", "laz-settings-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	staged := filepath.Join(filepath.Dir(f.Path), ".lazgate-config-pending")
	if _, err = f.Run(ctx, "sudo", "install", "-m", fmt.Sprintf("%o", metadata.Mode), "-o", fmt.Sprint(metadata.UID), "-g", fmt.Sprint(metadata.GID), name, staged); err != nil {
		return errors.New("cannot stage VPN configuration")
	}
	if _, err = f.Run(ctx, "sudo", "mv", "-f", staged, f.Path); err != nil {
		return errors.New("cannot replace VPN configuration")
	}
	return nil
}
