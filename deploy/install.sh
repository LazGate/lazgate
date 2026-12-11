#!/bin/sh
# shellcheck disable=SC2016
# Local macOS/Linux launcher. The remote installer embeds the only native engine.
set -eu
umask 077
fail() { printf '%s\n' "$*" >&2; exit 1; }
ask() { printf '%s [%s]: ' "$1" "$2" >/dev/tty; IFS= read -r answer </dev/tty; REPLY=${answer:-$2}; }
if ! command -v ssh >/dev/null 2>&1; then
  install_command=
  case $(uname -s) in
    Darwin) if command -v brew >/dev/null; then install_command='brew install openssh'; else fail 'SSH отсутствует. Восстановите системный /usr/bin/ssh средствами macOS или установите OpenSSH через уже настроенный менеджер пакетов. Homebrew автоматически не устанавливается.'; fi;;
    Linux)
      if command -v apt-get >/dev/null; then install_command='sudo apt-get install -y openssh-client'
      elif command -v dnf >/dev/null; then install_command='sudo dnf install -y openssh-clients'
      elif command -v pacman >/dev/null; then install_command='sudo pacman -S --needed openssh'
      else fail 'SSH отсутствует. Установите пакет OpenSSH client менеджером пакетов вашей Linux-системы и повторите запуск.'; fi;;
    *) fail 'Поддерживаются macOS и Linux.';;
  esac
  if [ "$(id -u)" = 0 ]; then install_command=${install_command#sudo }; fi
  printf 'Будет установлен SSH-клиент: %s\n' "$install_command"
  ask 'Разрешить установку? yes/no' no
  [ "$REPLY" = yes ] || fail 'Установка SSH отменена.'
  sh -c "$install_command" || fail 'Установка SSH не удалась; проверьте права и менеджер пакетов.'
fi
ssh -V || fail 'SSH-клиент не работает.'
command -v curl >/dev/null || fail 'Нужен curl: установите его системным менеджером пакетов.'
ask 'IP, DNS-адрес или SSH alias VPS' ''; host=$REPLY
case $host in ''|-*|*[!a-zA-Z0-9._:-]*) fail 'Недопустимый адрес VPS.';; esac
ask 'SSH-порт' 22; port=$REPLY
case $port in ''|*[!0-9]*) fail 'Недопустимый SSH-порт.';; esac
if [ "$port" -lt 1 ] || [ "$port" -gt 65535 ]; then
  fail 'SSH-порт должен быть 1–65535.'
fi
ask 'SSH-пользователь' root; user=$REPLY
case $user in ''|-*|*[!a-zA-Z0-9_-]*) fail 'Недопустимый SSH-пользователь.';; esac
privilege=
if [ "$user" != root ]; then
  ask 'Разрешить sudo на VPS для установки сервисов? yes/no' no
  [ "$REPLY" = yes ] || fail 'Без root/sudo установка невозможна.'
  privilege='sudo '
fi
tmp=$(mktemp -d "${TMPDIR:-/tmp}/lazgate.XXXXXXXX")
child=
cleanup() { [ -z "$child" ] || kill "$child" 2>/dev/null || :; ssh -S "$tmp/ssh" -O exit -p "$port" -l "$user" "$host" >/dev/null 2>&1 || :; rm -rf "$tmp"; }
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
ssh-keygen -q -t ed25519 -N '' -f "$tmp/probe" || fail 'Не удалось создать временный ключ для проверки SSH.'
probe_public=$(cut -d ' ' -f1,2 "$tmp/probe.pub")
# BOOTSTRAP_START
remote_script='#!/bin/sh
# Runs as root through SSH. No secrets are accepted on the command line.
set -eu
umask 077
release='\''@LAZGATE_RELEASE@'\''
[ "$release" != '\''@'\'''\''LAZGATE_RELEASE@'\'' ] || { echo '\''Use a release-built installer.'\'' >&2; exit 1; }
[ "$(id -u)" = 0 ] || { echo '\''Root or explicitly approved sudo is required.'\'' >&2; exit 1; }
if [ "$(uname -s)" != Linux ] || [ ! -d /run/systemd/system ]; then
  echo '\''Linux with systemd is required.'\'' >&2; exit 1
