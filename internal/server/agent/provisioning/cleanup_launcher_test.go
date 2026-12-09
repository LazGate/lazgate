package provisioning

import (
	"bufio"
	"context"
	"laz/internal/common/firewall"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func TestCleanupLauncherFramesLargeScriptAndACK(t *testing.T) {
	dir := t.TempDir()
	script := strings.Repeat("# large script payload\n", 32768) + "printf 'RESULT\\n'; read -r reply; test \"$reply\" = ACK || exit 92; printf 'CONFIRMED\\n'\n"
	command := exec.Command("python3", "-c", cleanupWriter, strconv.Itoa(len(script)), "cleanup-vpn.sh")
	command.Env = append(os.Environ(), "RUNTIME_DIRECTORY="+dir)
	// Sending both frames together detects buffered readers swallowing the ACK.
	command.Stdin = strings.NewReader(script + "ACK\n")
	out, err := command.CombinedOutput()
	if err != nil || string(out) != "RESULT\nCONFIRMED\n" {
		t.Fatalf("%v: %s", err, out)
	}
	if len(cleanupLaunchCommand("test", "test-run", "cleanup-vpn.sh", len(script))) > 8192 {
		t.Fatal("large exec argument")
	}
}

func TestCleanupLauncherRejectsIncompleteScript(t *testing.T) {
	dir := t.TempDir()
	command := exec.Command("python3", "-c", cleanupWriter, "100", "cleanup-vpn.sh")
	command.Env = append(os.Environ(), "RUNTIME_DIRECTORY="+dir)
	command.Stdin = strings.NewReader("short")
	out, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "incomplete cleanup script") {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestCleanupCommandReadsQuotedMultilineArgument(t *testing.T) {
	scanner := bufio.NewScanner(strings.NewReader("LAZGATE_ACTION_EXIT 0 1\nlast'\nreal output\n"))
	var output strings.Builder
	command, err := readCleanupCommand(scanner, "/bin/sh -c 'first", &output)
	if err != nil || command != "/bin/sh -c 'first\nLAZGATE_ACTION_EXIT 0 1\nlast'" || !scanner.Scan() || scanner.Text() != "real output" {
		t.Fatal("command or result frame was split", err)
	}
}

func TestNestedCleanupScriptKeepsVerifiedSourceAndPath(t *testing.T) {
	path := "/run/lazgate-cleanup-1234-5678/lazgate-action-abcdefgh/check-ufw-hooks.sh"
	command := "/bin/sh " + path
	display := "# " + path + "\n" + firewall.CheckStockUFWHooks + "\n# Exec\n" + command
	result, kind := nestedCleanupScript(context.Background(), display, command)
	if kind != "ssh.script" || result != display {
		t.Fatal("missing source or invocation")
	}
	if _, kind = nestedCleanupScript(context.Background(), strings.Replace(display, "set -eu", "unverified", 1), command); kind != "ssh.exec" {
		t.Fatal("unverified remote source treated as local code")
	}
}

func TestLegacyCleanupFirewallAndPackageTitles(t *testing.T) {
	for command, want := range map[string]string{
		"iptables -w 10 -t filter -S":                       "Проверить правила таблицы filter (IPv4)",
		"iptables -w 10 -t nat -S":                          "Проверить правила таблицы nat (IPv4)",
		"ip6tables -w 10 -t nat -S":                         "Проверить правила таблицы nat (IPv6)",
		"env LC_ALL=C ip6tables -w 5 -S":                    "Проверить правила таблицы filter (IPv6)",
		"iptables -w 5 -t nat -S POSTROUTING":               "Проверить правила цепочки POSTROUTING таблицы nat (IPv4)",
		"iptables -w 10 -t filter -C INPUT -j LZ_MASQUE_IN": "Проверить наличие правила в цепочке INPUT таблицы filter (IPv4)",
		"iptables -w 5 -t nat -D POSTROUTING -m comment --comment 'private comment' -j MASQUERADE": "Удалить правило из цепочки POSTROUTING таблицы nat (IPv4)",
		"ip6tables -w 5 -I FORWARD 2 -j ACCEPT":                                                    "Вставить правило в цепочку FORWARD таблицы filter (IPv6)",
		"iptables -w 10 -t mangle -F LZC_IN":                                                       "Очистить цепочку LZC_IN таблицы mangle (IPv4)",
		"iptables -w 10 -t mangle -X LZC_IN":                                                       "Удалить пустую цепочку LZC_IN таблицы mangle (IPv4)",
		"dpkg-query -W '-f=${db:Status-Status}' amneziawg-tools":                                   "Проверить состояние пакета amneziawg-tools",
		"dpkg-query -W '-f=${db:Status-Status}' amneziawg-dkms":                                    "Проверить состояние пакета amneziawg-dkms",
		"dpkg-query --help":        "Запустить dpkg-query из сохранённой процедуры",
		"sh -c 'iptables -w 5 -S'": "Запустить sh из сохранённой процедуры",
	} {
		if got := legacyCleanupCommandPurpose(command); got != want {
			t.Errorf("%s: got %q, want %q", command, got, want)
		}
	}
}
