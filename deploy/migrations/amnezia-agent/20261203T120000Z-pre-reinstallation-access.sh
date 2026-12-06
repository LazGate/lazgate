#!/bin/bash
set -euo pipefail
# Do not invent retained-access receipts for legacy installations.
for path in /var/lib/lazgate /var/lib/lazgate/reinstall; do
 test ! -L "$path"
 if test -e "$path"; then test -d "$path"; test "$(stat -c %u "$path")" = 0; fi
done
install -d -m 700 -o root -g root /var/lib/lazgate/reinstall
