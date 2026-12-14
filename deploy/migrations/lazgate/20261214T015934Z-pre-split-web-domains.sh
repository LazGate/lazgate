# requires: lazgate/20261209T234741Z-pre-share-panel-release-source.sh
(
    set -euo pipefail
    root=/opt/lazgate
    sites=$root/caddy-sites
    panel=$sites/lazgate.caddy
    for path in /opt "$root" "$sites" "$panel" "$root/.env" "$root/Caddyfile" "$root/bin" "$root/bin/caddy"; do
        test ! -L "$path" && test "$(stat -c %u "$path")" = 0 && test -z "$(find "$path" -maxdepth 0 -perm /022 -print)" || exit 1
    done
    domain=$(sed -n 's|^LAZ_PUBLIC_BASE_URL=https://\([a-zA-Z0-9.-]*\)$|\1|p' "$root/.env")
    [[ $domain =~ ^[a-zA-Z0-9.-]+$ && ${#domain} -le 246 ]] || exit 1
    test ! -L "$sites/.web-lock"
    exec 9>>"$sites/.web-lock"
    flock -x 9
    for other in "$sites/hysteria.caddy" "$sites/masque.caddy"; do
        if [[ -f $other ]]; then
            for host in "admin.$domain" "client.$domain"; do
                if grep -Fxiq -e "http://$host {" -e "https://$host {" "$other"; then
                    echo "VPN already uses $host" >&2
                    exit 1
                fi
            done
        fi
    done
    tx=$(mktemp -d "$sites/.split.XXXXXXXX")
    trap 'rm -f "$tx/old" "$tx/new"; rmdir "$tx"' EXIT
    cat >"$tx/new" <<EOF
$domain, admin.$domain, client.$domain {
  encode zstd gzip
  header X-Robots-Tag "noindex, nofollow, noarchive"
  reverse_proxy 127.0.0.1:8088 {
    header_up X-Forwarded-For {http.request.remote.host}
    header_up X-Forwarded-Proto {http.request.scheme}
    header_up -Forwarded
    header_up -X-Real-IP
    header_up -True-Client-IP
  }
}
EOF
    if ! cmp -s "$tx/new" "$panel"; then
        # Only replace an exact managed route. Refuse unrelated local edits.
        if ! cmp -s "$panel" <(printf '%s {\n' "$domain"; tail -n +2 "$tx/new") &&
           ! cmp -s "$panel" <(printf '%s {\n' "$domain"; sed -n '2,3p' "$tx/new"; printf '  reverse_proxy 127.0.0.1:8088\n}\n'); then
            echo 'Unknown panel Caddy route' >&2
            exit 1
        fi
        cp -p "$panel" "$tx/old"
        chown root:lazgate-caddy "$tx/new"
        chmod 640 "$tx/new"
        mv "$tx/new" "$panel"
    fi
    # Always reload on retry, including after an interruption following rename.
    if ! runuser -u lazgate-caddy -- env HOME="$root/caddy" XDG_DATA_HOME="$root/caddy/data" XDG_CONFIG_HOME="$root/caddy/config" "$root/bin/caddy" validate --config "$root/Caddyfile" --adapter caddyfile ||
       ! systemctl reload lazgate-caddy.service; then
        if [[ -f $tx/old ]]; then
            mv "$tx/old" "$panel"
            systemctl reload lazgate-caddy.service
        fi
        exit 1
    fi
)
