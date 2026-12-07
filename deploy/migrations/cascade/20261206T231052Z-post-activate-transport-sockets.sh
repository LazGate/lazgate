#!/bin/bash
set -euo pipefail
# Use the lifecycle source checked against this update's manifest.
set -- "$LAZGATE_UPDATE_ASSETS"/cascade-uninstaller-*.sh
test "$#" -eq 1 && test -f "$1"
/bin/sh "$1" transport-migrate
