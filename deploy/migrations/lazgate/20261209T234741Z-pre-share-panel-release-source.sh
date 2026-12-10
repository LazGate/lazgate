# requires: lazgate/20261202T221722Z-pre-install-update-service.sh
(
    set -eu
    # systemd reads this environment for a root service. Trust the file and its parents.
    test -f /opt/lazgate/.env
    for path in /opt /opt/lazgate /opt/lazgate/.env; do
        test ! -L "$path"
        test "$(stat -c %u "$path")" = 0
        test -z "$(find "$path" -maxdepth 0 -perm /022 -print)"
    done
    unit=/etc/systemd/system/lazgate-updater.service
    test -f "$unit" && test ! -L "$unit" || exit 1
    test "$(stat -c %u "$unit")" = 0
    grep -Fxq 'ExecStart=/opt/lazgate/bin/lazgate-updater' "$unit"
    if ! grep -Fxq 'EnvironmentFile=/opt/lazgate/.env' "$unit"; then
        tmp=$(mktemp /etc/systemd/system/.lazgate-updater.XXXXXX)
        trap 'rm -f "$tmp"' EXIT
        sed '/^ExecStart=\/opt\/lazgate\/bin\/lazgate-updater$/i\
EnvironmentFile=/opt/lazgate/.env
' "$unit" >"$tmp"
        chmod 644 "$tmp"
        mv "$tmp" "$unit"
    fi
    systemctl daemon-reload
)
