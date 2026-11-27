#!/bin/sh
set -eu
set -a
# shellcheck source=/dev/null
. /app/data/runtime.env
set +a
if [ "${LAZ_DEV_DEBUG:-0}" = 1 ]; then
    exec dlv exec /usr/local/bin/laz --headless --listen=:40000 --api-version=2 --accept-multiclient --continue
fi
exec /usr/local/bin/laz
