package hostfirewall

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"laz/internal/common/firewall"
)

// Routed traffic and proxy traffic use different firewall paths. A routed
// permission is not evidence that the component's proxy modes work.
func VerifyExistingProxyTraffic(ctx context.Context, run RunCommand, reqs []firewall.Requirement) error {
	var missingPaths []string
	for _, component := range []string{"hysteria", "masque"} {
		if !slices.ContainsFunc(reqs, func(r firewall.Requirement) bool { return r.Component == component }) {
			continue
		}
		var p nativeProbePlan
		var err error
		if component == "masque" {
			p, err = masqueProbePlan(ctx, run)
		} else {
			p, err = hysteriaProbePlan(ctx, run)
		}
		if err != nil {
			return err
		}
		verified, err := runNativeProbe(ctx, run, p)
		if err != nil {
			return err
		}
		if verified {
			continue
		}
		switch {
		case component == "masque":
			err = verifyMasqueRelaySockets(ctx, run, p)
		case p.Direct:
			err = verifyDirectHysteriaEgress(ctx, run, p)
		default:
			err = observeHysteriaStats(ctx, run, p)
		}
		if missing, ok := err.(*UnobservedTraffic); ok {
			missingPaths = append(missingPaths, missing.Paths)
		} else if err != nil {
			return err
		}
	}
	if len(missingPaths) > 0 {
		return &UnobservedTraffic{Paths: strings.Join(missingPaths, ", ")}
	}
	return nil
}

// An indirect Hysteria outbound (e.g. SOCKS5) cannot be tested with sockets
// opened on the VPS directly. Retain the authenticated client fallback.
func observeHysteriaStats(ctx context.Context, run RunCommand, p nativeProbePlan) error {
	h, _, err := net.SplitHostPort(p.StatsAddress)
	ip, parseErr := netip.ParseAddr(h)
	if err != nil || parseErr != nil || !ip.IsLoopback() {
		return fmt.Errorf("cannot verify Hysteria client traffic without local accounting")
	}
	args, _ := json.Marshal([]string{p.StatsAddress, p.StatsSecret})
	literal, _ := json.Marshal(string(args))
	script := "python3 -I - <<'LAZGATE_PROXY_TRAFFIC'\nimport http.client,json,time\naddr,secret=json.loads(" + string(literal) + ")\n" + `
def read():
    conn=http.client.HTTPConnection(addr,timeout=2)
    try:
        conn.request('GET','/traffic',headers={'Authorization':secret})
        reply=conn.getresponse()
        if reply.status!=200: raise ValueError()
        return {k:(v['rx'],v['tx']) for k,v in json.loads(reply.read(32*1024*1024+1)).items()}
    finally: conn.close()

try:
    before=read()
    deadline=time.monotonic()+12
    while time.monotonic()<deadline:
        time.sleep(.5)
        if any(rx>before.get(k,(0,0))[0] and tx>before.get(k,(0,0))[1] for k,(rx,tx) in read().items()):
            print('VERIFIED')
            break
    else: print('UNVERIFIED Hysteria client traffic')
except Exception:
    raise SystemExit('Cannot read local Hysteria client traffic counters')
LAZGATE_PROXY_TRAFFIC`
	out, err := run(ObservationContext(ctx), script)
	if err != nil {
		return err
	}
	return observationResult(out)
}
