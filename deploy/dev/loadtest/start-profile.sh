#!/bin/sh
set -eu
set -a
. /lab/server/runtime.env
set +a
export LAZ_LOAD_SERVER=1
exec /usr/local/bin/server-profile -test.run '^TestLoadServer$' -test.timeout 2h