fi
command -v apt-get >/dev/null || { echo '\''Debian/Ubuntu is required.'\'' >&2; exit 1; }
case $(uname -m) in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; *) echo '\''Unsupported architecture'\'' >&2; exit 1;; esac
state=/var/lib/lazgate-installer
if [ ! -e "$state" ]; then mkdir -m 700 "$state"; fi
if [ -L "$state" ] || [ "$(stat -c '\''%u:%a'\'' "$state")" != 0:700 ]; then
  echo '\''Unsafe installer state directory'\'' >&2; exit 1
fi
[ ! -L "$state/bootstrap.lock" ] || exit 1
exec 9>"$state/bootstrap.lock"
flock -x 9
# Shared runner uses Python'\''s JSON parser and IANA zone database in both modes.
if ! command -v python3 >/dev/null || [ ! -f /usr/share/zoneinfo/UTC ]; then
  apt-get update >&2
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends python3 tzdata >&2
fi
python3 -c '\''import zoneinfo'\'' || { echo '\''Python 3.9+ required.'\'' >&2; exit 1; }
binary=$state/lazgate-installer
register_launcher() {
  if [ -n "${LAZ_PROBE_PUBLIC:-}" ]; then
    "$binary" -mode ufw-register -user "${SUDO_USER:-root}" -connection "${LAZ_MANAGEMENT_CONNECTION:?}" -public "$LAZ_PROBE_PUBLIC"
  fi
}
if [ -e "$binary" ]; then
  if [ -L "$binary" ] || [ "$(stat -c '\''%u:%a'\'' "$binary")" != 0:700 ]; then
    echo '\''Unsafe installer binary'\'' >&2; exit 1
  fi
  [ "$("$binary" -version)" = "$release" ] || { echo '\''Existing installer belongs to a different release; use its original launcher.'\'' >&2; exit 1; }
  register_launcher
  if "$binary" -mode connect 2>/dev/null; then exit; fi
