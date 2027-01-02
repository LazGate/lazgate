package managedweb

import (
	"encoding/base64"
	"fmt"
	"laz/internal/common/util"
	"strings"
)

const HTTPSPort = 443

const rootContents = `{
  servers {
    protocols h1 h2
  }
}
import /opt/lazgate/caddy-sites/*.caddy
`

const common = `set -eu
umask 077
root=/opt/lazgate
sites=$root/caddy-sites
unit=/etc/systemd/system/lazgate-caddy.service
fail() { echo "$*" >&2; exit 1; }
safe() {
  [ -e "$1" ] && [ ! -L "$1" ] || fail "Unsafe managed path: $1"
  [ "$(stat -c %u "$1")" = 0 ] || fail "Unowned managed path: $1"
  [ -z "$(find "$1" -maxdepth 0 -perm /022 -print)" ] || fail "Writable managed path: $1"
}
owned() {
  safe "$root"; safe "$root/bin"; safe "$root/bin/caddy"; safe "$root/.lazgate-installation"; safe "$unit"
  [ "$(cat "$root/.lazgate-installation")" = native-v1 ] || fail 'Unknown installation'
  [ -x "$root/bin/caddy" ] || fail 'Missing Caddy binary'
  [ "$(systemctl show -p FragmentPath --value lazgate-caddy.service)" = "$unit" ] || fail 'Foreign Caddy service'
  [ -z "$(systemctl show -p DropInPaths --value lazgate-caddy.service)" ] || fail 'Caddy service overrides'
  grep -Fxq 'ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile' "$unit" || fail 'Foreign Caddy command'
  grep -Fxq 'ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile' "$unit" || fail 'Foreign Caddy reload'
  grep -Fxq 'User=lazgate-caddy' "$unit" || fail 'Foreign Caddy user'
  [ -f "$root/Caddyfile" ] && [ ! -L "$root/Caddyfile" ] || fail 'Unsafe Caddyfile'
}
root_config() {
cat <<'LAZGATE_ROOT'
` + rootContents + `LAZGATE_ROOT
}
prepared() {
  safe "$root/Caddyfile"; safe "$sites"
  [ "$(cat "$root/Caddyfile")" = "$(root_config)" ] || fail 'Shared Caddy preparation required'
  for fragment in "$sites"/*.caddy; do
    if [ ! -e "$fragment" ] && [ ! -L "$fragment" ]; then continue; fi
    safe "$fragment"
    case "$fragment" in "$sites/lazgate.caddy"|"$sites/hysteria.caddy"|"$sites/masque.caddy"|"$sites/shoes.caddy") ;; *) fail 'Unknown Caddy fragment';; esac
  done
}
legacy_sites() {
  safe "$sites"; safe "$sites/.web-lock"
  [ -d "$sites" ] && [ -f "$sites/.web-lock" ] || fail 'Invalid legacy migration directory'
  for path in "$sites"/* "$sites"/.[!.]* "$sites"/..?*; do
    if [ ! -e "$path" ] && [ ! -L "$path" ]; then continue; fi
    [ "$path" = "$sites/.web-lock" ] || fail 'Unexpected legacy migration artifact'
  done
}
panel_domain() {
  awk '
    NF {
      n++; $1=$1
      if (n==1) {
        domain=$1; sub(/,$/,"",domain)
        if (domain !~ /^[A-Za-z0-9.-]+$/ || $0!=domain ", admin." domain ", client." domain " {") exit 1
      }
      else if (n==2 && $0!="encode zstd gzip") exit 1
      else if (n==3 && $0!="header X-Robots-Tag \"noindex, nofollow, noarchive\"") exit 1
      else if (n==4 && $0!="reverse_proxy 127.0.0.1:8088 {") exit 1
      else if (n==5 && $0!="header_up X-Forwarded-For {http.request.remote.host}") exit 1
      else if (n==6 && $0!="header_up X-Forwarded-Proto {http.request.scheme}") exit 1
      else if (n==7 && $0!="header_up -Forwarded") exit 1
      else if (n==8 && $0!="header_up -X-Real-IP") exit 1
      else if (n==9 && $0!="header_up -True-Client-IP") exit 1
      else if (n>=10 && $0!="}") exit 1
    }
    END { if(n!=11) exit 1; print tolower(domain) }
  ' "$1"
}
check_panel_domain() {
  [ -f "$sites/lazgate.caddy" ] || return 0
  panel=$(panel_domain "$sites/lazgate.caddy") || fail 'Unknown panel fragment'
  case "$1" in "$panel"|"admin.$panel"|"client.$panel") fail 'VPN domain conflicts with panel domain';; esac
}
lock() {
  [ ! -L "$sites/.web-lock" ] || fail 'Unsafe lock'
  if [ -e "$sites/.web-lock" ]; then safe "$sites/.web-lock"; fi
  exec 9>"$sites/.web-lock"
  flock -x 9
}
validate() {
  HOME="$tx" XDG_DATA_HOME="$tx/data" XDG_CONFIG_HOME="$tx/config" \
    "$root/bin/caddy" validate --config "$root/Caddyfile" --adapter caddyfile >&2
}
reload() { systemctl reload lazgate-caddy.service >&2; }
`

