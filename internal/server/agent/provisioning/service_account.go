package provisioning

import (
	"fmt"
	"regexp"
)

// ServiceAccountScript creates a non-login VPN identity with a private state
// directory and a group-readable configuration directory. Management users use
// SSHUserScript instead. Callers must establish resource ownership first.
func ServiceAccountScript(user string) string {
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`).MatchString(user) {
		panic("invalid service account")
	}
	return fmt.Sprintf(`if id %[1]s >/dev/null 2>&1; then
 test "$(getent passwd %[1]s | cut -d: -f6)" = /var/lib/%[1]s || { echo 'Existing service user has a different home' >&2; exit 1; }
 case "$(getent passwd %[1]s | cut -d: -f7)" in /usr/sbin/nologin|/sbin/nologin|/bin/false) ;; *) echo 'Existing service user has a login shell' >&2; exit 1;; esac
fi
id %[1]s >/dev/null 2>&1 || useradd --system --create-home --home-dir /var/lib/%[1]s --shell /usr/sbin/nologin %[1]s
install -d -m 750 -o %[1]s -g %[1]s /var/lib/%[1]s
install -d -m 750 -o root -g %[1]s /etc/%[1]s
`, user)
}
