package native

import (
	"context"
	"errors"
	"fmt"
	digest "laz/internal/common/digest"
	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"

	"os"
	"path/filepath"
	"strings"
)

func (c *Client) safePath(target string) error {
	relative, err := filepath.Rel(c.masqueradeRoot, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("invalid managed file path")
	}
	current := c.masqueradeRoot
	for _, part := range append([]string{""}, strings.Split(relative, string(filepath.Separator))...) {
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlinks are not allowed in the managed directory")
		}
	}
	return nil
}

func (c *Client) StageMasquerade(ctx context.Context, id digest.SHA256, archive []byte) (string, error) {
	files, err := hy2masquerade.Verify(id, archive)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	if err := hy2masquerade.RequireIndex(paths); err != nil {
		return "", err
	}
	target := filepath.Join(c.masqueradeRoot, id.String())
	marker := target + ".ready"
	if err = c.safePath(target); err != nil {
		return "", err
	}
	if err = c.safePath(marker); err != nil {
		return "", err
	}
	if raw, e := os.ReadFile(marker); e == nil && string(raw) == id.String() {
		if info, e := os.Stat(target); e == nil && info.IsDir() {
			return target, nil
		}
	}
	temporary, err := os.MkdirTemp("", "laz-h2-files-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temporary)
	if _, err = c.run(ctx, "sudo", "install", "-d", "-m", "755", c.masqueradeRoot, target); err != nil {
		return "", errors.New("cannot create managed masquerade directory")
	}
	for index, file := range files {
		destination := filepath.Join(target, filepath.FromSlash(file.Path))
		if err = c.safePath(destination); err != nil {
			return "", err
		}
		if _, err = c.run(ctx, "sudo", "install", "-d", "-m", "755", filepath.Dir(destination)); err != nil {
			return "", errors.New("cannot create masquerade subdirectory")
		}
		source := filepath.Join(temporary, fmt.Sprint(index))
		if err = os.WriteFile(source, file.Data, 0600); err != nil {
			return "", err
		}
		if _, err = c.run(ctx, "sudo", "install", "-m", "644", source, destination); err != nil {
			return "", errors.New("cannot install masquerade file")
		}
	}
	source := filepath.Join(temporary, "ready")
	if err = os.WriteFile(source, []byte(id.String()), 0600); err != nil {
		return "", err
	}
	if _, err = c.run(ctx, "sudo", "install", "-m", "644", source, marker); err != nil {
		return "", errors.New("cannot finalize masquerade file set")
	}
	return target, nil
}

// Keep the active set and the previous one; neither is removed before successful runtime verification.
func (c *Client) CleanupMasquerade(ctx context.Context, keepPaths ...string) error {
	keep := map[string]bool{}
	for _, p := range keepPaths {
		if filepath.Dir(p) == c.masqueradeRoot && hy2masquerade.ValidID(filepath.Base(p)) {
			keep[filepath.Base(p)] = true
		}
	}
	entries, err := os.ReadDir(c.masqueradeRoot)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !hy2masquerade.ValidID(entry.Name()) || keep[entry.Name()] {
			continue
		}
		target := filepath.Join(c.masqueradeRoot, entry.Name())
		if err = c.safePath(target); err != nil {
			return err
		}
		if _, err = c.run(ctx, "sudo", "rm", "-rf", target, target+".ready"); err != nil {
			return errors.New("cannot remove unused masquerade file set")
		}
	}
	return nil
}
