package native

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"

	"golang.org/x/crypto/ssh"
)

func (c *Client) InstallHysteria(ctx context.Context, conn *ssh.Client) error {
	if provisioning.HasStages(ctx) {
		if err := provisioning.SkipBuildStages(ctx); err != nil {
			return err
		}
		return provisioning.RunStage(ctx, func(ctx context.Context, script string) (string, error) {
			return c.runSSH(ctx, conn, "sudo -n sh -c "+util.ShellQuote(script))
		}, provisioning.Stage{ID: "install", Version: 1, Actions: []provisioning.StageAction{{ID: "hysteria", Run: installHysteriaScript + "\nsha256sum /usr/local/bin/hysteria /etc/systemd/system/hysteria-server.service >binary.sha256.next; mv binary.sha256.next binary.sha256\n", Verify: "test -f binary.sha256\nsha256sum -c binary.sha256\n/usr/local/bin/hysteria version | grep -F " + util.ShellQuote(Release) + "\nsystemd-analyze verify /etc/systemd/system/hysteria-server.service"}}})
	}
	if _, err := c.runSSH(ctx, conn, installHysteriaScript); err != nil {

		return c.SafeError(err)
	}

	return nil
}

// Release is the first fork release with native IDNA lookup matching.
const Release = "v2.0.1+hy.2.14.0"
const ReleaseURL = "https://github.com/ro-gri/laz-hysteria/releases/download/app/v2.0.1%2Bhy.2.14.0"
const ArtifactURL = ReleaseURL + "/hysteria-linux-{arch}"

// hashes.txt is produced by the fork release workflow. Accept exactly one
// digest for the selected binary, never another architecture or an arbitrary path.
const releaseChecksumScript = `hash=$(awk -v file="hysteria-linux-$arch" '$2 == file || $2 == "build/" file {print $1}' "$tmp/hashes.txt")
case "$hash" in ''|*[!0-9a-f]*) echo 'Invalid or ambiguous Hysteria release checksum' >&2; exit 1;; esac
test "${#hash}" = 64 || { echo 'Missing Hysteria release checksum' >&2; exit 1; }
printf '%s  %s\n' "$hash" "$tmp/hysteria" | sha256sum -c -
`

var installHysteriaScript = `sudo bash -se <<'LAZGATE_HYSTERIA_INSTALL'
set -eu
umask 077
artifact_base='` + ReleaseURL + `'
case "$(uname -m)" in
 x86_64|amd64) arch=amd64;;
 aarch64|arm64) arch=arm64;;
 *) echo 'Unsupported Hysteria architecture' >&2; exit 1;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$artifact_base/hysteria-linux-$arch" -o "$tmp/hysteria"
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 60 "$artifact_base/hashes.txt" -o "$tmp/hashes.txt"
` + releaseChecksumScript + `chmod 755 "$tmp/hysteria"
"$tmp/hysteria" version | grep -F '` + Release + `'
test ! -L /usr/local/bin/hysteria
if test -e /usr/local/bin/hysteria; then cmp -s "$tmp/hysteria" /usr/local/bin/hysteria || { echo 'Existing Hysteria binary differs from this installation' >&2; exit 1; }; fi
install -m 755 "$tmp/hysteria" /usr/local/bin/hysteria
` + provisioning.ServiceAccountScript("hysteria") + `
unit=$(mktemp /etc/systemd/system/.lazgate-hysteria-XXXXXX)
trap 'rm -rf "$tmp"; rm -f "$unit"' EXIT
cat > "$unit" <<'UNIT'
[Unit]
Description=Hysteria2 VPN
After=network-online.target
Wants=network-online.target
[Service]
User=hysteria
Group=hysteria
WorkingDirectory=/var/lib/hysteria
UMask=0077
ExecStart=/usr/local/bin/hysteria server --config /etc/hysteria/config.yaml
Restart=on-failure
RestartSec=5
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE CAP_NET_RAW
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/hysteria
[Install]
WantedBy=multi-user.target
UNIT
chmod 644 "$unit"
test ! -L /etc/systemd/system/hysteria-server.service
if test -e /etc/systemd/system/hysteria-server.service; then
 cmp -s "$unit" /etc/systemd/system/hysteria-server.service || { echo 'Existing Hysteria unit differs from this installation' >&2; exit 1; }
else ln "$unit" /etc/systemd/system/hysteria-server.service; fi
systemd-analyze verify /etc/systemd/system/hysteria-server.service
systemctl daemon-reload
LAZGATE_HYSTERIA_INSTALL`
