package native

import (
	"fmt"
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

var Dependencies = append(append([]provisioning.Dependency{}, provisioning.CertificateDependencies...), provisioning.Dependency{Package: "iptables", Commands: []string{"iptables"}})

var InstallBinary = `set -eu
export DEBIAN_FRONTEND=noninteractive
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
for binary in laz-masque-server laz-masque-probe; do
 test ! -L "/usr/local/bin/$binary"
 if test -e "/usr/local/bin/$binary"; then cmp -s "$name/bin/$binary" "/usr/local/bin/$binary" || { echo 'Existing MASQUE binary differs from this installation' >&2; exit 1; }; fi
done
install -m 755 "$name/bin/laz-masque-server" /usr/local/bin/laz-masque-server
install -m 755 "$name/bin/laz-masque-probe" /usr/local/bin/laz-masque-probe
` + provisioning.ServiceAccountScript("masque") + `
usermod -a -G masque lazgate-masque-agent
install -d -m 750 -o root -g masque /etc/masque/certs
`

func Certificate(domain string, shared bool) (string, error) {
	return provisioning.CertificateScript("masque", domain, shared)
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
	group := "root"
	if path == "/etc/masque/masque.toml" {
		group = "masque"
	}
	return provisioning.InitialFile(path, content, mode, "root", group)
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

func BinaryStage() provisioning.Stage {
	return provisioning.Stage{ID: "install", Version: 1, Actions: []provisioning.StageAction{{ID: "masque", Run: InstallBinary + "\nsha256sum /usr/local/bin/laz-masque-server /usr/local/bin/laz-masque-probe >binary.sha256.next; mv binary.sha256.next binary.sha256\n", Verify: "test -f binary.sha256\nsha256sum -c binary.sha256\nid masque"}}}
}
