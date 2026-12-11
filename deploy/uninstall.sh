#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
fail() { echo "Error: $*" >&2; exit 1; }
[[ $(id -u) == 0 ]] || { echo 'Run as root.' >&2; exit 1; }
root=/opt/lazgate
# Share the host lock with provisioning, cascades and release updates.
[[ ! -L /run/lazgate-host.lock ]] || fail 'Unsafe host lock.'
if [[ -e /run/lazgate-host.lock ]]; then
  [[ -f /run/lazgate-host.lock && $(stat -c '%u:%a' /run/lazgate-host.lock) == 0:600 ]] || fail 'Unsafe host lock.'
fi
if ! test /proc/self/fd/7 -ef /run/lazgate-host.lock; then exec 7>/run/lazgate-host.lock; fi
flock -w 300 7
# The update executor keeps its result outside the application tree.
[[ ! -e /var/lib/lazgate/update-block.json && ! -L /var/lib/lazgate/update-block.json ]] || fail 'Unfinished release update; retain its diagnostics before removing LazGate.'

sites=$root/caddy-sites
command -v flock >/dev/null || fail 'Install util-linux (flock) first.'
safe() {
  [[ -e $1 && ! -L $1 && $(stat -c %u "$1") == 0 ]] || fail "Unsafe managed path: $1"
  [[ -z $(find "$1" -maxdepth 0 -perm /022 -print) ]] || fail "Writable managed path: $1"
}
ufw_receipt=/var/lib/lazgate-installer/ufw.json
cleanup_panel_ufw() {
  if [[ -e $ufw_receipt ]]; then
    /var/lib/lazgate-installer/lazgate-installer -mode ufw-uninstall
  fi
}
if [[ -e $ufw_receipt || -L $ufw_receipt ]]; then
  safe /var/lib/lazgate-installer
  safe "$ufw_receipt"
  safe /var/lib/lazgate-installer/lazgate-installer
  python3 -c 'import json,sys; sys.exit(json.load(open(sys.argv[1]))["phase"] not in ("already_active","confirmed","rolled_back","failed"))' "$ufw_receipt" ||
    fail 'UFW verification or recovery is in progress. Wait for its result before uninstalling.'
fi
owned_caddy() {
  safe "$root/bin"; safe "$root/bin/caddy"
  [[ -x $root/bin/caddy ]] || fail 'Missing Caddy binary.'
  [[ -f $root/Caddyfile && ! -L $root/Caddyfile ]] || fail 'Unsafe Caddyfile.'
  local unit=/etc/systemd/system/lazgate-caddy.service
  safe "$unit"
  [[ -f $unit &&
     $(systemctl show -p FragmentPath --value lazgate-caddy.service) == "$unit" &&
     -z $(systemctl show -p DropInPaths --value lazgate-caddy.service) ]] || fail 'Unmanaged Caddy service; refusing removal.'
  grep -Fxq "ExecStart=$root/bin/caddy run --config $root/Caddyfile --adapter caddyfile" "$unit" || fail 'Unmanaged Caddy executable/config.'
  grep -Fxq "ExecReload=$root/bin/caddy reload --config $root/Caddyfile --adapter caddyfile" "$unit" || fail 'Unmanaged Caddy reload.'
  grep -Fxq 'User=lazgate-caddy' "$unit" || fail 'Unmanaged Caddy user.'
}
[[ -e $root ]] || { echo 'Nothing to uninstall.'; exit 0; }
safe "$root"; safe "$root/.lazgate-installation"
[[ ! -L $root && -f $root/.lazgate-installation && ! -L $root/.lazgate-installation && $(cat "$root/.lazgate-installation") == native-v1 ]] || {
  echo 'Not a native LazGate installation; refusing to delete it.' >&2; exit 1;
}
if [[ ! -e $sites && ! -L $sites ]]; then
  # Legacy installs need only a lock directory, not a config migration.
  owned_caddy
  mkdir -m 755 "$sites" || [[ -d $sites ]] || fail 'Cannot create Caddy lock directory.'
fi
safe "$sites"
[[ ! -L $sites/.web-lock ]] || fail 'Unsafe lock'
if [[ -e $sites/.web-lock ]]; then safe "$sites/.web-lock"; fi
exec 9>"$sites/.web-lock"
flock -x 9
remainder=$(find "$root" -mindepth 1 ! -path "$sites" ! -path "$sites/.web-lock" ! -path "$root/.lazgate-installation" -print -quit)
[[ -n $remainder ]] || { cleanup_panel_ufw; echo 'Nothing to uninstall (native lock skeleton retained).'; exit 0; }
owned_caddy
for path in "$root/bin" "$root/Caddyfile" "$root/caddy-sites"; do
  [[ ! -L $path ]] || fail "Refusing symlink: $path"
