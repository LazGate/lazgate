package native

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/util"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

type InstallationCheck struct{ ID, Script string }

func InstallationChecks(in InterfaceOptions) []InstallationCheck {
	return []InstallationCheck{
		{"privileges", "sudo -n true"},
		{"systemd", "test -d /run/systemd/system"},
		{"platform", awgSelectPlatformScript() + `test "$(uname -m)" = x86_64 || { echo UNSUPPORTED_OS >&2; exit 1; }`},
		{"kernel", `dpkg --compare-versions "$(uname -r | cut -d- -f1)" ge 6.7 || { echo UNSUPPORTED_KERNEL >&2; exit 1; }`},

		{"headers", `test -d /lib/modules/"$(uname -r)"/build || apt-cache show "linux-headers-$(uname -r)" >/dev/null || { echo MISSING_KERNEL_HEADERS >&2; exit 1; }`},
		{"dkms", "apt-cache show dkms >/dev/null"},
		{"tools", "command -v curl\ncommand -v sha256sum\ncommand -v systemd-run"},
		{"artifacts", awgSelectPlatformScript() + `
command -v curl >/dev/null || { echo 'curl is required to verify external artifacts before installation' >&2; exit 1; }
for artifact in "$tools_url" "$dkms_url" https://raw.githubusercontent.com/amnezia-vpn/amneziawg-linux-kernel-module/62189503fa51bc049d826e226fdb49ee683f53f2/src/compat/compat.h; do
 curl --proto '=https' --proto-redir '=https' -fIsSL --connect-timeout 10 --max-time 30 "$artifact" >/dev/null
done`},
		{"ufw", `if command -v ufw >/dev/null && sudo -n ufw status | grep -q '^Status: active'; then echo FIREWALL_CONFIGURATION_FAILED >&2; exit 1; fi`},
		{"firewalld", `if sudo -n systemctl is-active --quiet firewalld; then echo FIREWALL_CONFIGURATION_FAILED >&2; exit 1; fi`},
		{"nft", `if command -v nft >/dev/null && sudo -n nft list tables | grep -Ev '^table (ip|ip6) (filter|nat|mangle|raw|security)$' | grep -q .; then echo FIREWALL_CONFIGURATION_FAILED >&2; exit 1; fi`},
		{"existing", `if sudo -n test -e /root/awg || sudo -n test -e /etc/amnezia/amneziawg/awg0.conf || ip link show awg0 >/dev/null 2>&1; then echo 'AWG_INTERFACE_FAILED: existing installation is unsupported; refusing overwrite' >&2; exit 1; fi
test ! -e /etc/lazgate-amnezia-agent
! id ` + awgAdmin + ` >/dev/null 2>&1`},
		{"port", fmt.Sprintf(`test -z "$(ss -H -lun 'sport = :%d')"`, in.ListenPort)},
		{"subnet", "! ip -4 route show | grep -F " + agentprovisioning.ShellQuote(in.Subnet)},
	}
}
func awgPreflight(in InterfaceOptions) string {
	var out strings.Builder
	out.WriteString("set -eu\n")
	for _, check := range InstallationChecks(in) {
		out.WriteString(check.Script)
		out.WriteByte('\n')
	}
	return out.String()
}

const awgAdmin = "lazgate-amnezia-agent"

type AccessOptions struct {
	InterfaceOptions
	PublicKey      string
	InstallationID util.UUID
}

func (c *Client) ProvisionAccess(ctx context.Context, conn *ssh.Client, state AccessOptions) error {
	in := state.InterfaceOptions
	userScript, err := agentprovisioning.SSHUserScript(awgAdmin, state.PublicKey)
	if err != nil {
		return err
	}
	script := fmt.Sprintf(`set -eu
owner=%s
if test -f /var/lib/lazgate-amnezia-agent/provision/owner; then
 test "$(cat /var/lib/lazgate-amnezia-agent/provision/owner)" = "$owner"
else
%s
 install -d -m 700 /var/lib/lazgate-amnezia-agent/provision
 printf '%%s\n' "$owner" > /var/lib/lazgate-amnezia-agent/provision/owner
 chmod 600 /var/lib/lazgate-amnezia-agent/provision/owner
fi
%s
`, agentprovisioning.ShellQuote(state.InstallationID.String()), accessGuards(in), userScript)
	if _, err := agentprovisioning.RunSSH(ctx, conn, script); err != nil {
		return err
	}
	return nil
}

func (c *Client) VerifyAccess(ctx context.Context) error { _, err := c.runSSH(ctx, "true"); return err }

func accessGuards(in InterfaceOptions) string {
	var result strings.Builder
	for _, check := range InstallationChecks(in) {
		switch check.ID {
		case "privileges", "systemd", "platform", "existing":
			result.WriteString(check.Script + "\n")
		}
	}
	return result.String()
}
