package native

import "laz/internal/server/agent/provisioning/uninstall"

// CascadePackagesScript installs the client runtime without creating an inbound
// VPN, enrolling it in LazGate, changing the host's DNS or rebooting the host.
func CascadePackagesScript() string {
	return uninstall.PrepareScript(uninstall.AmneziaModule) + uninstall.PrepareScript(uninstall.AmneziaTools) + `set -eu
if command -v awg >/dev/null && command -v awg-quick >/dev/null; then
 for tool in curl sha256sum flock ipset ip iptables ip6tables; do
  if ! command -v "$tool" >/dev/null; then
   export DEBIAN_FRONTEND=noninteractive
   apt-get update
   apt-get install -y ca-certificates curl coreutils util-linux ipset iproute2 iptables
   break
  fi
 done
 exit 0
fi
` + awgSelectPlatformScript() + `
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y ca-certificates curl ipset iproute2 iptables dkms build-essential "linux-headers-$(uname -r)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fetch() { curl --proto '=https' --tlsv1.2 -fsSL --max-time 120 "$1" -o "$2"; printf '%s  %s\n' "$3" "$2" | sha256sum -c - >/dev/null; }
fetch "$tools_url" "$tmp/tools.deb" "$tools_sha256"
fetch "$dkms_url" "$tmp/dkms.deb" "$dkms_sha256"
apt-get install --no-install-recommends -y "$tmp/tools.deb" "$tmp/dkms.deb"
modprobe amneziawg
`
}
