package amnezia

import (
	"context"
	"errors"
	"os"
)

func (f *localVPN) Restore(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.restore(ctx)
}
func (f *localVPN) restore(ctx context.Context) error {
	if !f.SnapshotEnabled() {
		return nil
	}
	cfg, err := f.ReadSnapshot()
	if errors.Is(err, os.ErrNotExist) {
		if err := f.SeedSnapshot(ctx); err != nil {
			return err
		}
		cfg, err = f.ReadSnapshot()
	}
	if err != nil {
		return err
	}
	if err := f.ApplySnapshot(ctx, cfg); err != nil {
		return err
	}
	return f.SaveBootConfiguration(ctx)
}
