package shoes

import (
	"context"
	"errors"
	"strings"
	"time"

	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"laz/internal/server/agent/common"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

const UpdateFork = "shoes.release"

// The worker lives in a transient systemd service. Losing SSH cannot interrupt
// activation or the restoration of the previous executable.
const replaceFork = `
bin=/usr/local/bin/shoes
test -f "$bin" && test ! -L "$bin"
test "$(stat -c '%U:%G:%a' "$bin")" = root:root:755
test "$(systemctl show -p FragmentPath --value shoes.service)" = /etc/systemd/system/shoes.service
test -z "$(systemctl show -p DropInPaths --value shoes.service)"
grep -Fxq 'ExecStart=/usr/local/bin/shoes --no-reload /etc/shoes/config.yaml' /etc/systemd/system/shoes.service
healthy() {
 i=0
 while test "$i" -lt 30; do
  if systemctl is-active --quiet shoes.service && curl --unix-socket /run/shoes/management.sock --max-time 1 -fsS http://localhost/health >/dev/null 2>&1; then
   pid=$(systemctl show -p MainPID --value shoes.service)
   if test "$bin" -ef "/proc/$pid/exe"; then return 0; fi
  fi
  i=$((i+1))
  sleep 1
 done
 return 1
}
healthy
if cmp -s "$tmp/$asset" "$bin"; then exit 0; fi
slot=$(mktemp -d /usr/local/bin/.shoes-update.XXXXXX)
changed=0
finish(){
 code=$?
 trap - EXIT INT TERM HUP
 if test "$changed" = 1; then
  mv -f "$slot/original" "$bin" || exit 81
  systemctl reset-failed shoes.service || :
  systemctl restart shoes.service && healthy || exit 82
 fi
 rm -rf "$slot" "$tmp"
 exit "$code"
}
trap finish EXIT
trap 'exit 1' INT TERM HUP
ln "$bin" "$slot/original"
install -o root -g root -m755 "$tmp/$asset" "$slot/new"
changed=1
mv -f "$slot/new" "$bin"
systemctl restart shoes.service
healthy
changed=0
`

func updateScript(source string, op, owner util.UUID) (string, error) {
	if op.IsZero() || owner.IsZero() {
		return "", errors.New("missing release identity")
	}
	fetch, err := downloadScript(source)
	if err != nil {
		return "", err
	}
	script := fetch + "\ntest \"$(cat /var/lib/lazgate-provisioning/owners/lazgate-shoes-agent)\" = " + owner.String() + "\n" + replaceFork
	return "set -eu\nsystemd-run --unit=shoes-release-" + op.String() + " --collect --wait --quiet /bin/sh -ec " + util.ShellQuote(script) + "\n", nil
}

// Upgrade uses the normal exclusive operation lock, audit trail and journal.
// The source is set by the panel administrator, never supplied by the request.
func (i *Installer) Upgrade(ctx context.Context, p operations.RestartPayload) (string, error) {
	if p.NodeType != model.NodeTypeNativeShoes || p.Command != UpdateFork || i.Hub == nil {
		return "Invalid Shoes update", nil
	}
	node, e := i.store.GetNode(p.NodeID)
	if e != nil || node.Type != p.NodeType || node.Status != model.StatusActive {
		return "Shoes server is unavailable", nil
	}
	instance, e := i.store.GetActiveNodeInstance(p.NodeID)
	if e != nil {
		return "Shoes server is unavailable", nil
	}
	installation, e := i.store.GetActiveAgentInstallation(instance.ID)
	if e != nil || installation.AgentType != "shoes" {
		return "Shoes server is unavailable", nil
	}
	script, e := updateScript(i.ReleaseBase, p.ID, installation.ID)
	if e != nil {
		return "Invalid Shoes release source", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	ready := func() bool {
		v, e := common.Diagnostic(ctx, i.Hub, p.NodeID, protocol.ShoesHealth)
		return e == nil && strings.TrimSpace(v) == "ready"
	}
	if !ready() {
		return "Shoes server is unavailable", nil
	}
	if _, e = provisioning.RunNodeScript(provisioning.DetachedControlContext(ctx), i.store, p.NodeID, script); e != nil {
		return "Shoes update could not be confirmed. Verify the service and the release journal.", nil
	}
	if !ready() {
		return "Shoes health check failed after installation", nil
	}
	return "", nil
}
