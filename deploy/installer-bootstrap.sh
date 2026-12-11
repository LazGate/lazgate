#!/bin/sh
# Runs as root through SSH. No secrets are accepted on the command line.
set -eu
umask 077
release='@LAZGATE_RELEASE@'
[ "$release" != '@''LAZGATE_RELEASE@' ] || { echo 'Use a release-built installer.' >&2; exit 1; }
[ "$(id -u)" = 0 ] || { echo 'Root or explicitly approved sudo is required.' >&2; exit 1; }
if [ "$(uname -s)" != Linux ] || [ ! -d /run/systemd/system ]; then
  echo 'Linux with systemd is required.' >&2; exit 1
fi
command -v apt-get >/dev/null || { echo 'Debian/Ubuntu is required.' >&2; exit 1; }
case $(uname -m) in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) echo 'Unsupported architecture' >&2; exit 1;; esac
state=/var/lib/lazgate-installer
if [ ! -e "$state" ]; then mkdir -m 700 "$state"; fi
if [ -L "$state" ] || [ "$(stat -c '%u:%a' "$state")" != 0:700 ]; then
  echo 'Unsafe installer state directory' >&2; exit 1
fi
[ ! -L "$state/bootstrap.lock" ] || exit 1
exec 9>"$state/bootstrap.lock"
flock -x 9
# Shared runner uses Python's JSON parser and IANA zone database in both modes.
if ! command -v python3 >/dev/null || [ ! -f /usr/share/zoneinfo/UTC ]; then
  apt-get update >&2
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends python3 tzdata >&2
fi
python3 -c 'import zoneinfo' || { echo 'Python 3.9+ required.' >&2; exit 1; }
binary=$state/lazgate-installer
register_launcher() {
  if [ -n "${LAZ_PROBE_PUBLIC:-}" ]; then
    "$binary" -mode ufw-register -user "${SUDO_USER:-root}" -connection "${LAZ_MANAGEMENT_CONNECTION:?}" -public "$LAZ_PROBE_PUBLIC"
  fi
}
if [ -e "$binary" ]; then
  if [ -L "$binary" ] || [ "$(stat -c '%u:%a' "$binary")" != 0:700 ]; then
    echo 'Unsafe installer binary' >&2; exit 1
  fi
  [ "$("$binary" -version)" = "$release" ] || { echo 'Existing installer belongs to a different release; use its original launcher.' >&2; exit 1; }
  register_launcher
  if "$binary" -mode connect 2>/dev/null; then exit; fi
else
  command -v curl >/dev/null || { echo 'Install ca-certificates and curl on the VPS, then retry.' >&2; exit 1; }
  tmp=$(mktemp -d "$state/download.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT HUP INT TERM
  base=https://github.com/ro-gri/lazgate/releases/download/$release
  artifact=lazgate-installer-linux-$arch
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/$artifact" -o "$tmp/$artifact"
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/checksums.txt" -o "$tmp/checksums.txt"
  checksum=$(awk -v file="$artifact" '$2 == file {print $1}' "$tmp/checksums.txt")
  [ "${#checksum}" = 64 ] || { echo 'Missing or ambiguous installer checksum' >&2; exit 1; }
  case $checksum in *[!a-fA-F0-9]*) exit 1;; esac
  (cd "$tmp" && printf '%s  %s\n' "$checksum" "$artifact" | sha256sum --check --status)
  chmod 700 "$tmp/$artifact"
  [ "$("$tmp/$artifact" -version)" = "$release" ] || { echo 'Downloaded installer version mismatch.' >&2; exit 1; }
  install -m 700 "$tmp/$artifact" "$binary"
  register_launcher
fi
# A running foreign unit is never stopped or replaced.
if ! systemctl is-active --quiet lazgate-installer.service; then
  systemd-run --quiet --collect --unit=lazgate-installer --property=Restart=on-failure --property=RestartSec=3 --property=UMask=0077 "$binary" -mode serve
fi
n=0
while [ "$n" -lt 30 ]; do
  if "$binary" -mode connect 2>/dev/null; then exit; fi
  n=$((n+1)); sleep 1
done
echo 'Installer did not start; inspect journalctl -u lazgate-installer. Other services were not stopped.' >&2
exit 1
