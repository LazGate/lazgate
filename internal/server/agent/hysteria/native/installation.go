package native

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

func (c *Client) InstallHysteria(ctx context.Context, conn *ssh.Client) error {
	if _, err := c.runSSH(ctx, conn, installHysteriaScript); err != nil {

		return c.SafeError(err)
	}

	return nil
}

const installHysteriaScript = `sudo bash -se <<'LAZGATE_HYSTERIA_INSTALL'
set -eu
installer="$(mktemp)"
trap 'rm -f "$installer"' EXIT
curl -fsSL --retry 3 'https://raw.githubusercontent.com/ro-gri/laz-hysteria/app/v2.0.0%2Bhy.2.14.0/scripts/install_server.sh' -o "$installer"
bash "$installer" --version 'v2.0.0+hy.2.14.0'
LAZGATE_HYSTERIA_INSTALL`

func (c *Client) CheckHost(ctx context.Context, conn *ssh.Client) error {

	installGuards := `! command -v hysteria >/dev/null
test ! -e /etc/hysteria/config.yaml`
	agentGuards := fmt.Sprintf(`if id %[1]s >/dev/null 2>&1; then exit 24; fi
test ! -e /etc/sudoers.d/%[1]s
test ! -e /etc/systemd/system/lazgate-hysteria-agent.service
test ! -e /usr/local/bin/%[2]s
test ! -e /etc/lazgate-hysteria-agent
test ! -e /var/lib/lazgate-hysteria-agent`, AgentUser, AgentBinaryName)
	script := fmt.Sprintf(`set -eu
id -u
test "$(id -u)" = "0"
test -d /run/systemd/system
command -v systemctl >/dev/null
command -v curl >/dev/null
command -v grep >/dev/null
command -v awk >/dev/null
command -v sed >/dev/null
command -v sha256sum >/dev/null
command -v mktemp >/dev/null
command -v sudo >/dev/null
command -v useradd >/dev/null
command -v install >/dev/null
command -v chmod >/dev/null
command -v chown >/dev/null
command -v tee >/dev/null
command -v ss >/dev/null
test -d /etc/sudoers.d
test -w /etc/systemd/system
test -w /usr/local/bin || test -w /usr/local
arch="$(uname -m)"
case "$arch" in
  x86_64|amd64|aarch64|arm64) ;;
  *) exit 23 ;;
esac
. /etc/os-release
echo "$ID $VERSION_ID"
%s
%s`, installGuards, agentGuards)
	if _, err := c.runSSH(ctx, conn, script); err != nil {
		if strings.Contains(err.Error(), "Process exited with status 22") {
			err = errors.New("существующая установка Hysteria2 не найдена")
		} else if strings.Contains(err.Error(), "Process exited with status 23") {
			err = errors.New("архитектура CPU не поддерживается LazGate Agent; поддерживаются amd64 и arm64")
		} else if strings.Contains(err.Error(), "Process exited with status 24") {
			err = errors.New("пользователь LazGate Agent уже существует; удалите предыдущую установку агента перед добавлением VPS")
		}

		return c.SafeError(err)
	}
	return nil
}
