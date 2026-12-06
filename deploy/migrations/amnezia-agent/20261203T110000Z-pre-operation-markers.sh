#!/bin/bash
set -euo pipefail
# No markers are inferred for operations from older releases.
for path in /var/lib/lazgate /var/lib/lazgate/operations; do
 test ! -L "$path"
 if test -e "$path"; then
  test -d "$path"
  test "$(stat -c %u "$path")" = 0
 fi
done
install -d -m 700 -o root -g root /var/lib/lazgate/operations
