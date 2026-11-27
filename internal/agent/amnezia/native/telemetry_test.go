package native

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestShowDumpExecutesLocalAWGBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "awg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$*\" = 'show awg7 dump' ] || exit 1\nprintf '%s\\n' '"+goldenDump+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	facade := New(Options{AWGBinaryPath: path, InterfaceName: "awg7"})
	dump, err := facade.ShowDump(context.Background())
	if err != nil || len(dump.Peers) != 2 {
		t.Fatalf("dump=%+v err=%v", dump, err)
	}
}
