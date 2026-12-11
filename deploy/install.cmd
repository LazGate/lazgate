@echo off
setlocal
chcp 65001 >nul
set "LAZGATE_LAUNCHER=%~f0"
powershell.exe -NoLogo -NoProfile -Command "$s=[IO.File]::ReadAllText($env:LAZGATE_LAUNCHER); & ([scriptblock]::Create(($s -split ':POWERSHELL_START\r?\n',2)[1]))"
exit /b %errorlevel%
:POWERSHELL_START
$ErrorActionPreference = 'Stop'
function Ask($Prompt, $Default) { $v=Read-Host "$Prompt [$Default]"; if ($v) { return $v }; return $Default }
try {
 if (!(Get-Command ssh.exe -ErrorAction SilentlyContinue)) {
  $command = "Add-WindowsCapability -Online -Name OpenSSH.Client~~~~0.0.1.0"
  Write-Host "Будет установлен системный OpenSSH Client: $command (запрос UAC)."
  if ((Ask 'Разрешить установку? yes/no' 'no') -ne 'yes') { throw 'Установка SSH отменена.' }
  $p=Start-Process powershell.exe -Verb RunAs -Wait -PassThru -ArgumentList '-NoProfile','-Command',$command
  $env:PATH += ';'+$env:WINDIR+'\System32\OpenSSH'
  if ($p.ExitCode -ne 0 -or !(Get-Command ssh.exe -ErrorAction SilentlyContinue)) { throw 'Не удалось установить OpenSSH Client. Включите его в Параметры > Система > Дополнительные компоненты либо обратитесь к администратору.' }
 }
 & ssh.exe -V
 if ($LASTEXITCODE -ne 0) { throw 'SSH-клиент не работает.' }
 $target=Ask 'IP, DNS-адрес или SSH alias VPS' ''
 if ($target -notmatch '^[a-zA-Z0-9][a-zA-Z0-9._:-]*$') { throw 'Недопустимый адрес VPS.' }
 $port=Ask 'SSH-порт' '22'
 if ($port -notmatch '^[0-9]{1,5}$' -or [int]$port -lt 1 -or [int]$port -gt 65535) { throw 'Недопустимый SSH-порт.' }
 $user=Ask 'SSH-пользователь' 'root'
 if ($user -notmatch '^[a-zA-Z0-9_][a-zA-Z0-9_-]*$') { throw 'Недопустимый SSH-пользователь.' }
 $prefix=''
 if ($user -ne 'root') {
  if ((Ask 'Разрешить sudo на VPS для установки сервисов? yes/no' 'no') -ne 'yes') { throw 'Без root/sudo установка невозможна.' }
  $prefix='sudo -p Password: '
 }
 $keyDir=Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
 $null=New-Item -ItemType Directory -Path $keyDir
 $keyFile=Join-Path $keyDir 'probe'
 & ssh-keygen.exe -q -t ed25519 -N '""' -f $keyFile
 if ($LASTEXITCODE -ne 0) { throw 'Не удалось создать временный ключ для проверки SSH.' }
 $probePublic=((Get-Content -Raw "$keyFile.pub").Trim() -split ' ')[0..1] -join ' '
 $script=@'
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
'@
 # Encode only the fixed bundled script; avoid Windows native argv quote ambiguities.
 $encoded=[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($script))
 $bootstrapCommand="printf %s $encoded | base64 -d | ${prefix}env LAZ_MANAGEMENT_CONNECTION=`"`$SSH_CONNECTION`" LAZ_PROBE_PUBLIC='$probePublic' sh"
 $encodedCommand=[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($bootstrapCommand))
 $remoteCommand="printf %s $encodedCommand | base64 -d | sh"
 while ($true) {
  if ($prefix) { Write-Host 'Если sudo ожидает пароль, введите его здесь. Ввод скрыт; запрос может появиться без новой строки.' }
  $connection = & ssh.exe -tt -p $port -l $user $target $remoteCommand | ForEach-Object { Write-Host $_; $_ }
  if ($LASTEXITCODE -ne 0) { throw 'SSH/bootstrap завершился с ошибкой. Проверка host key не отключается.' }
  $line=$connection | Where-Object { $_ -match '^180(89|9[0-3]) [A-Za-z0-9_-]{43} [a-f0-9-]{36}\s*$' } | Select-Object -Last 1
  if (!$line) { throw 'Установщик не вернул проверяемые данные подключения.' }
  $remote,$secret,$operation=$line.Trim() -split ' '
  $ready=$false
  for ($attempt=0; $attempt -lt 20 -and !$ready; $attempt++) {
   $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,0)
   $listener.Start(); $localPort=$listener.LocalEndpoint.Port; $listener.Stop()
   $sshArgs=@('-N','-o','ExitOnForwardFailure=yes','-o','ServerAliveInterval=15','-o','ServerAliveCountMax=3','-L',"127.0.0.1:${localPort}:127.0.0.1:$remote",'-p',$port,'-l',$user,$target)
   $child=Start-Process ssh.exe -NoNewWindow -PassThru -ArgumentList $sshArgs
   for ($n=0; $n -lt 60 -and !$child.HasExited; $n++) {
    try {
     $identity=Invoke-RestMethod -Method Get -TimeoutSec 2 -Uri "http://127.0.0.1:$localPort/api/identity" -Headers @{Authorization="Bearer $secret"}
     if ($identity.id -eq $operation) { $ready=$true; break }
    } catch { }
    Start-Sleep -Seconds 1
   }
   if (!$ready -and !$child.HasExited) { $child.Kill(); $child.WaitForExit() }
  }
  if (!$ready) { throw 'Не удалось создать проверенный туннель после 20 попыток.' }
  $url="http://127.0.0.1:$localPort/#$secret"
  Write-Host "Мастер: $url"
  try { Start-Process $url } catch { Write-Host 'Браузер не открылся. Откройте ссылку выше вручную.' }
  Write-Host 'Не закрывайте окно для сохранения доступа. Установка на VPS продолжится и без него.'
  while (!$child.HasExited) {
   try {
    $attemptID=Invoke-RestMethod -Method Post -TimeoutSec 3 -Uri "http://127.0.0.1:$localPort/api/launcher" -Headers @{Authorization="Bearer $secret"} -ContentType 'application/json' -Body (@{id=$operation} | ConvertTo-Json -Compress)
    if ($attemptID -cmatch '^grpc([46]?) ([A-Za-z0-9.:-]+)$') {
     $family=$Matches[1]; $grpcHost=$Matches[2]
     $relay=New-Object Net.Sockets.TcpClient
     $af=if ($family -eq "6") {[Net.Sockets.AddressFamily]::InterNetworkV6} else {[Net.Sockets.AddressFamily]::InterNetwork}
     $public=[Net.Sockets.TcpClient]::new($af)
     try {
      $relay.Connect('127.0.0.1',[int]$localPort)
      $stream=$relay.GetStream(); $stream.ReadTimeout=10000
      $head=[Text.Encoding]::ASCII.GetBytes("POST /api/launcher/grpc HTTP/1.1`r`nHost: 127.0.0.1:$localPort`r`nAuthorization: Bearer $secret`r`nX-Lazgate-Operation: $operation`r`nX-Lazgate-IP-Family: $family`r`nX-Lazgate-Probe-Address: $grpcHost`r`nContent-Length: 0`r`nConnection: Upgrade`r`nUpgrade: lazgate-grpc-check`r`n`r`n")
      $stream.Write($head,0,$head.Length)
      $headers=''
      while (!$headers.EndsWith("`r`n`r`n") -and $headers.Length -lt 2048) {
       $byte=$stream.ReadByte(); if ($byte -lt 0) {throw 'Relay closed'}; $headers += [char]$byte
      }
      if (!$headers.StartsWith('HTTP/1.1 101 ')) {throw 'Relay unavailable'}
      $literal=$null
      if ([Net.IPAddress]::TryParse($grpcHost,[ref]$literal)) {
       $grpcHost=$literal
      } elseif ($family) {
       $addr=[Net.Dns]::GetHostAddresses($grpcHost) | Where-Object { $_.AddressFamily -eq $af -and !$_.IsIPv4MappedToIPv6 } | Select-Object -First 1
       if (!$addr) {throw 'No public address for the requested family'}
       $grpcHost=$addr
      }
      if (!$public.ConnectAsync($grpcHost,9443).Wait(5000)) {throw 'gRPC connection timed out'}
      $peer=$public.GetStream()
      $up=$stream.CopyToAsync($peer); $down=$peer.CopyToAsync($stream)
      $null=[Threading.Tasks.Task]::WaitAny([Threading.Tasks.Task[]]@($up,$down),10000)
     } finally {$public.Close(); $relay.Close()}
    }
    if ($attemptID -match '^[0-9a-f-]{36}$') {
     $proof=& ssh.exe -nT -S none -o ControlMaster=no -o BatchMode=yes -o StrictHostKeyChecking=yes -o IdentitiesOnly=yes -o IdentityAgent=none -o ClearAllForwardings=yes -o ConnectTimeout=5 -i $keyFile -p $port -l $user $target true
     if ($LASTEXITCODE -eq 0 -and $proof -cmatch '^[0-9a-f]{64}$') {
      $null=Invoke-RestMethod -Method Post -TimeoutSec 10 -Uri "http://127.0.0.1:$localPort/api/launcher" -Headers @{Authorization="Bearer $secret"} -ContentType 'application/json' -Body (@{id=$operation;attempt=$attemptID;proof=$proof} | ConvertTo-Json -Compress)
     }
    }
   } catch { }
   $null=$child.WaitForExit(3000)
  }
  Write-Host 'SSH-туннель разорван. Повторное подключение через 3 секунды…'
  Start-Sleep -Seconds 3
 }
} catch { Write-Host $_ -ForegroundColor Red; exit 1 }
finally { if ($keyDir -and (Test-Path -LiteralPath $keyDir)) { Remove-Item -LiteralPath $keyDir -Recurse -Force }; if ($child -and !$child.HasExited) { $child.Kill() } }
