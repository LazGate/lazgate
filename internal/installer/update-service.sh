# Install the root bridge without changing the server's service user or secrets.
# requires:
case "$(uname -m)" in x86_64) update_arch=amd64;; aarch64|arm64) update_arch=arm64;; *) exit 1;; esac
: "${LAZGATE_UPDATE_ASSETS:?verified release artifact directory is required}"
test ! -L /opt/lazgate/bin/lazgate-updater
test ! -L /etc/systemd/system/lazgate-updater.service
install -m 755 "$LAZGATE_UPDATE_ASSETS/lazgate-updater-linux-$update_arch" /opt/lazgate/bin/lazgate-updater
update_unit=$(mktemp /etc/systemd/system/.lazgate-updater.XXXXXX)
trap 'rm -f "$update_unit"' EXIT
cat >"$update_unit" <<'UNIT'
[Unit]
Description=LazGate local release update service
After=network-online.target
[Service]
User=root
Group=root
ExecStart=/opt/lazgate/bin/lazgate-updater
RuntimeDirectory=lazgate-updater
RuntimeDirectoryMode=0755
UMask=0007
Restart=on-failure
[Install]
WantedBy=multi-user.target
UNIT
chmod 644 "$update_unit"
mv "$update_unit" /etc/systemd/system/lazgate-updater.service
trap - EXIT
systemctl daemon-reload
systemctl enable lazgate-updater.service
systemctl restart lazgate-updater.service
