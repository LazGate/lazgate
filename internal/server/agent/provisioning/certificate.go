package provisioning

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"laz/internal/common/domainname"
	"net"
	"strings"
)

func validateCertificateDomain(value string) error {
	normalized, err := domainname.Domain(value)
	if err != nil {
		return err
	}
	if normalized != value {
		return fmt.Errorf("certificate domain must be canonical")
	}
	return nil
}
func certificateFile(path, content, mode string) string {
	return "printf '%s' " + ShellQuote(base64.StdEncoding.EncodeToString([]byte(content))) + " | base64 -d >" + ShellQuote(path) + "\nchmod " + mode + " " + ShellQuote(path) + "\n"
}
func CertificateScript(profile, domain string, shared bool) (string, error) {
	if err := validateCertificateDomain(domain); err != nil {
		return "", err
	}
	if profile != "masque" && profile != "hysteria" {
		return "", fmt.Errorf("invalid certificate profile")
	}
	address := "127.0.0.1:28265"
	if profile == "hysteria" {
		address = "127.0.0.1:28263"
	}
	listen := ""
	name := fmt.Sprintf("lazgate-masque-%x", sha256.Sum256([]byte(domain)))
	if shared {
		host, port, _ := net.SplitHostPort(address)
		listen = " --http-01-address " + host + " --http-01-port " + port
	}
	hook := `#!/bin/sh
set -eu
test "$RENEWED_LINEAGE" = /etc/letsencrypt/live/` + name + ` || exit 0
install -m 640 -o root -g masque "$RENEWED_LINEAGE/fullchain.pem" /etc/masque/certs/server.crt.next
install -m 640 -o root -g masque "$RENEWED_LINEAGE/privkey.pem" /etc/masque/certs/server.key.next
openssl x509 -in /etc/masque/certs/server.crt.next -noout -checkhost ` + ShellQuote(domain) + `
mv -f /etc/masque/certs/server.crt.next /etc/masque/certs/server.crt
mv -f /etc/masque/certs/server.key.next /etc/masque/certs/server.key
if systemctl is-active --quiet laz-masque.service; then systemctl reload laz-masque.service; fi
`
	if profile == "hysteria" {
		hook = strings.NewReplacer("lazgate-masque", "lazgate-hysteria", "/etc/masque", "/etc/hysteria", "-g masque", "-g hysteria", "laz-masque.service", "hysteria-server.service", "systemctl reload", "systemctl restart").Replace(hook)
	}
	script := "set -eu\ninstall -d -m 755 /etc/letsencrypt/renewal-hooks/deploy\n" + certificateFile("/etc/letsencrypt/renewal-hooks/deploy/lazgate-masque", hook, "700") + `
install -d -m 700 /etc/letsencrypt/lazgate-masque-inactive /etc/letsencrypt/renewal
if test -f /etc/letsencrypt/lazgate-masque-inactive/` + name + `.conf; then
  mv /etc/letsencrypt/lazgate-masque-inactive/` + name + `.conf /etc/letsencrypt/renewal/
fi
certbot certonly --non-interactive --agree-tos --register-unsafely-without-email --standalone --preferred-challenges http --cert-name ` + name + ` --keep-until-expiring` + listen + ` -d ` + ShellQuote(domain) + `
RENEWED_LINEAGE=/etc/letsencrypt/live/` + name + ` /etc/letsencrypt/renewal-hooks/deploy/lazgate-masque
for config in /etc/letsencrypt/renewal/lazgate-masque-*.conf; do
  test -f "$config" || continue
  test "$config" = /etc/letsencrypt/renewal/` + name + `.conf || mv "$config" /etc/letsencrypt/lazgate-masque-inactive/
done
systemctl enable --now certbot.timer
`
	if profile == "hysteria" {
		script = strings.ReplaceAll(script, "lazgate-masque", "lazgate-hysteria")
		script = strings.ReplaceAll(script, "/etc/masque", "/etc/hysteria")
		script = strings.ReplaceAll(script, "-g masque", "-g hysteria")
		script = strings.ReplaceAll(script, "laz-masque.service", "hysteria-server.service")
		script = strings.ReplaceAll(script, "systemctl reload", "systemctl restart")
	}
	if profile == "hysteria" && !shared {
		const prePath = "/etc/letsencrypt/lazgate-hysteria-hooks/pre"
		const postPath = "/etc/letsencrypt/lazgate-hysteria-hooks/post"
		hooks := "install -d -m 700 /etc/letsencrypt/lazgate-hysteria-hooks\n" + certificateFile(prePath, hysteriaRenewPre, "700") + certificateFile(postPath, hysteriaRenewPost, "700")
		script = hooks + strings.Replace(script, " --keep-until-expiring", " --keep-until-expiring --pre-hook "+prePath+" --post-hook "+postPath, 1)
	}
	return "install -d -m 750 -o root -g " + profile + " /etc/" + profile + "/certs\n" + script, nil
}

var CertificateDependencies = []Dependency{{Package: "certbot", Commands: []string{"certbot"}}, {Package: "python3", Commands: []string{"python3"}}, {Package: "openssl", Commands: []string{"openssl"}}}

// Certbot saves these hooks in the lineage and invokes post even when validation
// fails. Only a service that was active before this attempt is started again.
const hysteriaRenewPre = `#!/bin/sh
set -eu
umask 077
if systemctl is-active --quiet hysteria-server.service; then
 install -d -m 700 /run/lazgate-hysteria-renewal
 touch /run/lazgate-hysteria-renewal/restart
 systemctl stop hysteria-server.service
fi
`
const hysteriaRenewPost = `#!/bin/sh
set -eu
if test -f /run/lazgate-hysteria-renewal/restart; then
 systemctl start hysteria-server.service
 rm /run/lazgate-hysteria-renewal/restart
fi
`
