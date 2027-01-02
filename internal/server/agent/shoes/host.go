package shoes

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"laz/internal/common/hostlock"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

const AgentUser = "lazgate-shoes-agent"

// Keep the release and its reviewed Linux amd64 digest together. A custom
// release directory supplies its own architecture-specific checksums.
const ReleaseURL = "https://github.com/LazGate/laz-shoes/releases/download/v0.1.0"
const releaseSHA256 = "e55784184729ce0570a829a6ef63f0a7d6475c8f2621cf190696d2b37e7abfd1"

func pinnedRelease(source string) bool { return strings.TrimRight(source, "/") == ReleaseURL }

// ArtifactCheck runs before any installation steps, using the same source
// and platform requirements as installation and binary updates.
func ArtifactCheck(source, agents string) string {
	base := strings.TrimRight(source, "/")
	agents = strings.TrimRight(agents, "/")
	return provisioning.ArtifactSources(
		base+"/shoes-linux-{arch}", base+"/checksums.txt",
		agents+"/lazgate-shoes-agent-linux-{arch}", agents+"/checksums.txt", agents+"/release-v2.json",
	)
}

var Dependencies = []provisioning.Dependency{{Package: "python3-yaml"}}

const ExistingInstallationCheck = `set -eu
test -d /run/systemd/system
` + provisioning.ArchitectureCheck + `
for path in /etc/shoes /etc/lazgate-shoes-agent /var/lib/lazgate-shoes-agent /usr/local/bin/shoes /usr/local/bin/lazgate-shoes-agent /etc/systemd/system/shoes.service /etc/systemd/system/lazgate-shoes-agent.service /etc/sudoers.d/lazgate-shoes-agent /home/lazgate-shoes-agent; do
 test ! -e "$path" && test ! -L "$path" || { echo 'Existing Shoes installation or conflicting file' >&2; exit 1; }
done
if id lazgate-shoes-agent >/dev/null 2>&1; then exit 1; fi
if test -e /var/lib/shoes; then
 test ! -L /var/lib/shoes && test ! -L /var/lib/shoes/acme || exit 1
 test "$(stat -c '%U:%a' /var/lib/shoes)" = root:755
 test "$(stat -c '%U:%a' /var/lib/shoes/acme)" = shoes:700
 test "$(getent passwd shoes|cut -d: -f6)" = /var/lib/shoes
 test "$(cat /var/lib/shoes/.managed-acme)" = "shoes:$(id -u shoes)"
elif id shoes >/dev/null 2>&1 || getent group shoes >/dev/null; then exit 1; fi
`

const ServiceUnit = `[Unit]
Description=Shoes Hysteria2
After=network-online.target lazgate-shoes-agent.service
Wants=network-online.target
[Service]
User=shoes
Group=shoes
WorkingDirectory=/var/lib/shoes
UMask=0077
RuntimeDirectory=shoes
RuntimeDirectoryMode=0750
RuntimeDirectoryPreserve=no
ExecStart=/usr/local/bin/shoes --no-reload /etc/shoes/config.yaml
Restart=on-failure
RestartSec=3
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
ReadWritePaths=/var/lib/shoes/acme /run/shoes
PrivateTmp=yes
LimitNOFILE=1048576
[Install]
WantedBy=multi-user.target
`
const AgentUnit = `[Unit]
Description=Shoes management
After=network-online.target
Wants=network-online.target
[Service]
User=lazgate-shoes-agent
Group=shoes
SupplementaryGroups=lazgate-shoes-agent
UMask=0077
RuntimeDirectory=lazgate-shoes-agent
RuntimeDirectoryMode=0750
RuntimeDirectoryPreserve=no
ExecStart=/usr/local/bin/lazgate-shoes-agent --config /etc/lazgate-shoes-agent/config.yaml
Restart=always
RestartSec=5
PrivateTmp=yes
[Install]
WantedBy=multi-user.target
`

