package native

import (
	"fmt"
	"laz/internal/common/atomicfile"
)

type stateFileKind uint8

const (
	snapshotFile stateFileKind = iota
	firewallFile
)

func writeStateFile(path string, raw []byte, kind stateFileKind) error {
	if kind == firewallFile {
		return atomicfile.Replace(path, raw, 0600)
	}
	if err := atomicfile.WritePrivate(path, raw); err != nil {
		return fmt.Errorf("write native AWG snapshot: %w", err)
	}
	return nil
}
