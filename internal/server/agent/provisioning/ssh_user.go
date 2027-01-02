package provisioning

import (
	"errors"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

// SSHUserScript provisions the persistent management identity after host trust
// and bootstrap authentication have been verified. Its key never goes to a GUI.
func SSHUserScript(user, publicKey string) (string, error) {
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`).MatchString(user) || !strings.HasPrefix(publicKey, "ssh-ed25519 ") || strings.ContainsAny(publicKey, "\r\n") {
		return "", errors.New("invalid management SSH identity")
	}
	return fmt.Sprintf(`set -eu
id %[1]s >/dev/null 2>&1 || useradd --system --create-home --home-dir /home/%[1]s --shell /bin/bash %[1]s
test "$(getent passwd %[1]s | cut -d: -f6)" = /home/%[1]s
if test -e /home/%[1]s/.ssh/authorized_keys; then
 test ! -L /home/%[1]s/.ssh/authorized_keys
 test "$(cat /home/%[1]s/.ssh/authorized_keys)" = %[2]s || { echo 'Management key differs from installation' >&2; exit 1; }
fi
install -d -m 700 -o %[1]s -g %[1]s /home/%[1]s/.ssh
printf '%%s\n' %[2]s > /home/%[1]s/.ssh/authorized_keys
chown %[1]s:%[1]s /home/%[1]s/.ssh/authorized_keys
chmod 600 /home/%[1]s/.ssh/authorized_keys
printf '%%s\n' '%[1]s ALL=(root) NOPASSWD:ALL' >/etc/sudoers.d/%[1]s
chmod 440 /etc/sudoers.d/%[1]s
visudo -cf /etc/sudoers.d/%[1]s
`, user, util.ShellQuote(publicKey)), nil
}

// OwnBootstrap serializes claims across protocols on a host. The owner marker is
// created before user mutations so a replay can finish a partially created user.
func OwnBootstrap(owner util.UUID, namespace, guard, body string) (string, error) {
	if owner.IsZero() || !regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`).MatchString(namespace) {
		return "", errors.New("invalid bootstrap owner")
	}
	component := uninstall.Component(strings.TrimSuffix(strings.TrimPrefix(namespace, "lazgate-"), "-agent"))
	if component != uninstall.Shoes && component != uninstall.Hysteria && component != uninstall.Amnezia && component != uninstall.Masque {
		return "", errors.New("unsupported installation namespace")
	}
	guard += "\n" + uninstall.PrepareInstallationScript(component, owner)
	return uninstall.HostLockScript + fmt.Sprintf(`parent=/var/lib/lazgate-provisioning/owners
while :; do test ! -L "$parent"; test "$parent" != / || break; parent=$(dirname "$parent"); done
install -d -m 700 /var/lib/lazgate-provisioning/owners
test ! -L /var/lib/lazgate-provisioning/owners/lock
exec 9>/var/lib/lazgate-provisioning/owners/lock
flock -w 30 9
marker=/var/lib/lazgate-provisioning/owners/%s
if test -e "$marker"; then
 test ! -L "$marker"
 test "$(cat "$marker")" = %s || { echo 'Resource belongs to another installation' >&2; exit 1; }
else
%s
fi
%s
`, namespace, util.ShellQuote(owner.String()), guard, uninstall.PrepareInstallationScript(component, owner)+uninstall.PrepareScript(uninstall.Caddy)+body), nil
}

func SSHPublicKey(privateKey string) (string, error) {
	signer, err := ssh.ParsePrivateKey([]byte(privateKey))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}