func ValidateSource(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || strings.ContainsAny(base, "\r\n") {
		return errors.New("configure the Shoes fork HTTPS release source")
	}
	return nil
}
func downloadScript(source string) (string, error) {
	if err := ValidateSource(source); err != nil {
		return "", err
	}
	var verify string
	if pinnedRelease(source) {
		verify = `(cd "$tmp" && printf '%s  %s\n' ` + releaseSHA256 + ` "$asset" | sha256sum -c -)
`
	}
	return "set -eu\n" + hostlock.Script + "\n" + provisioning.ArchitectureCheck + "base=" + util.ShellQuote(strings.TrimRight(source, "/")) + `
arch=amd64
asset=shoes-linux-$arch
# The host may mount /tmp with noexec. Stage on the destination filesystem.
tmp=$(mktemp -d /usr/local/bin/.shoes-download.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
curl --max-time 65 --proto '=https' --proto-redir '=https' -fsSL "$base/$asset" -o "$tmp/$asset"
curl --max-time 65 --proto '=https' --proto-redir '=https' -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
(cd "$tmp" && awk -v file="$asset" '$2==file && NF==2 {print; count++} END{if(count!=1)exit 1}' checksums.txt >selected && sha256sum -c selected)
` + verify + `chmod 700 "$tmp/$asset"
"$tmp/$asset" --version | grep -Fxq 'features: hy2-management-v1'
`, nil
}
func binaryScript(source string) (string, error) {
	script, e := downloadScript(source)
	if e != nil {
		return "", e
	}
	return script + `test ! -L /usr/local/bin/shoes
if test -e /usr/local/bin/shoes; then cmp -s "$tmp/$asset" /usr/local/bin/shoes; else chmod 755 "$tmp/$asset"; mv -T "$tmp/$asset" /usr/local/bin/shoes; fi
`, nil
}

const directoryScript = `
umask 077
if ! id shoes >/dev/null 2>&1; then useradd --system --user-group --no-create-home --home-dir /var/lib/shoes --shell /usr/sbin/nologin shoes; fi
test "$(getent passwd shoes|cut -d: -f6)" = /var/lib/shoes
test ! -L /var/lib/shoes && test ! -L /var/lib/shoes/acme && test ! -L /etc/shoes || exit 1
install -d -o root -g root -m755 /var/lib/shoes
install -d -o root -g shoes -m750 /etc/shoes
if test -e /var/lib/shoes/acme; then test "$(stat -c '%U:%a' /var/lib/shoes/acme)" = shoes:700; fi
install -d -o shoes -g shoes -m700 /var/lib/shoes/acme
test ! -L /var/lib/shoes/.managed-acme
printf 'shoes:%s\n' "$(id -u shoes)" >/var/lib/shoes/.managed-acme
`

func serviceScript(raw []byte) string {
	return hostlock.Script + directoryScript + provisioning.InitialFile("/etc/shoes/config.yaml", string(raw), "640", "root", "shoes") + provisioning.InitialFile("/etc/systemd/system/shoes.service", ServiceUnit, "644", "root", "root")
}

// The manual website is not listening yet when the shared HTTP-01
// endpoint is allocated. Exclude its planned TCP ports as well as live ones.
func localHTTPProbe(settings config.Settings) string {
	var script strings.Builder
	script.WriteString("set -eu\nfor port in $(seq 28267 28330); do\n")
	if web := settings.Web; web != nil && web.Mode == "manual" {
		for _, bind := range []string{web.HTTP, web.HTTPS} {
			if a, err := netip.ParseAddrPort(bind); err == nil {
				fmt.Fprintf(&script, " if test \"$port\" = %d; then continue; fi\n", a.Port())
			}
		}
	}
	script.WriteString(` active=$(ss -H -ltn "sport = :$port")
 if test -z "$active";then echo "127.0.0.1:$port";exit 0;fi
done
exit 1
`)
	return script.String()
}

func portGuard(settings config.Settings, shared bool) string {
	var guard strings.Builder
	check := func(protocol string, port uint16) {
		fmt.Fprintf(&guard, "used=$(ss -H -l%sn 'sport = :%d')\ntest -z \"$used\" || { echo '%s port %d occupied' >&2; exit 1; }\n", protocol[:1], port, protocol, port)
	}
	check("udp", settings.Port)
	if !shared {
		check("tcp", 80)
	}
	if web := settings.Web; web != nil {
		switch web.Mode {
		case "auto":
			if !shared {
				check("tcp", 443)
			}
		case "manual":
			for _, addr := range []string{web.HTTP, web.HTTPS} {
				if a, err := netip.ParseAddrPort(addr); err == nil && (a.Port() != 80 || shared) {
					check("tcp", a.Port())
				}
			}
		}
	}
	return guard.String()
}

// Caddy terminates browser TLS independently of the certificate served by
// QUIC. Keep public SNI and verification, but connect only to this host.
// Any HTTP status is valid here, including an intentional masquerade 404.
func caddyCertificateProbe(domain string) (string, error) {
	if !util.PublicDomain(domain) {
		return "", errors.New("invalid Shoes public address")
	}
	return "curl -q --noproxy '*' --proto '=https' -sS --max-time 7 --output /dev/null --resolve " + util.ShellQuote(domain+":443:127.0.0.1") + " " + util.ShellQuote("https://"+domain+"/") + "\n", nil
}
