#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

# Send only trusted source locations to the operation journal. Shell expansion,
# credentials and diagnostics stay in the private executor.
journal_action() {
  if [[ -n ${LAZ_ACTION_FD:-} ]]; then printf 'begin %s %s\n' "${BASH_LINENO[0]}" "$(wc -c <"$LAZ_INSTALLER_STATE/diagnostic.private.log")" >&"$LAZ_ACTION_FD"; fi
}
journal_done() {
  if [[ -n ${LAZ_ACTION_FD:-} ]]; then printf 'done %s\n' "$(wc -c <"$LAZ_INSTALLER_STATE/diagnostic.private.log")" >&"$LAZ_ACTION_FD"; fi
}

fail() { echo "Error: $*" >&2; printf '%s\n' "$*" >"${LAZ_INSTALLER_STATE:?}/error.txt"; exit 1; }
journal_action 'Check the operating system and installer prerequisites'
[[ $(id -u) == 0 ]] || fail 'Run as root.'
[[ $(uname -s) == Linux && -d /run/systemd/system ]] || fail 'Linux with running systemd is required.'
command -v apt-get >/dev/null || fail 'Debian/Ubuntu with apt-get is required.'
case $(uname -m) in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) fail 'Supported architectures: amd64, arm64.' ;;
esac
root=/opt/lazgate
sites=$root/caddy-sites
command -v flock >/dev/null || fail 'Install util-linux (flock) first.'
journal_done
# Generated companion asset; checked separately by installer-check.
# shellcheck source=/dev/null
source "$(dirname "$0")/host-lock.sh"
safe() {
  [[ -e $1 && ! -L $1 && $(stat -c %u "$1") == 0 ]] || fail "Unsafe managed path: $1"
  [[ -z $(find "$1" -maxdepth 0 -perm /022 -print) ]] || fail "Writable managed path: $1"
}
lock() {
  [[ ! -L $sites/.web-lock ]] || fail 'Unsafe lock'
  if [[ -e $sites/.web-lock ]]; then safe "$sites/.web-lock"; fi
  exec 9>"$sites/.web-lock"
  flock -x 9
}

