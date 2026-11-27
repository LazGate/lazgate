package native

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
)

func (c *Client) VerifyCertificate(ctx context.Context, path, domain string) error {
	raw, err := c.run(ctx, "sudo", "cat", path)
	if err != nil {
		return errors.New("cannot read TLS certificate")
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return errors.New("invalid TLS certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	if err = cert.VerifyHostname(domain); err != nil {
		return fmt.Errorf("endpoint is not covered by the local TLS certificate: %w", err)
	}
	return nil
}
