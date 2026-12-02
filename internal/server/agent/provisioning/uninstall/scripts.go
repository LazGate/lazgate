package uninstall

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"

	"laz/internal/common/hostlock"
	"laz/internal/common/util"
)

// ProcedureVersion is the version of the installation/removal contract, not
// the upstream VPN release. Changing any embedded procedure requires a bump.
const ProcedureVersion Version = "1.0.0"

//go:embed host.py
var hostSource string

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

// HostLockScript uses a stable system inode, outside all removable state. FD 7
// is inherited by nested installer scripts; reacquiring that descriptor is safe.
const HostLockScript = hostlock.Script

func Script(component Component) (string, error) {
	if !component.Valid() {
		return "", fmt.Errorf("invalid component")
	}
	return "#!/bin/sh\nset -eu\nLAZGATE_PROCEDURE_PATH=$0\nexport LAZGATE_PROCEDURE_PATH\nexec python3 - " + quote(string(component)) + " \"$@\" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'\n" + hostSource + "\nLAZGATE_UNINSTALL_PYTHON\n", nil
}

// PrepareScript transports the exact embedded release procedure over trusted
// SSH; the host saves its digest atomically before installation mutations.
func PrepareScript(component Component) string { return prepareScript(component, "") }

// PrepareInstallationScript durably binds the protocol's intent to its owner
// before OwnBootstrap publishes the separate owner marker or creates accounts.
func PrepareInstallationScript(component Component, owner util.UUID) string {
	if owner.IsZero() || (component != Hysteria && component != Amnezia && component != Masque) {
		panic("invalid installation owner")
	}
	return prepareScript(component, owner.String())
}

func prepareScript(component Component, owner string) string {
	script, err := Script(component)
	if err != nil {
		panic(err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(script))
	return "(\n" + HostLockScript + `procedure=$(mktemp /run/lazgate-uninstaller.XXXXXX)
trap 'rm -f "$procedure"' EXIT
printf '%s' ` + quote(encoded) + ` | base64 -d >"$procedure"
chmod 700 "$procedure"
/bin/sh "$procedure" prepare "$procedure" ` + quote(owner) + `
rm -f "$procedure"
trap - EXIT
)
`
}

func FinishScript(component Component) string {
	path, err := ProcedureVersion.Path(component)
	if err != nil {
		panic(err)
	}
	return "/bin/sh " + quote(path) + " finish-install\n"
}

func CleanupScript(component Component, installation util.UUID) (string, error) {
	if installation.IsZero() {
		return "", fmt.Errorf("installation identity is required")
	}
	if !component.Valid() {
		return "", fmt.Errorf("invalid component")
	}
	dispatcher := `import hashlib,json,os,re,stat,sys
root='/var/lib/lazgate'
component,installation=sys.argv[1:]
for path in [root,root+'/components.json',root+'/uninstallers',root+'/uninstallers/'+component]:
 if os.path.islink(path): raise RuntimeError('unsafe procedure path')
record=None
if os.path.exists(root+'/components.json'):
 r=json.load(open(root+'/components.json'))
 record=r['components'].get(component)
if record:
 versions=record['versions']
 for version in versions:
  if not re.fullmatch(r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)',version): raise RuntimeError('invalid version')
 version=max(versions,key=lambda v:tuple(map(int,v.split('.'))))
 path=root+'/uninstallers/'+component+'/'+version+'.sh'
 expected=versions[version]
else:
 receipt='/var/lib/lazgate-cleanup/'+installation
 for item in ['/var/lib/lazgate-cleanup',receipt,receipt+'/result.json']:
  if os.path.islink(item): raise RuntimeError('unsafe receipt')
 status=json.load(open(receipt+'/result.json'))
 if status.get('component')!=component: raise RuntimeError('receipt component mismatch')
 path=receipt+'/procedure.sh'
 expected=status['sha256']
s=os.lstat(path)
if not stat.S_ISREG(s.st_mode) or s.st_uid!=0 or stat.S_IMODE(s.st_mode)!=0o700: raise RuntimeError('unsafe saved procedure')
if hashlib.sha256(open(path,'rb').read()).hexdigest()!=expected: raise RuntimeError('procedure checksum mismatch')
os.execv('/bin/sh',['/bin/sh',path,'cleanup',installation])
`
	return HostLockScript + "exec python3 -c " + quote(dispatcher) + " " + quote(string(component)) + " " + quote(installation.String()) + "\n", nil
}

// AdoptScript is an explicit action. Normal installation never upgrades an
// external or unknown provenance record based on leftover component files.
func AdoptScript(component Component, installation util.UUID) (string, error) {
	if !component.Valid() || (component != Caddy && installation.IsZero()) {
		return "", fmt.Errorf("invalid adoption identity")
	}
	path, err := ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	return PrepareScript(component) + "/bin/sh " + quote(path) + " adopt " + quote(installation.String()) + "\n", nil
}

func CollectSharedScript() string {
	path, _ := ProcedureVersion.Path(Cascade)
	return "/bin/sh " + quote(path) + " collect-shared\n"
}

func DetachScript(component Component) (string, error) {
	if component != Amnezia && component != Masque {
		return "", fmt.Errorf("invalid Linux cascade participant")
	}
	path, _ := ProcedureVersion.Path(Cascade)
	return "/bin/sh " + quote(path) + " detach " + quote(string(component)) + "\n", nil
}
