package provisioning

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/server/agent/provisioning/uninstall"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
)

type certificateRetryKey struct{}

func WithCertificateRetry(ctx context.Context, id util.UUID) context.Context {
	return context.WithValue(ctx, certificateRetryKey{}, id)
}

var ErrCertificatePending = errors.New("certificate issuance is still running")

type ACMEProblem struct {
	Type       string    `json:"type"`
	Detail     string    `json:"detail"`
	HTTPStatus int       `json:"status"`
	RetryAt    time.Time `json:"retry_at"`
}

func (p *ACMEProblem) Error() string {
	text := fmt.Sprintf("ACME %s (HTTP %d): %s", p.Type, p.HTTPStatus, diagnostics.Text(p.Detail))
	if !p.RetryAt.IsZero() {
		text += "; retry after " + p.RetryAt.UTC().Format(time.RFC3339)
	}
	return text
}

// The observer records the ACME HTTP problem and Retry-After header directly,
// before Certbot converts it into human-readable log text.
const certbotObserver = `import datetime, email.utils, json, os, sys
import requests.sessions
from certbot.main import main
send = requests.sessions.Session.send
def observed(self, request, **kwargs):
    response = send(self, request, **kwargs)
    if response.status_code >= 400 and 'application/problem+json' in response.headers.get('Content-Type', ''):
        body = response.json()
        problem = {'type': body.get('type', ''), 'detail': body.get('detail', ''), 'status': response.status_code}
        retry = response.headers.get('Retry-After')
        if retry:
            try:
                when = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=int(retry)) if retry.isdigit() else email.utils.parsedate_to_datetime(retry)
                if when.tzinfo is None: when = when.replace(tzinfo=datetime.timezone.utc)
                problem['retry_at'] = when.astimezone(datetime.timezone.utc).isoformat().replace('+00:00', 'Z')
            except (ValueError, TypeError, OverflowError): pass
        with open('problem.next', 'w') as output: json.dump(problem, output)
        os.chmod('problem.next', 0o600)
        os.replace('problem.next', 'problem.json')
    return response
requests.sessions.Session.send = observed
sys.exit(main(sys.argv[1:]))
`

