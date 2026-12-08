package provisioning

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"strings"
)

const stageRoot = "/var/lib/lazgate-provisioning"

func stageDirectory(id util.UUID, stage string) string {
	return stageRoot + "/" + id.String() + "/stages/" + stage
}
func stageUnit(id util.UUID, stage string) string {
	return "lazgate-stage-" + id.String() + "-" + stage + ".service"
}
func stageObserveScript(id util.UUID, stage string) string {
	return `set -eu
 dir=` + util.ShellQuote(stageDirectory(id, stage)) + `
 unit=` + util.ShellQuote(stageUnit(id, stage)) + `
 state=absent
 active=$(systemctl show -p ActiveState --value "$unit" 2>/dev/null || true)
 case "$active" in active|activating|deactivating) state=running;; esac
 if test "$state" != running && test -d "$dir"; then
  state=stopped
  if test -f "$dir/state"; then state=$(cat "$dir/state"); fi
  case "$state" in running|verifying|recovering|waiting) state=stopped;; esac
 fi
 if test "$state" = running && test -f "$dir/state"; then
  saved=$(cat "$dir/state")
  case "$saved" in waiting|recovering|verifying) state=$saved;; esac
 fi
 if test "$active" != active && test "$active" != activating && test -f "$dir/reboot-boot" && test "$(cat "$dir/reboot-boot")" = "$(cat /proc/sys/kernel/random/boot_id)"; then state=waiting_reboot; fi
 printf 'LAZGATE_STAGE_V1\n%s\n' "$state"
 cat "$dir/attempt" 2>/dev/null || echo 0
 cat /proc/sys/kernel/random/boot_id
 uname -r
 cat "$dir/action" 2>/dev/null || echo none
 if test -f "$dir/exit"; then cat "$dir/exit"; elif test "$(systemctl show -p ExecMainCode --value "$unit" 2>/dev/null || true)" = 1; then
 systemctl show -p ExecMainStatus --value "$unit"
else echo unknown; fi
 started=0; finished=0
 test ! -f "$dir/started" || started=$(cat "$dir/started")
 test ! -f "$dir/finished" || finished=$(cat "$dir/finished")
 printf 'META %s %s\n' "$started" "$finished"
 if test -f "$dir/boot" && test "$(cat "$dir/boot")" != "$(cat /proc/sys/kernel/random/boot_id)"; then echo 'Server rebooted; previous action result requires verification'; fi
 if test -f "$dir/attempt"; then
  attempt=$(cat "$dir/attempt")
  if test -f "$dir/attempt-$attempt.log" && test "$(stat -c %s "$dir/attempt-$attempt.log")" -gt 8000; then echo '[remote output truncated]'; fi
  tail -c 8000 "$dir/attempt-$attempt.log" 2>/dev/null || true
 fi
 if test "$state" = stopped; then systemctl show -p Result -p ExecMainCode -p ExecMainStatus "$unit" 2>/dev/null || true; fi
`
}
func encodedFile(path, body string) string {
	return "printf '%s' " + util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(body))) + " | base64 -d >" + util.ShellQuote(path) + "\n"
}
func stageStartScript(id, retry util.UUID, p Stage) string {
	dir := stageDirectory(id, p.ID)
	unit := stageUnit(id, p.ID)
	body := stageJob(dir, p)
	hash := stageFingerprint(dir, p)
	var install strings.Builder
	install.WriteString(encodedFile(dir+".next/run.sh", body))
	install.WriteString(encodedFile(dir+".next/inputs.sh", "set -eu\n"+p.InputsProbe+"\n"))
	install.WriteString(encodedFile(dir+".next/version", fmt.Sprintln(p.Version)))
	install.WriteString(encodedFile(dir+".next/operation", id.String()+"\n"))
	install.WriteString(encodedFile(dir+".next/stage", p.ID+"\n"))
	for _, a := range p.Actions {
		install.WriteString(encodedFile(dir+".next/"+a.ID+".run", "set -eu\n"+a.Run+"\n"))
		install.WriteString(encodedFile(dir+".next/"+a.ID+".verify", "set -eu\n"+a.Verify+"\n"))
		install.WriteString(encodedFile(dir+".next/"+a.ID+".recover", "set -eu\n"+a.Recover+"\n"))
	}
	unitBody := "[Unit]\nDescription=LazGate stage " + p.ID + "\nAfter=network-online.target\n[Service]\nType=oneshot\nExecStart=/bin/sh " + dir + "/run.sh\nTimeoutStartSec=2h\nKillMode=control-group\n"
	return `set -eu
umask 077
parent=` + util.ShellQuote(stageRoot+"/"+id.String()+"/stages") + `
while :; do test ! -L "$parent" || exit 78; test "$parent" != / || break; parent=$(dirname "$parent"); done
install -d -m 700 ` + util.ShellQuote(stageRoot) + ` ` + util.ShellQuote(stageRoot+"/"+id.String()) + ` ` + util.ShellQuote(stageRoot+"/"+id.String()+"/stages") + `
exec 8>` + util.ShellQuote(stageRoot+"/"+id.String()+"/stages/control.lock") + `
flock -w 10 8
cancel=` + util.ShellQuote(stageRoot+"/"+id.String()+"/cancel-request") + `
if test -f "$cancel"; then
 cancelled_attempt=$(cat "$cancel")
 if test "$cancelled_attempt" = all || test "$cancelled_attempt" = ` + util.ShellQuote(retry.String()) + `; then echo 'Operation cancellation already requested' >&2; exit 78; fi
 rm -f "$cancel"
fi
active=$(systemctl show -p ActiveState --value ` + util.ShellQuote(unit) + ` 2>/dev/null || true)
case "$active" in active|activating|deactivating) exit 0;; esac
if ! test -d ` + util.ShellQuote(dir) + `; then
 rm -rf ` + util.ShellQuote(dir+".next") + `
 mkdir -m 700 ` + util.ShellQuote(dir+".next") + `
` + install.String() + encodedFile(dir+".next/plan", hash+"\n") + `
 date +%s >` + util.ShellQuote(dir+".next/created") + `
 mv ` + util.ShellQuote(dir+".next") + ` ` + util.ShellQuote(dir) + `
 sync
fi
cd ` + util.ShellQuote(dir) + `
test "$(cat plan)" = ` + util.ShellQuote(hash) + ` || { echo 'Saved stage plan differs; intervention required; no commands replaced' >&2; exit 78; }
` + encodedFile("/etc/systemd/system/"+unit+".next", unitBody) + `
mv ` + util.ShellQuote("/etc/systemd/system/"+unit+".next") + ` ` + util.ShellQuote("/etc/systemd/system/"+unit) + `
retry=` + util.ShellQuote(retry.String()) + `
if test "$retry" != '00000000-0000-0000-0000-000000000000' && { ! test -f retry || test "$(cat retry)" != "$retry"; }; then
 printf '%s\n' "$retry" >retry.next; mv retry.next retry
 rm -f cancel-request
 printf 'planned\n' >state.next; mv state.next state
 # Manual retry grants three further attempts, without erasing history.
 n=0; if test -f attempt; then n=$(cat attempt); fi
 echo $((n + 3)) >limit.next; mv limit.next limit
 date +%s >created.next; mv created.next created
fi
if test -f state && test "$(cat state)" = intervention && test -f retry && test "$(cat retry)" = "$retry"; then
 echo 'Recovery still requires intervention; inspect the last attempt' >&2; exit 78
fi
n=0; test ! -f attempt || n=$(cat attempt)
limit=3; test ! -f limit || limit=$(cat limit)
test "$n" -lt "$limit" || { echo 'Stage recovery attempt limit reached' >&2; exit 78; }
remaining=$(($(cat created) + 21600 - $(date +%s)))
test "$remaining" -gt 0 || { echo 'Stage time budget exhausted' >&2; exit 78; }
if test "$remaining" -gt 7200; then remaining=7200; fi
sed -i "s/TimeoutStartSec=2h/TimeoutStartSec=$remaining/" ` + util.ShellQuote("/etc/systemd/system/"+unit) + `
systemctl daemon-reload
systemctl reset-failed ` + util.ShellQuote(unit) + ` 2>/dev/null || true
systemctl start --no-block ` + util.ShellQuote(unit) + `
`
}

