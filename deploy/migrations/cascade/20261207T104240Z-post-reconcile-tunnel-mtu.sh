#!/bin/bash
set -euo pipefail
# Use the versioned lifecycle code from the verified release assets.
set -- "$LAZGATE_UPDATE_ASSETS"/cascade-uninstaller-*.sh
test "$#" -eq 1 && test -f "$1"
/bin/sh "$1" mtu-migrate