else
  command -v curl >/dev/null || { echo '\''Install ca-certificates and curl on the VPS, then retry.'\'' >&2; exit 1; }
  tmp=$(mktemp -d "$state/download.XXXXXX")
  trap '\''rm -rf "$tmp"'\'' EXIT HUP INT TERM
  base=https://github.com/ro-gri/lazgate/releases/download/$release
  artifact=lazgate-installer-linux-$arch
  curl --proto '\''=https'\'' --proto-redir '\''=https'\'' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/$artifact" -o "$tmp/$artifact"
  curl --proto '\''=https'\'' --proto-redir '\''=https'\'' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/checksums.txt" -o "$tmp/checksums.txt"
  checksum=$(awk -v file="$artifact" '\''$2 == file {print $1}'\'' "$tmp/checksums.txt")
  [ "${#checksum}" = 64 ] || { echo '\''Missing or ambiguous installer checksum'\'' >&2; exit 1; }
  case $checksum in *[!a-fA-F0-9]*) exit 1;; esac
  (cd "$tmp" && printf '\''%s  %s\n'\'' "$checksum" "$artifact" | sha256sum --check --status)
  chmod 700 "$tmp/$artifact"
  [ "$("$tmp/$artifact" -version)" = "$release" ] || { echo '\''Downloaded installer version mismatch.'\'' >&2; exit 1; }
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
echo '\''Installer did not start; inspect journalctl -u lazgate-installer. Other services were not stopped.'\'' >&2
exit 1'
# BOOTSTRAP_END
quoted=$(printf '%s' "$remote_script" | sed "s/'/'\\\\''/g")
connected_once=0
while :; do
  ssh -M -S "$tmp/ssh" -o ControlPersist=no -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -N -p "$port" -l "$user" "$host" &
  child=$!
  n=0
  while ! ssh -S "$tmp/ssh" -O check -p "$port" -l "$user" "$host" >/dev/null 2>&1; do
    if ! kill -0 "$child" 2>/dev/null; then
      wait "$child" 2>/dev/null || :; child=
      [ "$connected_once" = 1 ] || fail 'Не удалось установить SSH-соединение. Проверка ключа хоста не отключается.'
      printf 'VPS пока недоступен. Повтор подключения через 5 секунд; Ctrl+C для выхода.\n'
      sleep 5
      break
    fi
    n=$((n+1)); [ "$n" -lt 180 ] || fail 'Истекло время ожидания SSH-аутентификации.'
    sleep 1
  done
  [ -n "$child" ] || continue
  connected_once=1
  ssh -S "$tmp/ssh" -tt -p "$port" -l "$user" "$host" "${privilege}env LAZ_MANAGEMENT_CONNECTION=\"\$SSH_CONNECTION\" LAZ_PROBE_PUBLIC='$probe_public' sh -c '$quoted'" | tee "$tmp/connection" || fail 'Не удалось запустить установщик на VPS.'
  tr -d '\r' <"$tmp/connection" | awk '/^180(89|9[0-3]) [A-Za-z0-9_-]+ [a-f0-9-]+$/ {line=$0} END {print line}' >"$tmp/access"
  read -r remote secret operation <"$tmp/access" || { cat "$tmp/connection" >&2; fail 'Установщик не вернул данные подключения.'; }
  if [ "${#secret}" != 43 ] || [ "${#operation}" != 36 ]; then
    fail 'Некорректная идентичность установщика.'
  fi
  ready=0
  attempts=0
  while [ "$attempts" -lt 20 ]; do
    attempts=$((attempts+1))
    local_port=$(od -An -N2 -tu2 /dev/urandom | tr -d ' ')
    local_port=$((20000 + local_port % 40000))
    if ! ssh -S "$tmp/ssh" -O forward -o ExitOnForwardFailure=yes -L "127.0.0.1:$local_port:127.0.0.1:$remote" -p "$port" -l "$user" "$host"; then continue; fi
    n=0
    while [ "$n" -lt 15 ] && kill -0 "$child" 2>/dev/null; do
      n=$((n+1))
      # Bearer stays in a private file, never in process arguments.
      printf 'header = "Authorization: Bearer %s"\n' "$secret" >"$tmp/curl"
      if curl -fsS --noproxy '*' --max-time 2 --config "$tmp/curl" "http://127.0.0.1:$local_port/api/identity" >"$tmp/identity" 2>/dev/null && grep -Fq "\"id\":\"$operation\"" "$tmp/identity"; then ready=1; break; fi
      sleep 1
    done
    [ "$ready" = 0 ] || break
    ssh -S "$tmp/ssh" -O cancel -L "127.0.0.1:$local_port:127.0.0.1:$remote" -p "$port" -l "$user" "$host" >/dev/null 2>&1 || :
  done
  [ "$ready" = 1 ] || fail 'Не удалось создать проверенный SSH-туннель после 20 попыток.'
  url="http://127.0.0.1:$local_port/#$secret"
  printf 'Мастер: %s\nНе закрывайте этот терминал для сохранения доступа. Установка на VPS продолжится и без него.\n' "$url"
  case $(uname -s) in Darwin) open "$url" || printf 'Браузер не открылся. Откройте ссылку выше вручную.\n';; *) if command -v xdg-open >/dev/null; then xdg-open "$url" || printf 'Браузер не открылся. Откройте ссылку выше вручную.\n'; else printf 'Средство открытия браузера отсутствует. Откройте ссылку выше вручную.\n'; fi;; esac
  while kill -0 "$child" 2>/dev/null; do
    attempt=$(curl -fsS --noproxy '*' --max-time 3 --config "$tmp/curl" \
      -H 'Content-Type: application/json' --data "{\"id\":\"$operation\"}" \
      "http://127.0.0.1:$local_port/api/launcher" 2>/dev/null) || attempt=
    case "$attempt" in
      'grpc '*|'grpc4 '*|'grpc6 '*)
        grpc_host=${attempt#* }
        prefix=${attempt%% *}
        family=${prefix#grpc}
        case "$grpc_host" in ''|*[!A-Za-z0-9.:-]*) continue ;; esac
        # Bash supplies TCP streams on macOS and Linux. TLS and certificate
        # verification run in the installer, across this launcher-opened socket.
        bash -s -- "$local_port" "$grpc_host" "$operation" "$tmp/curl" "$family" <<'GRPC_RELAY' &
set -eu
exec 3<>"/dev/tcp/127.0.0.1/$1"
IFS= read -r line < "$4"
token=${line#*Bearer }
token=${token%\"}
printf 'POST /api/launcher/grpc HTTP/1.1\r\nHost: 127.0.0.1:%s\r\nAuthorization: Bearer %s\r\nX-Lazgate-Operation: %s\r\nX-Lazgate-IP-Family: %s\r\nX-Lazgate-Probe-Address: %s\r\nContent-Length: 0\r\nConnection: Upgrade\r\nUpgrade: lazgate-grpc-check\r\n\r\n' "$1" "$token" "$3" "${5:-}" "$2" >&3
IFS= read -r status <&3
[[ $status == 'HTTP/1.1 101 '* ]] || exit 1
while IFS= read -r line <&3 && [[ $line != $'\r' ]]; do :; done
target=$2
if [[ -n ${5:-} && $target != *:* && ! $target =~ ^[0-9.]+$ ]]; then
  case $(uname -s) in
    Darwin) key=ip_address; [[ $5 != 6 ]] || key=ipv6_address
      target=$(dscacheutil -q host -a name "$2" | awk -v key="$key:" '$1==key {print $2; exit}') ;;
    *) target=$(getent "ahostsv$5" "$2" | awk -v family="$5" '$2=="STREAM" && ((family==6)==(index($1,":")!=0)) && $1 !~ /^::ffff:/ {print $1; exit}') ;;
  esac
  [[ -n $target ]] || exit 1
fi
exec 4<>"/dev/tcp/$target/9443"
cat <&4 >&3 &
copy=$!
trap 'kill "$copy" 2>/dev/null || :' EXIT
cat <&3 >&4
GRPC_RELAY
        relay=$!
        (sleep 12; kill "$relay" 2>/dev/null || :) & guard=$!
        wait "$relay" || :
        kill "$guard" 2>/dev/null || :
        wait "$guard" 2>/dev/null || :
        ;;
    esac
    if [ "${#attempt}" = 36 ] && printf '%s\n' "$attempt" | grep -Eq '^[0-9a-f-]{36}$'; then
      # -S none forces a fresh transport even when the user's ssh_config
      # enables ControlMaster. Only the time-limited, forced-command key works.
      proof=$(ssh -nT -S none -o ControlMaster=no -o BatchMode=yes -o StrictHostKeyChecking=yes \
        -o IdentitiesOnly=yes -o IdentityAgent=none -o ClearAllForwardings=yes -o ConnectTimeout=5 \
        -i "$tmp/probe" -p "$port" -l "$user" "$host" true) || proof=
      if [ "${#proof}" = 64 ] && printf '%s\n' "$proof" | grep -Eq '^[0-9a-f]{64}$'; then
        printf '{"id":"%s","attempt":"%s","proof":"%s"}' "$operation" "$attempt" "$proof" |
          curl -fsS --noproxy '*' --max-time 10 --config "$tmp/curl" -H 'Content-Type: application/json' \
            --data-binary @- "http://127.0.0.1:$local_port/api/launcher" >/dev/null 2>&1 || :
      fi
    fi
    sleep 3
  done
  wait "$child" || :; child=
  printf 'SSH-туннель разорван. Повторное подключение через 3 секунды…\n'
  sleep 3
done
