package native

import (
	"errors"
	"laz/internal/common/diagnostics"
	"net/url"
	"strings"
)

func (c *Client) SafeError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(c.Sanitize(err.Error()))
}

func (c *Client) Sanitize(value string) string {
	value = strings.TrimSpace(value)
	for _, secret := range c.options.Secrets {
		if strings.TrimSpace(secret) == "" {
			continue
		}
		for _, encoded := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			value = strings.ReplaceAll(value, encoded, "[redacted]")
		}
	}

	return diagnostics.Text(value)
}

type FailureKind uint8

const (
	FailureUnknown FailureKind = iota
	FailureAddressInUse
	FailurePermission
	FailureConnectionRefused
	FailureCertificate
)

func ClassifyFailure(detail string) FailureKind {
	detail = strings.ToLower(detail)
	switch {
	case strings.Contains(detail, "address already in use"):
		return FailureAddressInUse
	case strings.Contains(detail, "permission denied"):
		return FailurePermission
	case strings.Contains(detail, "connection refused"):
		return FailureConnectionRefused
	case strings.Contains(detail, "certificate") || strings.Contains(detail, "acme"):
		return FailureCertificate
	}
	return FailureUnknown
}

func MentionsACMEEmail(detail string) bool { return strings.Contains(strings.ToLower(detail), "email") }