func stageJob(dir string, p Stage) string {
	var actions strings.Builder
	for _, a := range p.Actions {
		fmt.Fprintf(&actions, "perform %s\n", util.ShellQuote(a.ID))
	}
	return `#!/bin/sh
set -eu
umask 077
cd ` + util.ShellQuote(dir) + `
atomic() {
 printf '%s\n' "$2" >"$1.next"; mv "$1.next" "$1"
 if test -n "${history:-}"; then cp "$1" "$history/$1.next"; mv "$history/$1.next" "$history/$1"; fi
}
cancelled() { if test -f cancel-request; then atomic state cancelled; sync; exit 0; fi; }
cancelled
n=0; if test -f attempt; then n=$(cat attempt); fi
limit=3; if test -f limit; then limit=$(cat limit); fi
if test "$n" -ge "$limit" || test "$(date +%s)" -gt "$(($(cat created) + 21600))"; then
 atomic state intervention; exit 1
fi
n=$((n + 1)); atomic attempt "$n"
history=attempt-$n
mkdir -m 700 "$history"
cp plan "$history/plan"
# Keep a bounded tail per attempt; a verbose compiler must not fill the VPS.
attempt_log=attempt-$n.log
: >"$attempt_log"
rm -f log-fifo
mkfifo -m 600 log-fifo
awk -v path="$attempt_log" '
 { line=$0; if(length(line)>8192) {line=substr(line,length(line)-8191);cut=1}
   data=data line "\n";if(length(data)>65536){data=substr(data,length(data)-65535);cut=1}
   printf "%s%s", (cut ? "[remote output truncated]\n" : ""), data >path;close(path)
 }' <log-fifo &
logger=$!
exec >log-fifo 2>&1
rm -f exit finished action
finish() { code=$?; atomic exit "$code"; if test -n "${action:-}"; then atomic "$action.exit" "$code"; fi; atomic finished "$(date +%s)"; if test "$code" = 78; then atomic state intervention; elif test -f cancel-request; then atomic state cancelled; elif test "$code" != 0; then atomic state failed; fi; sync; exec 1>/dev/null 2>&1; wait "$logger" || true; rm -f log-fifo; }
trap finish EXIT
atomic started "$(date +%s)"
atomic boot "$(cat /proc/sys/kernel/random/boot_id)"
atomic kernel "$(uname -r)"
atomic architecture "$(uname -m)"
/bin/sh inputs.sh >input-values
atomic inputs "$(sha256sum input-values | cut -d' ' -f1)"
rm input-values
atomic state running
atomic state waiting
# Node-wide serialization includes all protocols and operations.
` + uninstall.HostLockScript + `
atomic state running
perform() {
 cancelled
 action=$1
 atomic action "$action"
 rm -f "$action.exit"
 atomic state verifying
 # A check runs in its own shell: set -e must not be disabled by an if function.
 if /bin/sh "$action.verify"; then
  atomic "$action.confirmed" "$(date +%s)"; atomic "$action.exit" 0; return
 fi
 if test -f "$action.intent"; then
  atomic state recovering
  /bin/sh "$action.recover"
 fi
 cancelled
 atomic "$action.intent" "$(date +%s)"
 atomic state running
 sync
 /bin/sh "$action.run"
 atomic state verifying
 /bin/sh "$action.verify"
 atomic "$action.confirmed" "$(date +%s)"
 atomic "$action.exit" 0
 sync
}
` + actions.String() + `
cancelled
/bin/sh inputs.sh >input-values
current_inputs=$(sha256sum input-values | cut -d' ' -f1); rm input-values
test "$current_inputs" = "$(cat inputs)" || { echo 'Stage inputs changed during execution; verification and recovery required'; exit 75; }
atomic state done
`
}
func stageCancelScript(id util.UUID, attempt ...string) string {
	token := util.UUID{}.String()
	if len(attempt) > 0 {
		token = attempt[0]
	}
	return `set -eu
umask 077
root=` + util.ShellQuote(stageRoot+"/"+id.String()) + `
parent="$root/stages"
while :; do test ! -L "$parent" || exit 78; test "$parent" != / || break; parent=$(dirname "$parent"); done
install -d -m 700 "$root" "$root/stages"
exec 8>"$root/stages/control.lock"
flock -w 10 8
printf '%s\n' ` + util.ShellQuote(token) + ` >"$root/cancel-request.next"
mv "$root/cancel-request.next" "$root/cancel-request"
running=0
inspect_unit() {
 code=0
 status=$(systemctl show -p LoadState -p ActiveState -p Job "$1" 2>/dev/null) || code=$?
 load=$(printf '%s\n' "$status" | sed -n 's/^LoadState=//p')
 active=$(printf '%s\n' "$status" | sed -n 's/^ActiveState=//p')
 job=$(printf '%s\n' "$status" | sed -n 's/^Job=//p')
 if test "$load" = not-found; then return; fi
 test "$code" = 0 && test -n "$job" || { echo 'Cannot confirm remote executor stopped' >&2; exit 1; }
 case "$active" in
 inactive|failed) case "$job" in 0|0\ *) ;; *) running=1;; esac;;
 active|activating|deactivating|reloading) running=1;;
 *) echo 'Unknown remote executor state' >&2; exit 1;;
 esac
}
inspect_unit lazgate-upgrade-` + id.String() + `.service
for dir in "$root/stages"/*; do
 test -d "$dir" || continue
 touch "$dir/cancel-request"
 inspect_unit lazgate-stage-` + id.String() + `-${dir##*/}.service
done
sync
if test "$running" = 1; then echo RUNNING; else echo STOPPED; fi
`
}

