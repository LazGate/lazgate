package native

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"strings"

	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/server/agent/provisioning"
)

const (
	Release     = "v0.1.0+masque.0.15.0"
	AgentUser   = "lazgate-masque-agent"
	ACMEAddress = "127.0.0.1:28265"
)

const SystemRequirements = `set -eu
test "$(id -u)" = 0
test -d /run/systemd/system
command -v apt-get >/dev/null
command -v sudo >/dev/null
command -v curl >/dev/null
command -v ss >/dev/null
`
const ExistingInstallationCheck = `set -eu
test ! -e /etc/masque
test ! -e /etc/lazgate-masque-agent
test ! -e /var/lib/lazgate-masque-agent
test ! -e /etc/systemd/system/lazgate-masque-agent.service
test ! -e /usr/local/bin/laz-masque-server
! id lazgate-masque-agent >/dev/null 2>&1
`
const ArchitectureCheck = `set -eu
case "$(uname -m)" in x86_64|aarch64|arm64) ;; *) exit 23;; esac
`
const Preflight = SystemRequirements + ExistingInstallationCheck + ArchitectureCheck

func CheckPorts(c masqueconfig.Config, shared bool) string {
	var s strings.Builder
	s.WriteString("set -eu\n")
	for _, l := range c.Listeners {
		flag := "-ltn"
		if l.Transport == masqueconfig.HTTP3 {
			flag = "-lun"
		}
		fmt.Fprintf(&s, "test -z \"$(ss -H %s 'sport = :%d')\" || { echo 'Port %d is already in use' >&2; exit 1; }\n", flag, l.Port, l.Port)
	}
	if !shared {
		s.WriteString("test -z \"$(ss -H -ltn 'sport = :80')\" || { echo 'TCP 80 is occupied by an unmanaged service' >&2; exit 1; }\n")
	}
	return s.String()
}

const InstallBinary = `set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends ca-certificates curl certbot iproute2 iptables python3
case "$(uname -m)" in x86_64) arch=x86_64;; aarch64|arm64) arch=aarch64;; *) exit 23;; esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
name=laz-masque-server-` + Release + `-linux-$arch
base=https://github.com/ro-gri/laz-masque-server/releases/download/` + Release + `
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/$name.tar.gz" -o "$name.tar.gz"
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/$name.tar.gz.sha256" -o checksum
expected=$(awk 'NR==1 {print $1}' checksum)
printf '%s' "$expected" | grep -Eq '^[a-fA-F0-9]{64}$'
printf '%s  %s\n' "$expected" "$name.tar.gz" | sha256sum -c -
tar -xzf "$name.tar.gz" "$name/bin/laz-masque-server" "$name/bin/laz-masque-probe"
install -m 755 "$name/bin/laz-masque-server" /usr/local/bin/laz-masque-server
install -m 755 "$name/bin/laz-masque-probe" /usr/local/bin/laz-masque-probe
id masque >/dev/null 2>&1 || useradd --system --home-dir /var/lib/masque --shell /usr/sbin/nologin masque
usermod -a -G masque lazgate-masque-agent
install -d -m 750 -o root -g masque /etc/masque /etc/masque/certs
install -d -m 750 -o masque -g masque /var/lib/masque
`

