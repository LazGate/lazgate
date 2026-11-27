#!/bin/sh
set -eu
if [ "${LAZ_DEV_DEBUG:-0}" = 1 ]; then
    exec dlv exec "/usr/local/bin/${LAZGATE_AGENT_NAME:?}" --headless --listen=:40000 --api-version=2 --accept-multiclient --continue -- -config "/etc/$LAZGATE_AGENT_NAME/config.yaml"
fi
exec "/usr/local/bin/${LAZGATE_AGENT_NAME:?}" -config "/etc/$LAZGATE_AGENT_NAME/config.yaml"
