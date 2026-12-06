package main

import (
	"context"
	"strings"
	"testing"
)

func TestLocalLargeScriptViaStdin(t *testing.T) {
	script := strings.Repeat("# fixture padding\n", 32768) + "printf '%s' 'local helper reached'\n"
	out, err := run(context.Background(), script)
	if err != nil || out != "local helper reached" {
		t.Fatalf("local launch failed (%d bytes): %q %v", len(script), out, err)
	}
	t.Logf("executed local root bridge input: %d bytes", len(script))
}
