package uninstall

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestSettingsGroupWatchdogsAgreeAfterPartialDeliveryDocker(t *testing.T) {
	testSettingsGroup(t, Hysteria, "hysteria-server")
}

func TestShoesSettingsGroupAfterPartialDeliveryDocker(t *testing.T) {
	testSettingsGroup(t, Shoes, "shoes")
}

func testSettingsGroup(t *testing.T, component Component, service string) {
	name := string(component)
	agent := "lazgate-" + name + "-agent"
	configuration := "/etc/" + name + "/config.yaml"
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_UFW_SYSTEMD_TEST_IMAGE to a disposable systemd image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	vpn := startUFWSystemdFixture(t, ctx, image)
	cascade := startUFWSystemdFixture(t, ctx, image)
	run := func(host, script string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", host, "/bin/bash", "-s")
		cmd.Stdin = strings.NewReader("set -eu\n" + script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("group fixture %s: %v\n%s", host, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	const ready = `for i in $(seq 1 50); do
 if test -S /run/systemd/private; then break; fi
 sleep 0.1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
`
	owner := util.New()
	vpnPath, _ := ProcedureVersion.Path(component)
	cascadePath, _ := ProcedureVersion.Path(Cascade)
	run(vpn, ready+PrepareInstallationScript(component, owner)+"user="+agent+"\nservice="+service+"\nconfig="+configuration+"\n"+`
id -u "$user" >/dev/null 2>&1 || useradd --system --create-home --home-dir "/home/$user" --shell /bin/bash "$user"
install -d -m 700 -o "$user" -g "$user" "/home/$user/.ssh"
ssh-keygen -q -t ed25519 -N '' -f /tmp/group-admin-key
install -m 600 -o "$user" -g "$user" /tmp/group-admin-key.pub "/home/$user/.ssh/authorized_keys"
printf '%s ALL=(root) NOPASSWD:ALL\n' "$user" >"/etc/sudoers.d/$user"
chmod 440 "/etc/sudoers.d/$user"
ssh-keygen -A
systemctl start ssh
install -d "$(dirname "$config")"
for unit in "$service" "$user"; do
 printf '[Service]\nExecStart=/bin/sleep infinity\n' >"/etc/systemd/system/$unit.service"
done
systemctl daemon-reload
systemctl start "$service" "$user"
`)
	run(cascade, ready+PrepareScript(Cascade))
	rawIP, err := exec.CommandContext(ctx, "docker", "inspect", "-f",
		"{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", vpn).Output()
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimSpace(string(rawIP))
	hostKey := run(vpn, "awk '{print $1, $2}' /etc/ssh/ssh_host_ed25519_key.pub\n")
	startTimer := `mkdir -p "/etc/systemd/system/$timer.timer.d"
printf '[Timer]\nOnCalendar=\nOnActiveSec=1s\n' >"/etc/systemd/system/$timer.timer.d/test.conf"
systemctl daemon-reload
systemctl restart "$timer.timer"
`
	for _, scenario := range []string{"partial delivery", "decision unavailable", "no commit before deadline"} {
		group, link := util.New().String(), util.New().String()
		vpnGroup := "/bin/sh " + util.ShellQuote(vpnPath) + " settings-group-"
		peerGroup := "/bin/sh " + util.ShellQuote(cascadePath) + " settings-group-"
		vpnSettings := "/bin/sh " + util.ShellQuote(vpnPath) + " settings-"
		cascadeSettings := "/bin/sh " + util.ShellQuote(cascadePath) + " cascade-settings-"
		installation := owner.String() + " " + group
		run(vpn, vpnGroup+"init "+group+" | grep -Fx 'LAZGATE_DECISION pending'\n")
		public := strings.Split(run(cascade, peerGroup+"key "+group+"\n"), "\n")
		readerKey := strings.TrimPrefix(public[len(public)-1], "LAZGATE_GROUP_KEY ")
		run(vpn, vpnGroup+"authorize "+group+" "+agent+" "+util.ShellQuote(readerKey)+"\n")
		run(cascade, peerGroup+"endpoint "+group+" "+util.ShellQuote(address)+" 22 "+agent+" "+util.ShellQuote(hostKey)+" | grep -Fx 'LAZGATE_DECISION pending'\n")
		peerFiles := "/var/lib/lazgate/settings-groups/" + group
		run(cascade, "ssh -F /dev/null -n -T -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes "+
			"-o HostKeyAlias=lazgate-settings-authority -o UserKnownHostsFile="+util.ShellQuote(peerFiles+"/known-hosts")+" -i "+util.ShellQuote(peerFiles+"/read-key")+
			" "+util.ShellQuote(agent+"@"+address)+" 'printf unexpected-command' | grep -Fx 'LAZGATE_DECISION pending'\n")
		run(vpn, "printf 'old VPN port\n' >"+configuration+"\nexport LAZGATE_SETTINGS_GROUP="+group+"\n"+
			vpnSettings+"begin-group "+installation+"\nprintf 'new VPN port\n' >"+configuration+"\n")
		run(cascade, "export LAZGATE_SETTINGS_GROUP="+group+"\ninstall -d -m 700 /var/lib/lazgate-cascade/operations/"+link+"\n"+
			"touch /var/lib/lazgate-cascade/operations/"+link+"/ready\nprintf 'new cascade endpoint\n' >/tmp/group-endpoint\n"+
			"printf '%s\n' "+util.ShellQuote("printf 'old cascade endpoint\n' >/tmp/group-endpoint")+" | "+cascadeSettings+"arm "+link+"\n"+
			cascadeSettings+"vote "+link+" | grep -Fx 'LAZGATE_SETTINGS prepared'\n")
		expected, vpnContent, cascadeContent := "rolled-back", "old VPN port", "old cascade endpoint"
		if scenario != "no commit before deadline" {
			run(vpn, vpnSettings+"vote "+installation+" | grep -Fx 'LAZGATE_SETTINGS prepared'\n"+
				vpnGroup+"commit "+group+" | grep -Fx 'LAZGATE_DECISION commit'\n")
			// Simulate controller loss after the cascade receives confirmation,
			// before the VPN host receives any finalization command.
			if scenario == "partial delivery" {
				run(cascade, cascadeSettings+"commit "+link+" | grep -Fx 'LAZGATE_SETTINGS committed'\n")
			} else {
				run(vpn, "systemctl stop ssh.socket 2>/dev/null || true\nsystemctl stop ssh.service\n")
				run(cascade, "timer=lazgate-settings-cascade-"+link+"\n"+startTimer+
					"for i in $(seq 1 50); do if journalctl -u \"$timer.service\" --no-pager | grep -q 'non-zero exit status'; then break; fi; sleep .2; done\n"+
					"journalctl -u \"$timer.service\" --no-pager | grep -q 'non-zero exit status'\n"+
					cascadeSettings+"check "+link+" | grep -Fx 'LAZGATE_SETTINGS prepared'\ngrep -Fx 'new cascade endpoint' /tmp/group-endpoint\n")
				run(vpn, "systemctl start ssh\n")
			}
			expected, vpnContent, cascadeContent = "committed", "new VPN port", "new cascade endpoint"
		} else {
			// Simulate authority expiry while only the cascade has voted.
			run(vpn, "sed -i 's/[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] [0-9:]* UTC/2000-01-01 00:00:00 UTC/' /var/lib/lazgate/settings-groups/"+group+"/decision.json\n")
			run(cascade, "timer=lazgate-settings-cascade-"+link+"\n"+startTimer)
		}
		run(vpn, "timer=lazgate-settings-"+name+"-"+group+"\n"+startTimer)
		run(vpn, "for i in $(seq 1 60); do if "+vpnSettings+"status "+installation+" | grep -Fx 'LAZGATE_SETTINGS "+expected+"'; then break; fi; sleep .2; done\n"+
			vpnSettings+"status "+installation+" | grep -Fx 'LAZGATE_SETTINGS "+expected+"'\ngrep -Fx "+util.ShellQuote(vpnContent)+" "+configuration+"\n")
		run(cascade, "for i in $(seq 1 110); do if "+cascadeSettings+"check "+link+" | grep -Fx 'LAZGATE_SETTINGS "+expected+"'; then break; fi; sleep .2; done\n"+
			cascadeSettings+"check "+link+" | grep -Fx 'LAZGATE_SETTINGS "+expected+"'\ngrep -Fx "+util.ShellQuote(cascadeContent)+" /tmp/group-endpoint\n")
		run(vpn, vpnGroup+"revoke "+group+" "+agent+"\ncmp /tmp/group-admin-key.pub /home/"+agent+"/.ssh/authorized_keys\n")
		t.Logf("%s — %s: VPN %q and cascade %q", scenario, expected, vpnContent, cascadeContent)
	}
}