done
shared_caddy=0
if [[ -d $root/caddy-sites ]]; then
  shopt -s nullglob
  for fragment in "$root"/caddy-sites/*.caddy; do
    safe "$fragment"
    case $fragment in "$sites/lazgate.caddy"|"$sites/hysteria.caddy"|"$sites/masque.caddy") ;; *) fail 'Unknown Caddy fragment; refusing removal.';; esac
    [[ $fragment == "$root/caddy-sites/lazgate.caddy" ]] || shared_caddy=1
  done
  shopt -u nullglob
fi
echo 'This removes the LazGate app, databases, keys and secrets in /opt/lazgate.'
if [[ $shared_caddy == 1 ]]; then
  echo 'Other Caddy fragments exist: shared Caddy, its user, unit and TLS data will be preserved.'
else
  echo 'No other Caddy fragments exist: dedicated Caddy and its TLS data will also be removed.'
fi
echo 'Other services, Caddy installations and Docker resources are not touched.'
if [[ ${LAZ_FORCE:-0} != 1 ]]; then
  printf 'Type delete to continue: ' >/dev/tty
  IFS= read -r answer </dev/tty
  [[ $answer == delete ]] || exit 1
fi
if [[ -e /etc/systemd/system/lazgate-updater.service ]]; then
  safe /etc/systemd/system/lazgate-updater.service
  [[ -z $(systemctl show -p DropInPaths --value lazgate-updater.service) ]] || fail 'Unmanaged updater override.'
  grep -Fxq 'ExecStart=/opt/lazgate/bin/lazgate-updater' /etc/systemd/system/lazgate-updater.service || fail 'Unmanaged updater service.'
  systemctl disable --now lazgate-updater.service
  rm /etc/systemd/system/lazgate-updater.service
  rm -f -- "$root/bin/lazgate-updater"
fi
if [[ $shared_caddy == 1 ]]; then
  safe "$root/Caddyfile"
  expected_config=$(printf '{\n  servers {\n    protocols h1 h2\n  }\n}\nimport %s/caddy-sites/*.caddy\n' "$root")
  [[ $(cat "$root/Caddyfile") == "$expected_config" ]] || fail 'Shared Caddyfile must first be migrated by Hysteria Prepare to the managed h1/h2 import configuration.'
  route=$root/caddy-sites/lazgate.caddy
  backup=
  restore_route() {
    if [[ -n $backup && -f $backup ]]; then mv -f -- "$backup" "$route"; fi
  }
  trap restore_route EXIT
  if [[ -e $route || -L $route ]]; then
    [[ -f $route && ! -L $route ]] || fail 'Unsafe LazGate fragment.'
    backup=$(mktemp "$root/caddy-sites/.lazgate-remove.XXXXXX")
    mv -- "$route" "$backup"
  fi
  runuser -u lazgate-caddy -- env HOME="$root/caddy" XDG_DATA_HOME="$root/caddy/data" XDG_CONFIG_HOME="$root/caddy/config" \
    "$root/bin/caddy" validate --config "$root/Caddyfile" --adapter caddyfile || fail 'Caddy validation failed; LazGate route restored.'
  if ! systemctl reload lazgate-caddy.service; then
    restore_route
    systemctl reload lazgate-caddy.service || true
    fail 'Caddy reload failed; LazGate route restored and app retained.'
  fi
  [[ -z $backup ]] || rm -f -- "$backup"
  trap - EXIT
  systemctl disable --now lazgate.service
  rm -f /etc/systemd/system/lazgate.service
  rm -f -- "$root/bin/laz" "$root/.env" "$root/version"
  rm -rf -- "$root/data" "$root/keys"
  users=(lazgate)
else
  systemctl disable --now lazgate-caddy.service lazgate.service
  rm -f /etc/systemd/system/lazgate.service /etc/systemd/system/lazgate-caddy.service
  find "$root" -mindepth 1 -maxdepth 1 ! -name caddy-sites ! -name .lazgate-installation -exec rm -rf -- {} +
  find "$sites" -mindepth 1 -maxdepth 1 ! -name .web-lock -exec rm -rf -- {} +
  users=(lazgate lazgate-caddy)
fi
cleanup_panel_ufw
systemctl daemon-reload
systemctl reset-failed lazgate.service lazgate-caddy.service 2>/dev/null || true
for user in "${users[@]}"; do
  if id "$user" >/dev/null 2>&1; then userdel "$user"; fi
  if getent group "$user" >/dev/null; then groupdel "$user"; fi
done
# Reuse the saved, hash-verified lifecycle procedure for update metadata and
# shared provenance. Old releases without update state need no new procedure.
if [[ -f /var/lib/lazgate/components.json ]]; then
  python3 - <<'LAZGATE_UPDATE_CLEANUP'
import hashlib,json,os,pathlib,re,stat
root='/var/lib/lazgate'
for path in [root,root+'/components.json',root+'/uninstallers',root+'/uninstallers/caddy']:
 if os.path.islink(path): raise RuntimeError('unsafe saved lifecycle path')
r=json.load(open(root+'/components.json'))
versions=r['components'].get('caddy',{}).get('versions',{})
for version in versions:
 if not re.fullmatch(r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)',version): raise RuntimeError('invalid procedure version')
if versions:
 version=max(versions,key=lambda v:tuple(map(int,v.split('.'))))
 if tuple(map(int,version.split('.'))) >= (1,0,0):
  path=root+'/uninstallers/caddy/'+version+'.sh'
  info=os.lstat(path)
  if not stat.S_ISREG(info.st_mode) or info.st_uid!=0 or stat.S_IMODE(info.st_mode)!=0o700: raise RuntimeError('unsafe lifecycle procedure')
  if hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()!=versions[version]: raise RuntimeError('lifecycle checksum mismatch')
  os.execv('/bin/sh',['/bin/sh',path,'cleanup-panel-update-data'])
LAZGATE_UPDATE_CLEANUP
fi
echo 'LazGate uninstalled. Shared system packages were left installed.'
