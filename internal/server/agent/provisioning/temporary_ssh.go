package provisioning

import (
	"context"
	"net/netip"
	"strings"
)

type temporarySSHKey struct{}
type temporarySSHAddress struct {
	original, temporary string
	port                int
}

// Only the dial address changes. Trust is still checked against the saved host key.
// Scoping by the original endpoint prevents redirecting other cascade participants.
func WithTemporarySSHAddress(ctx context.Context, original string, port int, temporary string) (context.Context, error) {
	temporary, port, err := SSHEndpoint(temporary, port)
	if err != nil {
		return ctx, err
	}
	original = strings.TrimSpace(original)
	if ip, err := netip.ParseAddr(original); err == nil {
		original = ip.Unmap().String()
	}
	return context.WithValue(ctx, temporarySSHKey{}, temporarySSHAddress{original, temporary, port}), nil
}

func temporarySSHHost(ctx context.Context, host string, port int) string {
	value, ok := ctx.Value(temporarySSHKey{}).(temporarySSHAddress)
	if ok && value.original == host && value.port == port {
		return value.temporary
	}
	return host
}