func stageFingerprint(dir string, p Stage) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d:%t:%s", p.Version, p.KernelBound, stageJob(dir, p)+p.InputsProbe)
	for _, a := range p.Actions {
		fmt.Fprintf(&b, "%q%q%q%q", a.ID, a.Run, a.Verify, a.Recover)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
}
func stageObservePlanScript(id util.UUID, p Stage) string {
	script := stageObserveScript(id, p.ID)
	guard := ""
	if p.KernelBound {
		guard += `if test "$state" = done && test "$(cat "$dir/kernel" 2>/dev/null)" != "$(uname -r)"; then state=stopped; fi
`
	}
	if p.InputsProbe != "" {
		guard += `if test "$state" = done; then
 current_inputs=$(/bin/sh "$dir/inputs.sh" | sha256sum | cut -d' ' -f1)
 if test "$current_inputs" != "$(cat "$dir/inputs" 2>/dev/null)"; then state=stopped; fi
fi
`
	}
	guard += `if test "$active" != active && test "$active" != activating && test "$active" != deactivating && test -f "$dir/plan" && test "$(cat "$dir/plan")" != ` + util.ShellQuote(stageFingerprint(stageDirectory(id, p.ID), p)) + `; then state=plan_mismatch; fi
`
	var actions strings.Builder
	for _, a := range p.Actions {
		actions.WriteString("action=" + util.ShellQuote(a.ID) + `
if test -f "$dir/attempt"; then
 history="$dir/attempt-$(cat "$dir/attempt")"
 if test -f "$history/$action.confirmed" || test -f "$history/$action.intent"; then
  action_state=running; kind=check; began=0; ended=0; code=unknown
  if test -f "$history/$action.intent"; then kind=run; began=$(cat "$history/$action.intent"); fi
  if test -f "$history/$action.confirmed"; then action_state=done; ended=$(cat "$history/$action.confirmed"); fi
  if test "$action_state" != done && test "$state" = stopped; then action_state=stopped; fi
  if test -f "$history/$action.exit"; then code=$(cat "$history/$action.exit"); if test "$code" != 0; then action_state=failed; fi; fi
  printf 'ACTION %s %s %s %s %s %s\n' "$action" "$action_state" "$kind" "$began" "$ended" "$code"
 fi
fi
`)
	}
	script = strings.Replace(script, ` if test -f "$dir/boot"`, actions.String()+` if test -f "$dir/boot"`, 1)
	return strings.Replace(script, " printf 'LAZGATE_STAGE_V1", guard+" printf 'LAZGATE_STAGE_V1", 1)
}
