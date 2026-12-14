package native

import (
	"context"
)

func (c *Client) SeedSnapshot(ctx context.Context) error {
	_, err := c.runSSH(ctx, seedSnapshotScript)
	return err
}

func (c *Client) InstallRestoreHook(ctx context.Context) error {
	_, err := c.runSSH(ctx, installRestoreHookScript)
	return err
}

const seedSnapshotScript = `set -eu
sudo -n sh -s <<'AWG_COMMAND'
set -eu
umask 077
install -d -m 700 /var/lib/lazgate-amnezia-agent/awg
if [ ! -s /var/lib/lazgate-amnezia-agent/awg/awg0.conf ]; then
 awg showconf awg0 > /var/lib/lazgate-amnezia-agent/awg/awg0.conf.tmp
 sed -i -E '/^[[:space:]]*I[1-5][[:space:]]*=[[:space:]]*$/d' /var/lib/lazgate-amnezia-agent/awg/awg0.conf.tmp
 chmod 600 /var/lib/lazgate-amnezia-agent/awg/awg0.conf.tmp
 mv /var/lib/lazgate-amnezia-agent/awg/awg0.conf.tmp /var/lib/lazgate-amnezia-agent/awg/awg0.conf
fi

AWG_COMMAND`

const installRestoreHookScript = `set -eu
sudo -n sh -s <<'AWG_COMMAND'
set -eu
umask 077
install -d -m 755 /etc/systemd/system/awg-quick@awg0.service.d
cat > /etc/systemd/system/awg-quick@awg0.service.d/lazgate.conf <<'DROPIN'
[Service]
ExecStartPost=/usr/bin/awg syncconf awg0 /var/lib/lazgate-amnezia-agent/awg/awg0.conf
DROPIN
systemctl daemon-reload

AWG_COMMAND`