shared_caddy=0
fresh_root=1
caddy_config() {
  cat <<EOF
{
  servers {
    protocols h1 h2
  }
}
import $root/caddy-sites/*.caddy
EOF
}
check_hysteria_domain() {
  [[ $shared_caddy == 1 ]] || return 0
  local hysteria_domain fragment candidate
  for fragment in "$sites/hysteria.caddy" "$sites/masque.caddy"; do
  [[ -f $fragment ]] || continue
  hysteria_domain=$(sed -n 's|^http://\([a-zA-Z0-9.-][a-zA-Z0-9.-]*\) {$|\1|p' "$fragment")
  [[ -n $hysteria_domain && $hysteria_domain != *$'\n'* ]] || fail 'Unknown VPN fragment format; cannot safely check panel domain.'
  for candidate in "$domain" "admin.$domain" "client.$domain"; do
    [[ $(printf '%s' "$candidate" | tr '[:upper:]' '[:lower:]') != "$(printf '%s' "$hysteria_domain" | tr '[:upper:]' '[:lower:]')" ]] || fail "VPN domain conflicts with $candidate."
  done
  done
}

phase=${1:?phase required}
state=${LAZ_INSTALLER_STATE:?state directory required}
domain=${LAZ_DOMAIN:?}
: "${LAZ_NAME:?}"
timezone=${LAZ_TIMEZONE:?}
version=${LAZ_INSTALLER_RELEASE:?}
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || fail 'Installer must be bound to a release.'
trap 'printf "Stage %s failed at line %s (exit %s). Inspect diagnostic.private.log on the VPS.\n" "$phase" "$LINENO" "$?" >"$state/error.txt"' ERR
if [[ $phase == preflight || $phase == reserve ]]; then
journal_action 'Check installation directories, services and ports'
  [[ $(systemctl show -p LoadState --value caddy.service) == not-found ]] || fail 'An unrelated caddy.service exists.'
if [[ -e $root || -L $root ]]; then
  fresh_root=0
  safe "$root"; safe "$root/.lazgate-installation"; safe "$sites"
  [[ ! -L $root && -f $root/.lazgate-installation && ! -L $root/.lazgate-installation &&
     $(cat "$root/.lazgate-installation") == native-v1 ]] || fail "Unmanaged $root; refusing to overwrite it."
  lock
  # Full uninstall retains this minimal skeleton to preserve the lock inode.
  remainder=$(find "$root" -mindepth 1 ! -path "$sites" ! -path "$sites/.web-lock" ! -path "$root/.lazgate-installation" -print -quit)
  if [[ -n $remainder ]]; then
  for path in "$root/bin" "$root/bin/caddy" "$root/Caddyfile"; do
    safe "$path"
  done
  [[ -x $root/bin/caddy ]] || fail 'Missing Caddy binary.'
  for fragment in "$sites"/*.caddy; do
    [[ -e $fragment || -L $fragment ]] || continue
    safe "$fragment"
    case $fragment in "$sites/lazgate.caddy"|"$sites/hysteria.caddy"|"$sites/masque.caddy") ;; *) fail 'Unknown Caddy fragment.';; esac
  done
  for path in .env data keys bin/laz version caddy-sites/lazgate.caddy; do
    [[ ! -e $root/$path && ! -L $root/$path ]] || fail "LazGate files remain ($path); back up and uninstall first."
  done
  [[ -f $sites/hysteria.caddy || -f $sites/masque.caddy ]] || fail 'No managed VPN fragment; refusing existing directory.'
  [[ $(cat "$root/Caddyfile") == "$(caddy_config)" ]] || fail 'Shared Caddyfile differs from the managed h1/h2 import configuration.'
  unit=/etc/systemd/system/lazgate-caddy.service
  [[ -f $unit && ! -L $unit && $(stat -c %u "$unit") == 0 &&
     -z $(find "$unit" -maxdepth 0 -perm /022 -print) &&
     $(systemctl show -p FragmentPath --value lazgate-caddy.service) == "$unit" &&
     -z $(systemctl show -p DropInPaths --value lazgate-caddy.service) ]] || fail 'Unmanaged shared Caddy service.'
  grep -Fxq "ExecStart=$root/bin/caddy run --config $root/Caddyfile --adapter caddyfile" "$unit" || fail 'Unmanaged Caddy executable/config.'
  grep -Fxq "ExecReload=$root/bin/caddy reload --config $root/Caddyfile --adapter caddyfile" "$unit" || fail 'Unmanaged Caddy reload.'
  grep -Fxq 'User=lazgate-caddy' "$unit" || fail 'Unmanaged Caddy service user.'
  id lazgate-caddy >/dev/null 2>&1 || fail 'Shared Caddy user is missing.'
  shared_caddy=1
  fi
fi
units=(lazgate.service)
users=(lazgate)
ports=(8088 9443)
if [[ $shared_caddy == 0 ]]; then
  units+=(lazgate-caddy.service)
  users+=(lazgate-caddy)
  ports+=(80 443 2019)
fi
for unit in "${units[@]}"; do
  [[ $(systemctl show -p LoadState --value "$unit") == not-found ]] || fail "$unit already exists."
done
for user in "${users[@]}"; do
  if id "$user" >/dev/null 2>&1; then fail "User $user already exists."; fi
done
command -v ss >/dev/null || fail 'Install iproute2 (ss) first.'
for port in "${ports[@]}"; do
  [[ -z $(ss -H -ltn "sport = :$port") ]] || fail "TCP port $port is occupied. Only owned shared Caddy left by native LazGate uninstall can be reused; unrelated/standalone Caddy is not converted."
done

  check_hysteria_domain
journal_done
  [[ $phase != preflight ]] || exit 0
fi
# This directory is private to the locked installer operation.
# shellcheck disable=SC1091
if [[ -f $state/plan ]]; then source "$state/plan"; fi
[[ $version == "$LAZ_INSTALLER_RELEASE" ]] || fail 'Saved plan belongs to a different release.'
if [[ $phase == reserve ]]; then
if [[ $fresh_root == 1 ]]; then
journal_action 'Reserve the installation directory'
  python3 "${LAZ_INSTALLER_RUNTIME:?}/reserve.py" "$state" "$root" || fail 'Cannot safely reserve installation root; inspect the reported ownership conflict.'
  lock
journal_done
fi

  shared_caddy=0
  [[ ! -f $sites/hysteria.caddy ]] || shared_caddy=1
  [[ ! -f $sites/masque.caddy ]] || shared_caddy=1
  printf 'shared_caddy=%q\n' "$shared_caddy" >"$state/plan"
  exit
fi
safe "$root"; safe "$root/.lazgate-installation"; safe "$sites"
lock
export DEBIAN_FRONTEND=noninteractive
tmp=$state/downloads
mkdir -p "$tmp"
fetch() { curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$1" -o "$2"; }

case "$phase" in
packages)
journal_action 'Update the package index'
LC_ALL=C apt-get update
journal_done
journal_action 'Install required system packages'
apt_progress=()
if [[ -n ${LAZ_ACTION_FD:-} ]]; then apt_progress=(-o "APT::Status-Fd=$LAZ_ACTION_FD"); fi
LC_ALL=C apt-get install "${apt_progress[@]}" -y --no-install-recommends ca-certificates curl jq openssl tar openssh-client
journal_done
;;
ufw)
if [[ ${LAZ_INSTALLER_ENABLE_UFW:-0} == 1 ]]; then
journal_action 'Prepare the UFW package'
  python3 "$LAZ_INSTALLER_RUNTIME/ufw_activation.py" package panel
journal_done
fi
;;
download)
journal_action 'Resolve the public domain and select the release'
if [[ $domain == auto ]]; then
  ip=$(curl -4fsS --connect-timeout 10 --max-time 20 https://api.ipify.org)
  [[ $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || fail 'Cannot detect IPv4; specify LAZ_DOMAIN.'
  IFS=. read -r -a octets <<<"$ip"
  for octet in "${octets[@]}"; do ((10#$octet <= 255)) || fail 'Invalid public IPv4.'; done
  domain=${ip//./-}.sslip.io
fi
[[ ${#domain} -le 246 && $domain == *.* && $domain != *. ]] || fail 'Use a fully qualified DNS name.'
IFS=. read -r -a labels <<<"$domain"
for label in "${labels[@]}"; do
  [[ $label =~ ^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$ ]] || fail 'Invalid DNS name.'
done
check_hysteria_domain
for candidate in "$domain" "admin.$domain" "client.$domain"; do
  getent ahosts "$candidate" >/dev/null || fail "No address for $candidate. Configure DNS for the main domain and both subdomains."
done
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || fail 'Invalid release tag.'
base=https://github.com/ro-gri/lazgate/releases/download/$version
artifact=laz-linux-$arch
journal_done
journal_action 'Download and verify the panel and updater'
fetch "$base/$artifact" "$tmp/$artifact"
fetch "$base/checksums.txt" "$tmp/checksums.txt"
verify() {
  local file=$1 manifest=$2 algorithm=${3:-256} checksum
  checksum=$(awk -v file="$file" '$2 == file { print $1 }' "$manifest")
  [[ $checksum =~ ^[a-fA-F0-9]+$ && ${#checksum} == $((algorithm / 4)) ]] || fail "Missing or ambiguous checksum for $file."
  (cd "$tmp"; printf '%s  %s\n' "$checksum" "$file" | "sha${algorithm}sum" --check --status) || fail "Checksum mismatch: $file"
}
verify "$artifact" "$tmp/checksums.txt"
fetch "$base/lazgate-updater-linux-$arch" "$tmp/lazgate-updater-linux-$arch"
verify "lazgate-updater-linux-$arch" "$tmp/checksums.txt"
fetch "$base/release.json" "$tmp/release.json"
verify release.json "$tmp/checksums.txt"
journal_done
if [[ $shared_caddy == 0 ]]; then
journal_action 'Download and verify Caddy'
caddy_tag=v2.11.9
caddy_version=${caddy_tag#v}
caddy_archive=caddy_${caddy_version}_linux_${arch}.tar.gz
caddy_base=https://github.com/caddyserver/caddy/releases/download/$caddy_tag
fetch "$caddy_base/$caddy_archive" "$tmp/$caddy_archive"
case "$arch" in
  amd64) caddy_checksum=0e85544340290a16ce4bfb76fe7d65e9de1bf3a6e67f5ccfff30b30d27ea4c73e078077b7bf3e58ae60b6b12e44327705287059c775bca5782e8ee85ea7edd75 ;;
  arm64) caddy_checksum=9e5e76d7888542924de2c25353ae87c5f77e2a22c5b1198633cae13688922282e05383d142599205c88d8d80eee5e967d291214d7abce4835329a191b20dd6e0 ;;
  *) fail 'Unsupported Caddy architecture.' ;;
esac
(cd "$tmp"; printf '%s  %s\n' "$caddy_checksum" "$caddy_archive" | sha512sum --check --status) || fail 'Caddy checksum mismatch.'
tar -xzf "$tmp/$caddy_archive" -C "$tmp" caddy
chmod 755 "$tmp/caddy"
"$tmp/caddy" version
journal_done
fi
journal_action 'Verify server version and installation support'
chmod 755 "$tmp/$artifact"
[[ $("$tmp/$artifact" --version) == "$version" ]] || fail 'Downloaded server version does not match installer release.'
[[ $("$tmp/$artifact" --bootstrap-export-supported) == file-v1 ]] || fail 'Selected server release does not support protected bootstrap export. Choose a newer release. No server has been started.'
[[ $("$tmp/$artifact" --initial-settings-supported) == file-v1 ]] || fail 'Selected server release does not support initial service settings. Choose a newer release. No server has been started.'

printf 'domain=%q\nversion=%q\nbase=%q\nartifact=%q\n' "$domain" "$version" "$base" "$artifact" >"$state/plan.download"
printf 'shared_caddy=%q\n' "$shared_caddy" >>"$state/plan.download"
mv "$state/plan.download" "$state/plan"
journal_done
;;
files)
journal_action 'Prepare service accounts and install the server binary'
python3 --version >/dev/null
/bin/sh "$(dirname "$0")/caddy-uninstall.sh" prepare "$(dirname "$0")/caddy-uninstall.sh"
id lazgate >/dev/null 2>&1 || useradd --system --user-group --home-dir "$root" --shell /usr/sbin/nologin lazgate
if [[ $shared_caddy == 0 ]]; then
  id lazgate-caddy >/dev/null 2>&1 || useradd --system --user-group --home-dir "$root/caddy" --shell /usr/sbin/nologin lazgate-caddy
fi
install -d -m 755 "$root" "$root/bin"
install -d -m 700 -o lazgate -g lazgate "$root/data" "$root/keys"
install -m 755 "$tmp/$artifact" "$root/bin/laz"
journal_done
if [[ $shared_caddy == 0 ]]; then
journal_action 'Install and configure Caddy'
  install -d -m 700 -o lazgate-caddy -g lazgate-caddy "$root/caddy"
  install -d -m 750 -o root -g lazgate-caddy "$root/caddy-sites"
  install -m 755 "$tmp/caddy" "$root/bin/caddy"
  caddy_config >"$root/Caddyfile"
  chown root:lazgate-caddy "$root/Caddyfile"
  chmod 640 "$root/Caddyfile"
journal_done
fi
journal_action 'Create service credentials and save panel settings'
if [[ ! -f $state/credentials ]]; then
  secret=$(openssl rand -base64 32 | tr -d '\n')
  prefix=/fa-$(openssl rand -hex 12)
  printf 'secret=%q\nprefix=%q\n' "$secret" "$prefix" >"$state/credentials.tmp"
  mv "$state/credentials.tmp" "$state/credentials"
fi
# shellcheck disable=SC1091
source "$state/credentials"
if [[ ! -s $root/keys/agent-grpc.key || ! -s $root/keys/agent-grpc.crt ]]; then
openssl req -x509 -newkey rsa:2048 -nodes -days 825 -subj "/CN=$domain" \
  -addext 'basicConstraints=critical,CA:FALSE' \
  -addext 'keyUsage=critical,digitalSignature,keyEncipherment' \
  -addext 'extendedKeyUsage=serverAuth' \
  -addext "subjectAltName=DNS:$domain" -keyout "$root/keys/agent-grpc.key" \
  -out "$root/keys/agent-grpc.crt" >/dev/null 2>&1
fi
chown lazgate:lazgate "$root/keys/agent-grpc."*
chmod 600 "$root/keys/agent-grpc.key"
cat >"$root/.env" <<EOF
LAZ_BOOTSTRAP_INVITE_FILE=$root/data/bootstrap-invite.json
LAZ_INITIAL_SETTINGS_FILE=$root/initial-settings.json
LAZ_TIMEZONE=$timezone
LAZ_ADDR=127.0.0.1:8088
LAZ_TRUSTED_PROXY_CIDRS=127.0.0.1/32,::1/128
LAZ_STORAGE=sqlite
LAZ_DATA=$root/data/laz.db
LAZ_AUTH_DATA=$root/data/laz.auth.db
LAZ_TRANSPORT_DATA=$root/data/laz.transport.db
LAZ_SECRET_KEY=$secret
LAZ_PUBLIC_BASE_URL=https://$domain
LAZ_WEB_PREFIX=$prefix
LAZ_AGENT_GRPC_ADDR=0.0.0.0:9443
LAZ_AGENT_GRPC_TARGET=$domain:9443
LAZ_AGENT_DOWNLOAD_BASE=$base
LAZ_AGENT_GRPC_CERT_FILE=$root/keys/agent-grpc.crt
LAZ_AGENT_GRPC_KEY_FILE=$root/keys/agent-grpc.key
EOF
chmod 600 "$root/.env"
install -m 600 -o lazgate -g lazgate "$state/initial-settings.json" "$root/initial-settings.json"
journal_done
journal_action 'Install and validate the Caddy route'
cat >"$tmp/lazgate.caddy" <<EOF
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
install -m 640 -o root -g lazgate-caddy "$tmp/lazgate.caddy" "$root/caddy-sites/lazgate.caddy"
if ! runuser -u lazgate-caddy -- env HOME="$root/caddy" XDG_DATA_HOME="$root/caddy/data" XDG_CONFIG_HOME="$root/caddy/config" \
  "$root/bin/caddy" validate --config "$root/Caddyfile" --adapter caddyfile; then
  rm -f "$root/caddy-sites/lazgate.caddy"
  fail 'Caddy validation failed; LazGate route removed, existing routes unchanged.'
fi
journal_done
journal_action 'Install systemd units and updater'
cat >/etc/systemd/system/lazgate.service <<EOF
[Unit]
Description=LazGate server
Wants=network-online.target
After=network-online.target
[Service]
User=lazgate
Group=lazgate
WorkingDirectory=$root
Environment=HOME=$root
EnvironmentFile=$root/.env
ExecStart=$root/bin/laz
Restart=on-failure
RestartSec=5
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$root/data $root/keys
[Install]
WantedBy=multi-user.target
EOF
if [[ $shared_caddy == 0 ]]; then
cat >/etc/systemd/system/lazgate-caddy.service <<EOF
[Unit]
Description=LazGate HTTPS proxy
Wants=network-online.target
After=network-online.target lazgate.service
[Service]
User=lazgate-caddy
Group=lazgate-caddy
Environment=HOME=$root/caddy
Environment=XDG_DATA_HOME=$root/caddy/data
Environment=XDG_CONFIG_HOME=$root/caddy/config
ExecStart=$root/bin/caddy run --config $root/Caddyfile --adapter caddyfile
ExecReload=$root/bin/caddy reload --config $root/Caddyfile --adapter caddyfile
Restart=on-failure
RestartSec=5
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$root/caddy
[Install]
WantedBy=multi-user.target
EOF
chmod 644 /etc/systemd/system/lazgate-caddy.service
fi
chmod 644 /etc/systemd/system/lazgate.service
LAZGATE_UPDATE_ASSETS="$tmp" bash "$(dirname "$0")/update-service.sh"
printf 'native-v1\n' >"$root/.lazgate-installation"
printf '%s\n' "$version" >"$root/version"
journal_done
;;
services)
# Restore our route after a previous failed shared-Caddy reload.
journal_action 'Restore and validate the HTTPS route'
install -m 640 -o root -g lazgate-caddy "$tmp/lazgate.caddy" "$root/caddy-sites/lazgate.caddy"
runuser -u lazgate-caddy -- env HOME="$root/caddy" XDG_DATA_HOME="$root/caddy/data" XDG_CONFIG_HOME="$root/caddy/config" "$root/bin/caddy" validate --config "$root/Caddyfile" --adapter caddyfile
journal_done
journal_action 'Enable and start the panel and Caddy'
systemctl daemon-reload
systemctl enable --now lazgate.service lazgate-caddy.service
journal_done
if [[ $shared_caddy == 1 ]]; then
journal_action 'Reload shared Caddy'
  if ! systemctl reload lazgate-caddy.service; then
    rm -f "$root/caddy-sites/lazgate.caddy"
    systemctl reload lazgate-caddy.service || true
    fail 'Shared Caddy reload failed; LazGate route rolled back. Installation files preserved.'
  fi
journal_done
fi
;;
health)
journal_action 'Verify local panel health'
echo 'Waiting for LazGate...'
healthy=0
for ((i=0; i<60; i++)); do
  if curl -fsS --max-time 2 http://127.0.0.1:8088/healthz >/dev/null 2>&1; then healthy=1; break; fi
  sleep 2
done
[[ $healthy == 1 ]] || fail 'Health check failed. Run journalctl -u lazgate.'
journal_done
journal_action 'Verify public HTTPS'
tls=0
echo "Waiting for HTTPS at https://$domain (check inbound TCP 80/443 and DNS)..."
for ((i=0; i<30; i++)); do
  if curl -fsS --max-time 5 "https://$domain/healthz" >/dev/null 2>&1 &&
    curl -fsS --max-time 5 "https://client.$domain/" >/dev/null 2>&1 &&
    [[ $(curl -sS --max-time 5 -o /dev/null -w '%{redirect_url}' "https://admin.$domain/" 2>/dev/null) == "https://$domain/" ]]; then tls=1; break; fi
  sleep 2
done
[[ $tls == 1 ]] || fail 'HTTPS not ready. Check DNS, TCP 80/443 and journalctl -u lazgate-caddy. Installation files are preserved.'
journal_done
journal_action 'Record the installed migration baseline'
python3 "$(dirname "$0")/migration-baseline.py" lazgate "$tmp/release.json" "$root/bin/laz"
journal_done
;;
*) fail "Unknown phase";;
esac
