package uninstall

import (
	_ "embed"
	"encoding/base64"
	"fmt"

	"laz/internal/common/firewall"
	"laz/internal/common/hostlock"
	contract "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
)

// ProcedureVersion is the version of the installation/removal contract, not
// the upstream VPN release. Changing any embedded procedure requires a bump.
const ProcedureVersion Version = "1.3.33"

//go:embed host.py
var embeddedHostSource string

//go:embed transport_migration.py
var transportMigration string

func pythonString(name, value string) string {
	return fmt.Sprintf("%s = __import__('base64').b64decode('%s').decode()\n", name, base64.StdEncoding.EncodeToString([]byte(value)))
}

var transportSource = pythonString("TRANSPORT_OWNER_FILE", contract.Directory+"/"+contract.TransportOwnerFile) +
	pythonString("MASQUE_RELEASE", contract.MasqueServerRelease) +
	pythonString("MASQUE_RELEASE_DOWNLOAD", contract.DownloadMasqueRelease) +
	pythonString("CASCADE_SOURCE_DEPENDENCY", contract.SourceDependency) +
	pythonString("CASCADE_RESTART_DROPIN_NAME", contract.RestartDropInName) +
	pythonString("CASCADE_ROUTING_RESTART", contract.RoutingRestartDependency) +
	pythonString("CASCADE_SOURCE_RESTART", contract.SourceRestartDependency) +
	pythonString("MASQUE_CASCADE_DROPIN", contract.MasqueCascadeDropIn) +
	pythonString("MASQUE_TRANSPORT_UNIT", contract.MasqueTransportUnit) + transportMigration + "\n"

var hostSource = "UFW_CHANGE_SOURCE = __import__('base64').b64decode('" +
	base64.StdEncoding.EncodeToString([]byte(firewall.UFWChangePythonSource())) + "').decode()\n" +
	"UFW_STOCK_HOOKS_SOURCE = __import__('base64').b64decode('" +
	base64.StdEncoding.EncodeToString([]byte(firewall.CheckStockUFWHooks)) + "').decode()\n" + transportSource + embeddedHostSource

// PythonSource exposes the existing lifecycle primitives to the host update executor.
func PythonSource() string { return hostSource }

// HostLockScript uses a stable system inode, outside all removable state. FD 7
// is inherited by nested installer scripts; reacquiring that descriptor is safe.
const HostLockScript = hostlock.Script

func Script(component Component) (string, error) {
	if !component.Valid() {
		return "", fmt.Errorf("invalid component")
	}
	return "#!/bin/sh\nset -eu\nLAZGATE_PROCEDURE_PATH=$0\nexport LAZGATE_PROCEDURE_PATH\nexec python3 - " + util.ShellQuote(string(component)) + " \"$@\" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'\n" + hostSource + "\nLAZGATE_UNINSTALL_PYTHON\n", nil
}

// PrepareScript transports the exact embedded release procedure over trusted
// SSH; the host saves its digest atomically before installation mutations.
func PrepareScript(component Component) string { return prepareScript(component, "") }

// PrepareInstallationScript durably binds the protocol's intent to its owner
// before OwnBootstrap publishes the separate owner marker or creates accounts.
func PrepareInstallationScript(component Component, owner util.UUID) string {
	if owner.IsZero() || (component != Hysteria && component != Amnezia && component != Masque && component != Shoes) {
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
printf '%s' ` + util.ShellQuote(encoded) + ` | base64 -d >"$procedure"
chmod 700 "$procedure"
/bin/sh "$procedure" prepare "$procedure" ` + util.ShellQuote(owner) + `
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
	return "/bin/sh " + util.ShellQuote(path) + " finish-install\n"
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
work=root+'/updates'
if os.path.islink(work): raise RuntimeError('unsafe update state')
if os.path.isdir(work):
 for name in os.listdir(work):
  path=work+'/'+name+'/state.json'
  if os.path.islink(work+'/'+name) or os.path.islink(path): raise RuntimeError('unsafe update receipt')
  state=json.load(open(path))
  if state['state'] in ('prepared','resuming','running','awaiting_confirmation') or not (state.get('acknowledged') or state.get('observed')):
   raise RuntimeError('active or unacknowledged update prevents cleanup')
life.recover_update_pruning()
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
# Run today's orchestration around the installation's verified resource procedures.
os.environ['LAZGATE_PROCEDURE_PATH']=path
os.dup2(0,3)
sys.argv=[path,component,'cleanup',installation]
try:
 life.main()
except Exception as error:
 print('Incomplete: '+str(error),file=sys.stderr,flush=True)
 sys.exit(1)
`
	dispatcher = "import base64,types\nlife=types.ModuleType('lifecycle')\nexec(base64.b64decode('" + base64.StdEncoding.EncodeToString([]byte(hostSource)) + "'),life.__dict__)\nlife.recover_update_preparations()\n" + dispatcher
	return "LAZGATE_ALLOW_UPDATE_CLEANUP=1\nexport LAZGATE_ALLOW_UPDATE_CLEANUP\n" + HostLockScript + "python3 -c 'exec(open(3).read())' " + util.ShellQuote(string(component)) + " " + util.ShellQuote(installation.String()) + " 3<<'LAZGATE_CLEANUP_DISPATCH'\n" + dispatcher + "\nLAZGATE_CLEANUP_DISPATCH\n", nil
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
	return PrepareScript(component) + "/bin/sh " + util.ShellQuote(path) + " adopt " + util.ShellQuote(installation.String()) + "\n", nil
}

// Detach and shared cleanup also run when no standalone cascade is installed.
// Carry the procedure on stdin without registering a component just to remove it.
func cascadeAction(action string) string {
	return "set -eu\npython3 - cascade " + action + " <<'LAZGATE_CASCADE_ACTION'\n" + hostSource + "\nLAZGATE_CASCADE_ACTION\n"
}
func CollectSharedScript() string {
	return cascadeAction("collect-shared")
}

func DetachScript(component Component) (string, error) {
	return detachProcedure(component, "detach-routing")
}
func DetachFirewallScript(component Component) (string, error) {
	return detachProcedure(component, "detach-firewall")
}
func detachProcedure(component Component, action string) (string, error) {
	if component != Amnezia && component != Masque {
		return "", fmt.Errorf("invalid Linux cascade participant")
	}
	return cascadeAction(action + " " + util.ShellQuote(string(component))), nil
}