// ProbeScript is read-only and emits exactly managed or standalone on stdout.
const ProbeScript = common + `
if [ ! -e "$root/.lazgate-installation" ] && [ ! -L "$root/.lazgate-installation" ] &&
   [ ! -e "$root/Caddyfile" ] && [ ! -L "$root/Caddyfile" ] &&
   [ ! -e "$root/bin/caddy" ] && [ ! -L "$root/bin/caddy" ] &&
   [ ! -e "$sites" ] && [ ! -L "$sites" ] && [ ! -e "$unit" ] && [ ! -L "$unit" ]; then
  printf 'standalone\n'; exit 0
fi
# Full uninstall retains the lock inode so concurrent waiters cannot split locks.
if [ ! -e "$root/Caddyfile" ] && [ ! -L "$root/Caddyfile" ] &&
   [ ! -e "$root/bin" ] && [ ! -L "$root/bin" ] &&
   [ ! -e "$unit" ] && [ ! -L "$unit" ]; then
  safe "$root"; safe "$root/.lazgate-installation"; safe "$sites"; safe "$sites/.web-lock"
  [ -f "$root/.lazgate-installation" ] && [ "$(cat "$root/.lazgate-installation")" = native-v1 ] || fail 'Unknown installation skeleton'
  [ -d "$sites" ] && [ -f "$sites/.web-lock" ] || fail 'Invalid installation skeleton'
  for path in "$root"/* "$root"/.[!.]* "$root"/..?*; do
    if [ ! -e "$path" ] && [ ! -L "$path" ]; then continue; fi
    case "$path" in "$root/.lazgate-installation"|"$sites") ;; *) fail 'Partial LazGate uninstall';; esac
  done
  for path in "$sites"/* "$sites"/.[!.]* "$sites"/..?*; do
    if [ ! -e "$path" ] && [ ! -L "$path" ]; then continue; fi
    [ "$path" = "$sites/.web-lock" ] || fail 'Partial shared Caddy uninstall'
  done
  printf 'standalone\n'; exit 0
fi
owned
if [ "$(cat "$root/Caddyfile")" = "$(root_config)" ]; then
  prepared
  if [ -e "$sites/lazgate.caddy" ]; then panel_domain "$sites/lazgate.caddy" >/dev/null || fail 'Unknown panel fragment'; fi
else
  owner=$(stat -c %U "$root/Caddyfile")
  case "$owner" in root|lazgate-caddy) ;; *) fail 'Unowned legacy config';; esac
  [ -z "$(find "$root/Caddyfile" -maxdepth 0 -perm /022 -print)" ] || fail 'Writable legacy config'
  panel_domain "$root/Caddyfile" >/dev/null || fail 'Unknown legacy config'
  if [ -e "$sites" ] || [ -L "$sites" ]; then legacy_sites; fi
fi
printf 'managed\n'
`

// PrepareScript is installation-only: the agent never writes the root config.
const PrepareScript = common + `
owned
if [ -e "$sites" ] || [ -L "$sites" ]; then safe "$sites"; else install -d -m 755 -o root -g root "$sites"; fi
lock
if [ "$(cat "$root/Caddyfile")" = "$(root_config)" ]; then prepared; exit 0; fi
legacy_sites
owner=$(stat -c %U "$root/Caddyfile")
case "$owner" in root|lazgate-caddy) ;; *) fail 'Unowned legacy config';; esac
[ -z "$(find "$root/Caddyfile" -maxdepth 0 -perm /022 -print)" ] || fail 'Writable legacy config'
panel_domain "$root/Caddyfile" >/dev/null || fail 'Unknown legacy config'
tx=$(mktemp -d "$sites/.prepare.XXXXXX")
cp -p "$root/Caddyfile" "$tx/root.previous"
rollback() {
  status=$?
  trap - EXIT HUP INT TERM
  if [ "$status" != 0 ]; then
    mv -f "$tx/root.previous" "$root/Caddyfile"
    rm -f "$sites/lazgate.caddy"
    reload || echo 'Caddy migration rollback reload failed' >&2
  fi
  rm -rf "$tx"
  exit "$status"
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
install -m 644 -o root -g root "$tx/root.previous" "$sites/lazgate.caddy"
root_config >"$tx/root.next"
chmod 644 "$tx/root.next"
mv -f "$tx/root.next" "$root/Caddyfile"
validate && reload
`

