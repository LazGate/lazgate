package hy2config

import (
	"errors"
	"laz/internal/common/domainname"
	"slices"
)

// NormalizeNames leaves ACL syntax to Hysteria's parser. Only active address
// fields are changed; unrelated stale fields and credentials are preserved.
func (c Config) NormalizeNames() (Config, error) {
	var err error
	if c.Resolver.Type != "system" {
		c.Resolver.Addr, err = domainname.Address(c.Resolver.Addr)
		if err != nil {
			return c, err
		}
		if c.Resolver.SNI != "" {
			c.Resolver.SNI, err = domainname.Host(c.Resolver.SNI)
			if err != nil {
				return c, err
			}
		}
	}
	if c.Masquerade.Type == "proxy" {
		c.Masquerade.URL, err = domainname.HTTPURL(c.Masquerade.URL)
		if err != nil {
			return c, errors.New("Укажите HTTP/HTTPS URL маскировки")
		}
	}
	if c.Masquerade.WebMode == "manual" {
		for _, p := range []*string{&c.Masquerade.ListenHTTP, &c.Masquerade.ListenHTTPS} {
			if *p != "" {
				*p, err = domainname.Address(*p)
				if err != nil {
					return c, err
				}
			}
		}
	}
	c.Outbounds = slices.Clone(c.Outbounds)
	for i := range c.Outbounds {
		o := &c.Outbounds[i]
		switch o.Type {
		case "socks5":
			o.Addr, err = domainname.Address(o.Addr)
		case "http":
			o.URL, err = domainname.HTTPURL(o.URL)
		}
		if err != nil {
			return c, err
		}
	}
	return c, nil
}
