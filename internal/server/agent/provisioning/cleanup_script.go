package provisioning

import (
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/firewall"
	cascadecontract "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
)

var nestedScriptPath = regexp.MustCompile(`^/run/(?:lazgate-cleanup-[a-f0-9-]+/)?lazgate-action-[a-zA-Z0-9_]{8}/[a-z-]+\.(py|sh)$`)

// A remote process may print arbitrary text. Retain the complete staged source
// only when it matches the local release, and filter its dynamic arguments.
func nestedCleanupScript(ctx context.Context, display, command string) (string, string) {
	heading, body, ok := strings.Cut(display, "\n")
	filename := strings.TrimPrefix(heading, "# ")
	if !ok || !nestedScriptPath.MatchString(filename) {
		return display, "ssh.exec"
	}
	var source string
	kind := "ssh.script"
	switch path.Base(filename) {
	case "check-ufw-hooks.sh":
		source = firewall.CheckStockUFWHooks
	case "apply-firewall.py":
		source = firewall.UFWChangePythonSource()
		kind = "ssh.python"
	case "download-masque.sh":
		source = "set -eu\ntmp=$1\nmasque_release=$2\n" + cascadecontract.DownloadMasqueRelease
	default:
		return display, "ssh.exec"
	}
	if body != source+"\n# Exec\n"+command {
		return display, "ssh.exec"
	}
	safe := executionText(ctx, strings.ReplaceAll(command, filename, "<script>"))
	return heading + "\n" + source + "\n# Exec\n" + strings.ReplaceAll(safe, "<script>", filename), kind
}

// systemd owns the per-run directory, including cleanup after signals or loss
// of the SSH launcher. The private directory lives on /run across no reboot.
const cleanupWriter = `import os,sys
remaining=int(sys.argv[1])
os.umask(0o077)
path=os.path.join(os.environ['RUNTIME_DIRECTORY'],sys.argv[2])
try:
    script=open(path,'xb')
except OSError as error:
    sys.exit('cannot create script %s: %s'%(path,error))
try:
    with script:
        while remaining:
            data=os.read(0,min(65536,remaining))
            if not data: sys.exit('incomplete cleanup script: '+path)
            script.write(data)
            remaining-=len(data)
except OSError as error:
    sys.exit('cannot write script %s: %s'%(path,error))
os.environ['LAZGATE_CLEANUP_SCRIPT']=path
try:
    os.execv('/bin/sh',['/bin/sh',path])
except OSError as error:
    sys.exit('cannot start /bin/sh for %s: %s'%(path,error))
`

const cleanupLauncher = `import json,os,sys
unit,directory,size,name=sys.argv[1:5]
ancestors={}
pid=os.getpid()
while pid>1:
    fields=open('/proc/%d/stat'%pid).read().rsplit(')',1)[1].split()
    ancestors[str(pid)]=fields[19]
    pid=int(fields[1])
os.execvp('systemd-run',['systemd-run','--quiet','--wait','--pipe','--collect','--unit='+unit,
    '--property=RuntimeDirectory='+directory,'--property=RuntimeDirectoryMode=0700',
    '--property=RuntimeMaxSec=30min','--setenv=LAZGATE_CLEANUP_ANCESTORS='+json.dumps(ancestors,separators=(',',':')),
    'python3','-c',sys.argv[5],size,name])
`

func cleanupLaunchCommand(unit, directory, name string, size int) string {
	return "python3 -c " + util.ShellQuote(cleanupLauncher) + " " + util.ShellQuote(unit) + " " + util.ShellQuote(directory) + " " + strconv.Itoa(size) + " " + util.ShellQuote(name) + " " + util.ShellQuote(cleanupWriter)
}

// Only callers that generate credential-free source may use the file-backed
// transport. Protocol data (including acknowledgement material) stays on stdin.
func stagedCleanupCommand(conn *ssh.Client, unit, name, source string) (string, *sshActionDetails) {
	directory := unit + "-" + util.New().String()
	path := "/run/" + directory + "/" + name
	command := cleanupLaunchCommand(unit, directory, name, len(source))
	if conn.User() != "root" {
		command = "sudo -n " + command
	}
	return command, &sshActionDetails{Kind: "ssh.script", Host: conn.RemoteAddr().String(), Command: "# " + path + "\n" + source + "\n# Exec\n/bin/sh " + path}
}

func RunCleanupMarkerSSH(ctx context.Context, conn *ssh.Client, operation util.UUID, source string) (string, error) {
	unit := "lazgate-marker-" + operation.String() + "-" + util.New().String()
	command, details := stagedCleanupCommand(conn, unit, "operation-marker.sh", source)
	return runSSHCommand(withActionName(ctx, "Проверка и сохранение состояния операции на VPS"), conn, "root", command, source, details)
}