// A detached single attempt survives SSH loss and server restart. Re-delivery
// polls the saved outcome instead of issuing another order. Only an explicit
// CA retry time permits another automatic attempt.
func CertificateJob(ctx context.Context, run RunCommand, id util.UUID, script string) error {
	if id.IsZero() {
		return errors.New("certificate operation identity is required")
	}
	retry, _ := ctx.Value(certificateRetryKey{}).(util.UUID)
	out, err := run(withoutHostLock(WithActionName(ctx, "Request or check the TLS certificate")), CertificateJobScript(id, script, retry))
	if err != nil {
		return err
	}
	header, body, _ := strings.Cut(strings.TrimSpace(out), "\n")
	switch header {
	case "RUNNING":
		return ErrCertificatePending
	case "DONE":
		return nil
	case "PROBLEM":
		var problem ACMEProblem
		if err = json.Unmarshal([]byte(body), &problem); err != nil {
			return errors.New("invalid ACME problem response")
		}
		return &problem
	case "FAILED":
		return fmt.Errorf("certificate command failed: %s", diagnostics.Text(body))
	default:
		return errors.New("unknown certificate issuance status")
	}
}
func CertificateJobScript(id util.UUID, script string, retries ...util.UUID) string {
	retry := ""
	if len(retries) > 0 && !retries[0].IsZero() {
		retry = retries[0].String()
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(script)))
	dir := "/var/lib/lazgate-provisioning/" + id.String() + "/certificate-" + fingerprint
	name := "lazgate-certificate-" + id.String() + "-" + fingerprint
	script = strings.Replace(script, "certbot certonly", "/usr/bin/python3 "+dir+"/observer.py certonly", 1)
	body := "#!/bin/sh\n" + uninstall.HostLockScript + "set -eu\numask 077\ncd " + dir + "\nexec 9>lock\nflock -n 9 || exit 0\ntest ! -f exit-code || exit 0\ntrap 'code=$?; echo $code >exit-code.next; mv exit-code.next exit-code' EXIT\nexec >output.log 2>&1\n" + script
	unit := "[Unit]\nDescription=LazGate certificate issuance\nAfter=network-online.target\nWants=network-online.target\n[Service]\nType=oneshot\nExecStart=/bin/sh " + dir + "/run.sh\nTimeoutStartSec=15min\n[Install]\nWantedBy=multi-user.target\n"
	encode := func(v string) string { return util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(v))) }
	return fmt.Sprintf(`set -eu
umask 077
install -d -m 700 %s
cd %s
exec 8>launch.lock
flock -w 30 8
if ! test -f ready; then
 printf '%%s' %s | base64 -d >run.sh.next
 mv run.sh.next run.sh
 printf '%%s' %s | base64 -d >observer.py
 printf '%%s' %s | base64 -d >/etc/systemd/system/%s.service
 systemctl daemon-reload
 systemctl enable %s.service >/dev/null
 touch ready
fi
retry=%s
if test -n "$retry" && test "$(cat retry-id 2>/dev/null || true)" != "$retry"; then
 printf '%%s' "$retry" >retry-id.next; mv retry-id.next retry-id
 if test -f exit-code && test "$(cat exit-code)" != 0; then
  if ! test -f problem.json || /usr/bin/python3 -c 'import json,datetime,sys; p=json.load(open("problem.json")); t=p.get("retry_at"); sys.exit(0 if not t or datetime.datetime.fromisoformat(t.replace("Z","+00:00")) <= datetime.datetime.now(datetime.timezone.utc) else 1)'; then
   mv exit-code previous-exit-code
   if test -f problem.json; then mv problem.json previous-problem.json; fi
  fi
 fi
fi
if test -f exit-code; then
 if test "$(cat exit-code)" = 0; then echo DONE; exit 0; fi
 if test -f problem.json; then
  if /usr/bin/python3 -c 'import json,datetime,sys; p=json.load(open("problem.json")); t=p.get("retry_at"); sys.exit(0 if t and datetime.datetime.fromisoformat(t.replace("Z","+00:00")) <= datetime.datetime.now(datetime.timezone.utc) else 1)'; then
   mv problem.json previous-problem.json
   mv exit-code previous-exit-code
  else echo PROBLEM; cat problem.json; exit 0; fi
 else echo FAILED; cat exit-code; tail -c 7000 output.log; exit 0; fi
fi
systemctl reset-failed %s.service 2>/dev/null || true
systemctl start --no-block %s.service
echo RUNNING
`, util.ShellQuote(dir), util.ShellQuote(dir), encode(body), encode(certbotObserver), encode(unit), name, name, util.ShellQuote(retry), name, name)
}

// A cancellation waits for the single active ACME request; it never kills the
// client in the middle of a CA transaction or releases ownership prematurely.
func AwaitCertificateCancellation(ctx context.Context, run RunCommand, id util.UUID) error {
	out, err := run(DetachedControlContext(CancellationContext(ctx)), `set -eu
for unit in /etc/systemd/system/lazgate-certificate-`+id.String()+`-*.service; do
 test -f "$unit" || continue
 name=${unit##*/}
 code=0
 status=$(systemctl show -p LoadState -p ActiveState -p Job "$name") || code=$?
 load=$(printf '%s\n' "$status" | sed -n 's/^LoadState=//p')
 active=$(printf '%s\n' "$status" | sed -n 's/^ActiveState=//p')
 job=$(printf '%s\n' "$status" | sed -n 's/^Job=//p')
 if test "$load" = not-found; then continue; fi
 test "$code" = 0 && test -n "$job" || { echo 'Cannot confirm certificate executor stopped' >&2; exit 1; }
 case "$active" in
 inactive|failed) case "$job" in 0|0\ *) ;; *) echo RUNNING; exit 0;; esac;;
 active|activating|deactivating|reloading) echo RUNNING; exit 0;;
 *) echo 'Unknown certificate executor state' >&2; exit 1;;
 esac
 systemctl disable "$name" >/dev/null
done
echo STOPPED`)

	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "STOPPED" {
		return ErrCertificatePending
	}
	return nil
}