func Certificate(domain string, shared bool) (string, error) {
	if err := masqueconfig.ValidateEndpoint(domain); err != nil {
		return "", err
	}
	listen := ""
	name := fmt.Sprintf("lazgate-masque-%x", sha256.Sum256([]byte(domain)))
	if shared {
		host, port, _ := net.SplitHostPort(ACMEAddress)
		listen = " --http-01-address " + host + " --http-01-port " + port
	}
	hook := `#!/bin/sh
set -eu
test "$RENEWED_LINEAGE" = /etc/letsencrypt/live/` + name + ` || exit 0
install -m 640 -o root -g masque "$RENEWED_LINEAGE/fullchain.pem" /etc/masque/certs/server.crt.next
install -m 640 -o root -g masque "$RENEWED_LINEAGE/privkey.pem" /etc/masque/certs/server.key.next
openssl x509 -in /etc/masque/certs/server.crt.next -noout -checkhost ` + provisioning.ShellQuote(domain) + `
mv -f /etc/masque/certs/server.crt.next /etc/masque/certs/server.crt
mv -f /etc/masque/certs/server.key.next /etc/masque/certs/server.key
if systemctl is-active --quiet laz-masque.service; then systemctl reload laz-masque.service; fi
`
	return "set -eu\ninstall -d -m 755 /etc/letsencrypt/renewal-hooks/deploy\n" + writeFile("/etc/letsencrypt/renewal-hooks/deploy/lazgate-masque", hook, "700") + `
install -d -m 700 /etc/letsencrypt/lazgate-masque-inactive /etc/letsencrypt/renewal
if test -f /etc/letsencrypt/lazgate-masque-inactive/` + name + `.conf; then
  mv /etc/letsencrypt/lazgate-masque-inactive/` + name + `.conf /etc/letsencrypt/renewal/
fi
certbot certonly --non-interactive --agree-tos --register-unsafely-without-email --standalone --preferred-challenges http --cert-name ` + name + ` --keep-until-expiring` + listen + ` -d ` + provisioning.ShellQuote(domain) + `
RENEWED_LINEAGE=/etc/letsencrypt/live/` + name + ` /etc/letsencrypt/renewal-hooks/deploy/lazgate-masque
for config in /etc/letsencrypt/renewal/lazgate-masque-*.conf; do
  test -f "$config" || continue
  test "$config" = /etc/letsencrypt/renewal/` + name + `.conf || mv "$config" /etc/letsencrypt/lazgate-masque-inactive/
done
systemctl enable --now certbot.timer
`, nil
}

func Configuration(raw []byte, ca string) string {
	return "set -eu\n" + writeFile("/etc/masque/masque.toml", string(raw), "640") + writeFile("/etc/masque/certs/client-ca.pem", ca, "644") + `
chown root:masque /etc/masque/masque.toml
/usr/local/bin/laz-masque-server --config /etc/masque/masque.toml check-config
` + writeFile("/etc/systemd/system/laz-masque.service", Unit, "644") + "systemctl daemon-reload\n"
}

const Unit = `[Unit]
Description=MASQUE VPN
After=network-online.target lazgate-masque-agent.service
Wants=network-online.target

[Service]
User=masque
Group=masque
WorkingDirectory=/var/lib/masque
RuntimeDirectory=masque
RuntimeDirectoryMode=0700
ExecStart=/usr/local/bin/laz-masque-server --config /etc/masque/masque.toml
ExecStartPre=+/usr/local/libexec/lazgate-masque-network prepare
ExecStartPost=+/usr/local/libexec/lazgate-masque-network routes
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=3
AmbientCapabilities=CAP_NET_BIND_SERVICE CAP_NET_ADMIN
CapabilityBoundingSet=CAP_NET_BIND_SERVICE CAP_NET_ADMIN
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/masque
DeviceAllow=/dev/net/tun rw
LockPersonality=true

[Install]
WantedBy=multi-user.target
`

func AgentUnit() string {
	return `[Unit]
Description=MASQUE management
After=network-online.target
Wants=network-online.target
[Service]
UMask=0077
ExecStart=/usr/local/bin/lazgate-masque-agent --config /etc/lazgate-masque-agent/config.yaml
User=` + AgentUser + `
Group=` + AgentUser + `
RuntimeDirectory=` + AgentUser + `
RuntimeDirectoryMode=0700
Restart=always
RestartSec=5
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/lazgate-masque-agent /etc/masque /etc/sysctl.d /etc/systemd/system /usr/local/libexec -/opt/lazgate/caddy-sites
LockPersonality=true
[Install]
WantedBy=multi-user.target
`
}

func writeFile(path, content, mode string) string {
	return "printf '%s' '" + base64.StdEncoding.EncodeToString([]byte(content)) + "' | base64 -d >" + provisioning.ShellQuote(path) + "\nchmod " + mode + " " + provisioning.ShellQuote(path) + "\n"
}

func Ready(ip bool) string {
	path := "/readyz"
	if ip {
		path = "/readyz/connect-ip"
	}
	return "set -eu\nsystemctl is-active --quiet laz-masque.service\ncurl -fsS --max-time 10 http://127.0.0.1:9090" + path + "\n"
}

func BootstrapAddress(ip string) string {
	return "masque." + strings.ReplaceAll(ip, ".", "-") + ".sslip.io"
}
