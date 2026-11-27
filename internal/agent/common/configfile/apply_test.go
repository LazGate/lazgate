package configfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testFile(t *testing.T) File {
	t.Helper()
	f := File{Path: filepath.Join(t.TempDir(), "vpn.conf")}
	if err := os.WriteFile(f.Path, []byte("original"), 0640); err != nil {
		t.Fatal(err)
	}
	f.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if name != "sudo" {
			t.Fatalf("unexpected command: %s", name)
		}
		switch args[0] {
		case "cat":
			return os.ReadFile(args[1])
		case "cp", "install":
			raw, err := os.ReadFile(args[len(args)-2])
			if err != nil {
				return nil, err
			}
			return nil, os.WriteFile(args[len(args)-1], raw, 0640)
		case "mv":
			return nil, os.Rename(args[len(args)-2], args[len(args)-1])
		case "rm":
			err := os.Remove(args[len(args)-1])
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
			return nil, err
		default:
			t.Fatalf("unexpected command: %v", args)
		}
		return nil, nil
	}
	return f
}

func TestApplySuccessAndNoChange(t *testing.T) {
	f := testFile(t)
	ctx := context.Background()
	restarts := 0
	validate := func(_ context.Context, path string) error {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(raw) != "new" {
			t.Fatal("wrong staged data")
		}
		current, _ := os.ReadFile(f.Path)
		if restarts == 0 && string(current) != "original" {
			t.Fatal("active file changed before validation")
		}
		return nil
	}
	restart := func(context.Context) error { restarts++; return nil }
	healthy := func(context.Context) error { return nil }
	if err := f.Apply(ctx, []byte("new"), validate, restart, healthy); err != nil {
		t.Fatal(err)
	}
	if restarts != 1 {
		t.Fatal(restarts)
	}
	if !errors.Is(f.BackupStatus(), os.ErrNotExist) {
		t.Fatal("backup retained after success")
	}
	if err := f.Apply(ctx, []byte("new"), validate, restart, healthy); err != nil {
		t.Fatal(err)
	}
	if restarts != 1 {
		t.Fatal("no-op restarted service")
	}
}

func TestValidationDoesNotTouchActiveConfiguration(t *testing.T) {
	f := testFile(t)
	err := f.Apply(context.Background(), []byte("new"), func(context.Context, string) error { return errors.New("invalid") }, func(context.Context) error { t.Fatal("restarted invalid config"); return nil }, func(context.Context) error { return nil })
	if err == nil {
		t.Fatal("accepted invalid configuration")
	}
	raw, _ := os.ReadFile(f.Path)
	if string(raw) != "original" {
		t.Fatal(string(raw))
	}
	if !errors.Is(f.BackupStatus(), os.ErrNotExist) {
		t.Fatal("unexpected backup")
	}
}

func TestRollbackAfterFailureOrCancellation(t *testing.T) {
	for _, cancelApply := range []bool{false, true} {
		f := testFile(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		restarts := 0
		err := f.Apply(ctx, []byte("new"), func(context.Context, string) error { return nil }, func(ctx context.Context) error {
			restarts++
			if restarts == 1 {
				if cancelApply {
					cancel()
				}
				return errors.New("port occupied")
			}
			return ctx.Err()
		}, func(ctx context.Context) error { return ctx.Err() })
		if err == nil || !strings.Contains(err.Error(), "port occupied") || !strings.Contains(err.Error(), "restored") {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(f.Path)
		if string(raw) != "original" || restarts != 2 {
			t.Fatal(string(raw), restarts)
		}
		if !errors.Is(f.BackupStatus(), os.ErrNotExist) {
			t.Fatal("backup retained after rollback")
		}
	}
}

func TestInterruptedApplyKeepsOriginalBackup(t *testing.T) {
	f := testFile(t)
	if err := f.Backup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Path, []byte("interrupted"), 0640); err != nil {
		t.Fatal(err)
	}
	restarts := 0
	err := f.Apply(context.Background(), []byte("new"), func(context.Context, string) error { return nil }, func(context.Context) error {
		restarts++
		if restarts == 1 {
			return errors.New("broken")
		}
		return nil
	}, func(context.Context) error { return nil })
	if err == nil {
		t.Fatal("missing error")
	}
	raw, _ := os.ReadFile(f.Path)
	if string(raw) != "original" {
		t.Fatal("lost original backup", string(raw))
	}
}

func TestFailedRollbackKeepsBackup(t *testing.T) {
	f := testFile(t)
	err := f.Apply(context.Background(), []byte("new"), func(context.Context, string) error { return nil }, func(context.Context) error { return errors.New("restart failed") }, func(context.Context) error { return nil })
	if err == nil || f.BackupStatus() != nil {
		t.Fatal("lost recovery snapshot", err)
	}
}
