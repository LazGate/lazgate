package configfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

var ErrRestore = errors.New("configuration rollback failed")

// Apply retains a durable backup until the replacement is healthy. Validation
// operates on a separate file, before the active file is touched. A cancelled
// command still attempts rollback with its own bounded context.
func (f File) Apply(ctx context.Context, content []byte, validate func(context.Context, string) error, restart func(context.Context) error, healthy func(context.Context) error) error {
	original, err := f.Read(ctx, false)
	if err != nil {
		return fmt.Errorf("read current configuration: %w", err)
	}
	backupErr := f.BackupStatus()
	if backupErr != nil && !errors.Is(backupErr, os.ErrNotExist) {
		return fmt.Errorf("inspect rollback configuration: %w", backupErr)
	}
	if backupErr == nil {
		original, err = f.Read(ctx, true)
		if err != nil {
			return fmt.Errorf("read rollback configuration: %w", err)
		}
	}
	metadata, err := f.Metadata()
	if err != nil {
		return err
	}
	// Adapters with a typed renderer can validate in memory. Avoid an
	// extra privileged write (including on the unchanged-file path).
	if validate != nil {
		staged := File{Path: f.Path + ".lazgate-check", Run: f.Run}
		if err = staged.Write(ctx, content, metadata); err != nil {
			return err
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = f.Run(cleanup, "sudo", "rm", "-f", staged.Path)
		}()
		if err = validate(ctx, staged.Path); err != nil {
			return fmt.Errorf("validate configuration: %w", err)
		}
	}
	if backupErr != nil && bytes.Equal(original, content) {
		return healthy(ctx)
	}
	if backupErr != nil {
		if err = f.Backup(ctx); err != nil {
			return fmt.Errorf("preserve rollback configuration: %w", err)
		}
	}
	err = f.Write(ctx, content, metadata)
	if err == nil {
		err = restart(ctx)
	}
	if err == nil {
		err = healthy(ctx)
	}
	if err != nil {
		rollback, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if restoreErr := f.Write(rollback, original, metadata); restoreErr != nil {
			return fmt.Errorf("%w: apply failed: %v; restore configuration: %v", ErrRestore, err, restoreErr)
		}
		if restoreErr := restart(rollback); restoreErr != nil {
			return fmt.Errorf("%w: apply failed: %v; restart previous configuration: %v", ErrRestore, err, restoreErr)
		}
		if restoreErr := healthy(rollback); restoreErr != nil {
			return fmt.Errorf("%w: apply failed: %v; previous configuration health check: %v", ErrRestore, err, restoreErr)
		}
		if restoreErr := f.ClearBackup(rollback); restoreErr != nil {
			return fmt.Errorf("apply failed: %v; finalize rollback: %w", err, restoreErr)
		}
		return fmt.Errorf("previous configuration restored: %w", err)
	}
	return f.ClearBackup(ctx)
}
