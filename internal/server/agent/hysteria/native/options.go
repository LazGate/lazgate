package native

import (
	"context"

	"golang.org/x/crypto/ssh"
)

// Options supplies native command execution dependencies.
type Options struct {
	Execute func(context.Context, *ssh.Client, string) (string, error)
	Secrets []string
}
