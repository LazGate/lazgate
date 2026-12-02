set -eu
umask 077
test ! -L /run/lazgate-host.lock
if test -e /run/lazgate-host.lock; then
 test "$(stat -c %u /run/lazgate-host.lock)" = 0
 test "$(stat -c %a /run/lazgate-host.lock)" = 600
 test -f /run/lazgate-host.lock
fi
if ! test /proc/self/fd/7 -ef /run/lazgate-host.lock; then exec 7>/run/lazgate-host.lock; fi
flock -w 300 7
