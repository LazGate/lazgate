package native

import (
	"context"
	"fmt"
	"laz/internal/common/firewall"
)

func (c *Client) PrepareManagedInterface(ctx context.Context, input InterfaceOptions) error {
	_, err := c.runSSH(ctx, prepareManagedInterfaceScript(input))
	return err
}

func (c *Client) ReadConfiguration(ctx context.Context) (ConfigurationDocument, error) {
	raw, err := c.runSSH(ctx, "sudo -n cat /etc/amnezia/amneziawg/awg0.conf")
	if err != nil {
		return ConfigurationDocument{}, err
	}
	return DecodeConfiguration(raw)
}

func prepareManagedInterfaceScript(s InterfaceOptions) string {
	return fmt.Sprintf(`set -eu
sudo -n sh -s <<'AWG_COMMAND'
set -eu
umask 077
conf=/etc/amnezia/amneziawg/awg0.conf
if [ ! -f /var/lib/lazgate-amnezia-agent/provision/handed-off ]; then
 # Preserve the interface identity while replacing only installation-owned hooks.
 systemctl stop awg-quick@awg0
 awk '/^\[Peer\]/{exit} !/^(PostUp|PostDown|SaveConfig)[[:space:]]*=/{print}' "$conf" > "$conf.lazgate-tmp"
 if test -f %[3]s; then
 cat >> "$conf.lazgate-tmp" <<HOOKS
PostUp = iptables -w 5 -t nat -C POSTROUTING -s %[2]s ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE || iptables -w 5 -t nat -A POSTROUTING -s %[2]s ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
PostDown = iptables -w 5 -t nat -D POSTROUTING -s %[2]s ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
HOOKS
 else
 cat >> "$conf.lazgate-tmp" <<'LZ_DIRECT'
PreUp = %[4]s
LZ_DIRECT
 nic=$(ip -4 route get 1.1.1.1 | awk '{for(i=1;i<=NF;i++)if($i=="dev"){print $(i+1);exit}}')
 case "$nic" in ''|*[!a-zA-Z0-9_.:-]*) exit 1;; esac
 cat >> "$conf.lazgate-tmp" <<HOOKS
PostUp = if [ "\$(cat /proc/sys/net/ipv6/conf/all/disable_ipv6 2>/dev/null)" = 0 ]; then ip6tables -I INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT; fi; iptables -I INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT; iptables -I FORWARD -i awg0 -s %[2]s -m comment --comment lazgate-awg -j ACCEPT; iptables -I FORWARD -o awg0 -d %[2]s -m conntrack --ctstate ESTABLISHED,RELATED -m comment --comment lazgate-awg -j ACCEPT; iptables -t nat -A POSTROUTING -s %[2]s -o $nic -m comment --comment lazgate-awg -j MASQUERADE
PostDown = if [ "\$(cat /proc/sys/net/ipv6/conf/all/disable_ipv6 2>/dev/null)" = 0 ]; then ip6tables -D INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT; fi; iptables -D INPUT -p udp --dport %[1]d -m comment --comment lazgate-awg -j ACCEPT; iptables -D FORWARD -i awg0 -s %[2]s -m comment --comment lazgate-awg -j ACCEPT; iptables -D FORWARD -o awg0 -d %[2]s -m conntrack --ctstate ESTABLISHED,RELATED -m comment --comment lazgate-awg -j ACCEPT; iptables -t nat -D POSTROUTING -s %[2]s -o $nic -m comment --comment lazgate-awg -j MASQUERADE
HOOKS
 fi
 chmod 600 "$conf.lazgate-tmp"
 mv "$conf.lazgate-tmp" "$conf"
 # These files contain the sample users' private keys. The server key files stay intact.
 if test -d /root/awg; then
 find /root/awg -maxdepth 1 -type f \( -name 'my_phone*' -o -name 'my_laptop*' \) -delete
 find /root/awg/keys -maxdepth 1 -type f \( -name 'my_phone*' -o -name 'my_laptop*' \) -delete
 fi
 touch /var/lib/lazgate-amnezia-agent/provision/handed-off
fi

AWG_COMMAND`, s.ListenPort, s.Subnet, firewall.AmneziaUFWMarker, firewall.RequireDirectMode)
}
