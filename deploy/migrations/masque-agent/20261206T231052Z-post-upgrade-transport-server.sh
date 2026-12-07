#!/bin/bash
set -euo pipefail
# Enrolled MASQUE instances already use the shared transport contract.
set -- "$LAZGATE_UPDATE_ASSETS"/masque-uninstaller-*.sh
test "$#" -eq 1 && test -f "$1"
/bin/sh "$1" transport-migrate
