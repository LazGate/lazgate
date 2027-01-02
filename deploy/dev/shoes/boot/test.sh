#!/bin/bash
# Build the isolated Linux ARM64 guest and boot its same disk twice.
set -euo pipefail
cd "$(dirname "$0")"
image=lazgate-dev-network-boot:local
docker build --platform linux/arm64 -t "$image" .
temp=$(mktemp -d)
trap 'rm -rf -- "$temp"' EXIT
cp ../../../../internal/server/agent/linuxsettings/network.py guest.py run.sh "$temp/"
args=(--network none)
if [[ ${SHOES_BOOT_MQ:-0} == 1 ]]; then
  args+=(--cap-add NET_ADMIN --device /dev/net/tun)
  touch "$temp/mq"
fi
docker run --rm --platform linux/arm64 "${args[@]}" -v "$temp:/work:ro" "$image" bash /work/run.sh | tee "$temp/console.log"
grep -F 'FIRST BOOT PASS' "$temp/console.log"
grep -F 'SECOND BOOT PASS' "$temp/console.log"
if [[ ${SHOES_BOOT_MQ:-0} == 1 ]]; then
  grep -F 'MULTIQUEUE PASS' "$temp/console.log"
fi