const routeStart = common + routeOwnership + `
owned
prepared
lock
prepared
if [ -f "$sites/hysteria.caddy" ]; then verify_route_owner "$sites/hysteria.caddy" hysteria; fi
tx=$(mktemp -d "$sites/.web.XXXXXX")
had_route=0
if [ -f "$sites/hysteria.caddy" ]; then
  cp -p "$sites/hysteria.caddy" "$tx/previous"
  had_route=1
fi
rollback() {
  status=$?
  trap - EXIT HUP INT TERM
  if [ "$status" != 0 ]; then
    if [ "$had_route" = 1 ]; then mv -f "$tx/previous" "$sites/hysteria.caddy"; else rm -f "$sites/hysteria.caddy"; fi
    reload || echo 'Caddy route rollback reload failed' >&2
  fi
  rm -rf "$tx"
  exit "$status"
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
`

func ApplyScript(domain string, proxy bool) (string, error) {
	if !util.PublicDomain(domain) {
		return "", fmt.Errorf("invalid Hysteria web domain")
	}
	domain = strings.ToLower(domain)
	https := "respond 404"
	if proxy {
		https = "reverse_proxy " + HTTPAddress
	}
	return routeStart + `
check_panel_domain '` + domain + `'
route_domain_available '` + domain + `' "$sites/hysteria.caddy"
cat >"$tx/next" <<'LAZGATE_HYSTERIA'
# LazGate route owner: hysteria
http://` + domain + ` {
  handle /.well-known/acme-challenge/* {
    reverse_proxy ` + HysteriaACMEAddress + `
  }
  handle {
    redir https://` + domain + `{uri} permanent
  }
}
https://` + domain + ` {
  ` + https + `
}
LAZGATE_HYSTERIA
chmod 644 "$tx/next"
mv -f "$tx/next" "$sites/hysteria.caddy"
validate && reload
`, nil
}

const RemoveScript = common + `
[ ! -L "$sites" ] && [ ! -L "$sites/hysteria.caddy" ] || fail 'Unsafe route path'
if [ ! -e "$sites/hysteria.caddy" ]; then exit 0; fi
` + routeStart + `
rm -f "$sites/hysteria.caddy"
validate && reload
`

// SnapshotScript preserves the exact prior route for a later runtime rollback.
const SnapshotScript = common + `
owned
prepared
lock
if [ -f "$sites/hysteria.caddy" ]; then cat "$sites/hysteria.caddy"; fi
`

const routeBackup = common + `
owned
prepared
lock
saved=$sites/.hysteria-settings-previous
[ ! -L "$saved" ] || fail 'Unsafe route backup'
if [ -e "$saved" ]; then safe "$saved"; fi
`

// BackupScript starts a durable route snapshot paired with the VPN config backup.
const BackupScript = routeBackup + `
pending=$(mktemp "$sites/.route-backup.XXXXXX")
trap 'rm -f "$pending"' EXIT
if [ -f "$sites/hysteria.caddy" ]; then cat "$sites/hysteria.caddy" >"$pending"; fi
mv -f "$pending" "$saved"
cat "$saved"
`

// ReadBackupScript resumes a pending apply without replacing its original route.
const ReadBackupScript = routeBackup + `
[ -f "$saved" ] || fail 'Pending VPN rollback has no paired Caddy route backup'
cat "$saved"
`

const ClearBackupScript = routeBackup + `
rm -f "$saved"
`

// RestoreScript restores a trusted snapshot obtained with SnapshotScript.
func RestoreScript(snapshot []byte) string {
	if len(snapshot) == 0 {
		return RemoveScript
	}
	return routeStart + "\nprintf '%s' '" + base64.StdEncoding.EncodeToString(snapshot) + "' | base64 -d >\"$tx/next\"\nchmod 644 \"$tx/next\"\nmv -f \"$tx/next\" \"$sites/hysteria.caddy\"\nvalidate && reload\n"
}
