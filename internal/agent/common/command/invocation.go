package command

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// InvocationID identifies a systemd service activation, not an agent process.
func InvocationID(ctx context.Context, service string) (string, error) {
	if service == "" {
		return "", errors.New("VPN service name is required")
	}
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property=InvocationID", "--value", "--", service).Output()
	if err != nil {
		return "", fmt.Errorf("read VPN invocation: %w", err)
	}
	id := strings.TrimSpace(string(out))
	raw, err := hex.DecodeString(id)
	if err != nil || len(raw) != 16 || id == strings.Repeat("0", 32) {
		return "", errors.New("VPN invocation unavailable")
	}
	return id, nil
}
