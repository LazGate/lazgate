package domainname

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Address canonicalizes host:port. An empty host is retained for bind addresses.
func Address(value string) (string, error) {
	h, p, err := net.SplitHostPort(value)
	n, e := strconv.Atoi(p)
	if err != nil || e != nil || n < 1 || n > 65535 {
		return "", errors.New("invalid host:port")
	}
	if h != "" {
		h, err = Host(h)
		if err != nil {
			return "", err
		}
	}
	return net.JoinHostPort(h, p), nil
}

// HTTPURL changes only the host. Credentials, path, query and fragment remain.
// Parse errors are deliberately static: a URL may contain credentials.
func HTTPURL(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid HTTP URL")
	}
	host, err := Host(u.Hostname())
	if err != nil {
		return "", errors.New("invalid HTTP URL host")
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid HTTP URL port")
		}
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Host = host
	return u.String(), nil
}
