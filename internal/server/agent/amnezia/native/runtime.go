package native

import (
	"context"
	"fmt"
	"laz/internal/common/firewall"
)

func (c *Client) Verify(ctx context.Context, input InterfaceOptions) error {
	_, err := c.runSSH(ctx, awgVerifyScript(input))
	return err
}

func (c *Client) StartInterface(ctx context.Context) error {
	_, err := c.runSSH(ctx, startInterfaceScript)
	return err
}

func awgVerifyScript(s InterfaceOptions) string {
	return fmt.Sprintf(`set -eu
sudo -n awg --version >/dev/null
sudo -n modprobe amneziawg
sudo -n systemctl is-active --quiet awg-quick@awg0
ip link show awg0 >/dev/null
test "$(sudo -n awg show awg0 listen-port)" = %d
test "$(cat /proc/sys/net/ipv4/ip_forward)" = 1
expected=$(sudo -n awk '/^HeaderProtectionKey = / {print $3}' /etc/amnezia/amneziawg/awg0.conf)
actual=$(sudo -n awg showconf awg0 | awk '/^HeaderProtectionKey = / {print $3}')
test -n "$expected" && test "$actual" = "$expected" || { echo 'Loaded module did not confirm HeaderProtectionKey' >&2; exit 1; }
if ! test -f %[3]s; then
sudo -n iptables -C INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT
if [ "$(cat /proc/sys/net/ipv6/conf/all/disable_ipv6 2>/dev/null)" = 0 ]; then
 sudo -n ip6tables -C INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT
fi
sudo -n iptables -C FORWARD -i awg0 -s %[2]s -m comment --comment lazgate-awg -j ACCEPT
fi
sudo -n iptables -t nat -S POSTROUTING | grep -F -- '-s %[2]s' | grep -q -- '--comment lazgate-awg -j MASQUERADE'
sudo -n systemctl is-active --quiet lazgate-amnezia-agent
`, s.ListenPort, s.Subnet, firewall.AmneziaUFWMarker)
}

const startInterfaceScript = `set -eu
sudo -n sh -s <<'AWG_COMMAND'
set -eu
umask 077
systemctl enable awg-quick@awg0 >/dev/null
systemctl start awg-quick@awg0

AWG_COMMAND`
