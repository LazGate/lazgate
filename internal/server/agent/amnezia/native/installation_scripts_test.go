package native

import (
	"os/exec"
	"strings"
	"testing"

	"laz/internal/server/agent/provisioning"
)

func TestAgentInstallationGrantsParentDirectoryTraversal(t *testing.T) {
	script := RenderAgentInstallScript(provisioning.AgentInstallScriptInput{})
	for _, command := range []string{"sudo chgrp lazgate-amnezia-agent /etc/amnezia\n", "sudo chmod g+x /etc/amnezia\n"} {
		if !strings.Contains(script, command) {
			t.Fatalf("missing parent directory access: %s", command)
		}
	}
}

func TestAWGProductionScripts(t *testing.T) {
	s := InterfaceOptions{NodeName: "server ' quoted", Subnet: "10.8.1.0/24", ListenPort: 51820}
	scripts := []string{awgPrepareScript(), awgLaunchScript(s), prepareManagedInterfaceScript(s), verifyInstallerScript, startInterfaceScript, seedSnapshotScript, installRestoreHookScript, awgVerifyScript(s)}
	for _, check := range InstallationChecks(s) {
		scripts = append(scripts, check.Script)
	}
	for n, script := range scripts {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("script %d syntax: %s %v", n, out, err)
		}
	}
	launch := awgLaunchScript(s)
	for _, flag := range []string{"dkms autoinstall", "modprobe amneziawg", "HeaderProtectionKey", "ln \"$conf.next\" \"$conf\""} {
		if !strings.Contains(launch, flag) {
			t.Fatal(flag)
		}
	}
	if strings.Contains(launch, "AWG_BRANCH=") || strings.Contains(launch, "--force") {
		t.Fatal("unsafe installer override")
	}
	unit := awgAgentUnit()
	if strings.Contains(unit, "ReadWritePaths=/etc") || strings.Contains(unit, "/etc/amnezia/amneziawg /dev/shm") {
		t.Fatal("agent can edit root hooks")
	}
	if !strings.Contains(prepareManagedInterfaceScript(s)+installRestoreHookScript, "ExecStartPost=/usr/bin/awg syncconf") {
		t.Fatal("offline runtime restart loses peers")
	}
}
