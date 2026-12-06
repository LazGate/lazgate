// Package hostlock serializes LazGate host mutations independently of removable
// installation metadata. Never unlink the lock file during an operation.
package hostlock

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"time"
)

const Path = "/run/lazgate-host.lock"
const InheritedFD = 7

// Acquire accepts FD 7 only if it names the same protected inode. Closing a
// separately opened descriptor must not unlock an inherited parent's lock.
func Acquire(ctx context.Context) (func(), error) {
	fd, err := unix.Open(Path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	closeFD := func() { _ = unix.Close(fd) }
	var expected, actual unix.Stat_t
	if err = unix.Fstat(fd, &expected); err != nil {
		closeFD()
		return nil, err
	}
	if expected.Uid != 0 || expected.Mode&0777 != 0600 || expected.Mode&unix.S_IFMT != unix.S_IFREG {
		closeFD()
		return nil, fmt.Errorf("unsafe host lock")
	}
	inherited := unix.Fstat(InheritedFD, &actual) == nil && actual.Dev == expected.Dev && actual.Ino == expected.Ino
	target := fd
	if inherited {
		target = InheritedFD
	}
	for {
		err = unix.Flock(target, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return closeFD, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			closeFD()
			return nil, err
		}
		select {
		case <-ctx.Done():
			closeFD()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

const Script = `set -eu
umask 077
test ! -L /run/lazgate-host.lock
if test -e /run/lazgate-host.lock; then
 test "$(stat -c %u /run/lazgate-host.lock)" = 0
 test "$(stat -c %a /run/lazgate-host.lock)" = 600
 test -f /run/lazgate-host.lock
fi
if ! test /proc/self/fd/7 -ef /run/lazgate-host.lock; then exec 7>/run/lazgate-host.lock; fi
flock -w 300 7
if test -e /var/lib/lazgate/update-block.json || test -L /var/lib/lazgate/update-block.json; then
 test "${LAZGATE_ALLOW_UPDATE_CLEANUP:-}" = 1 || { echo 'Host has an unfinished release update; conflicting changes are blocked' >&2; exit 1; }
fi
`
