package provisioning

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// SSHUserScript provisions the persistent management identity after host trust
// and bootstrap authentication have been verified. Its key never goes to a GUI.
func SSHUserScript(user, publicKey string) (string, error) {
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`).MatchString(user) || !strings.HasPrefix(publicKey, "ssh-ed25519 ") || strings.ContainsAny(publicKey, "\r\n") {
		return "", errors.New("invalid management SSH identity")
	}
	return fmt.Sprintf(`set -eu
id %[1]s >/dev/null 2>&1 || useradd --system --create-home --home-dir /home/%[1]s --shell /bin/bash %[1]s
install -d -m 700 -o %[1]s -g %[1]s /home/%[1]s/.ssh
printf '%%s\n' %[2]s > /home/%[1]s/.ssh/authorized_keys
chown %[1]s:%[1]s /home/%[1]s/.ssh/authorized_keys
chmod 600 /home/%[1]s/.ssh/authorized_keys
printf '%%s\n' '%[1]s ALL=(root) NOPASSWD:ALL' >/etc/sudoers.d/%[1]s
chmod 440 /etc/sudoers.d/%[1]s
visudo -cf /etc/sudoers.d/%[1]s
`, user, ShellQuote(publicKey)), nil
}
