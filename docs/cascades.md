# Cascades

[English](cascades.md) | [Русский](cascades.ru.md)

A cascade sends selected traffic from ingress A through exit B. Both appear
under Servers. Under Cascades, you can connect them, configure routing rules
and view the progress of changes.

## Supported Paths

| Path | Rule sources |
| --- | --- |
| Hysteria2 to Hysteria2 | Hysteria routing rules, including domain patterns |
| AmneziaWG to AmneziaWG | IP/CIDR and country-derived IP sets |
| MASQUE to AmneziaWG | IP/CIDR and country-derived IP sets |

Amnezia/MASQUE cascades do not infer domains from encrypted traffic and do not
configure DNS-based domain rules. A country database classifies addresses; it is
not a definitive list of services belonging to a country.

## Create

Open Cascades, create an entry, select the ingress and exit servers and define
which destinations use the exit. Review the configuration, run checks, then apply.
Follow the operation's tunnel and routing step groups.

LazGate creates system credentials for the tunnel. System users have no personal
client page and are omitted from ordinary user rankings/online lists.
User traffic is counted on ingress; transit traffic is shown separately.

If Amnezia and MASQUE share a host, their Amnezia-based cascades must use the same
exit and shared outgoing tunnel. Installing the second VPN does not automatically
enroll it in the cascade.

![Cascade routing rules for IP ranges and domain names](images/en/cascade-editor.png)

## Change and Recover

Credential reissue updates the outgoing tunnel. A cascade edit can update routing
and tunnel settings. Changes to ingress/exit VPN settings update the affected
parts of related cascades when required, with grouped progress and coordinated rollback.

Applying changes requires communication with the participating servers.
An administrator can place a temporarily unavailable server in maintenance.
Its settings changes are saved and applied when it returns to service.
A new outgoing tunnel cannot be created without access to the required servers.

If UFW restricts outbound traffic, the participating hosts must be able to
reach the control plane, DNS resolvers and the cascade exit. Installation or
renewal may also need access to the artifact source and ACME service. Use
preflight diagnostics to identify the blocked flow. LazGate does not open
unrelated outbound traffic for proxied destinations.

For a MASQUE cascade, preflight checks that the installed MASQUE server
supports the transport socket mark before changing routing. The source of
the current installer version is the [MASQUE release loader](../internal/common/protocol/cascade/masque_release.sh).

For a stopped cascade operation, use the actions in the operation log.
Shared outgoing tunnels stay in place while another participant still uses them.
See [operation recovery and cleanup](administration.md#operation-recovery-and-cleanup)
before replacing a failed operation or cleaning up a participating server.

## Host Implementation

`lazgate-cascade-utils` is a separate executable, not a permanently running agent.
It reads protocol-owned JSON inputs through links under `/etc/lazgate-cascade`,
collects a candidate and applies it. A candidate replaces the committed
`conf.json` only after successful application. Restart reapplies the committed
configuration rather than collecting new input unexpectedly.

Country datasets are stored separately from executable scripts/configuration.
The utility schedules updates for Saturday 02:00 UTC and retries failures with
backoff starting at one hour and capped at 24 hours. Hysteria's own dataset
updates are independent. Displaying cascade GeoIP update state in the GUI remains
on the roadmap.

### MTU, MSS, and PMTUD

The shared `lz-awg-out` interface uses the smaller of the exit node's
configured Amnezia MTU and the usable size on the current outer path.
LazGate resolves the live peer's marked UDP route and uses the interface
MTU and the kernel's route MTU hint, if present. With no hint, it caps
the link estimate at 1500 bytes. The estimate can miss a narrower
intermediate link. LazGate deducts the outer IP/UDP headers, the 32-byte
AWG data overhead, `S4`, and the configured maximum
`ContentPaddingAddition`. The chosen value must support the enabled
inner address family. Both the requested and effective values are
saved. Entrypoint MTUs stay at their configured values.
[AmneziaWG data packet implementation](https://github.com/amnezia-vpn/amneziawg-linux-kernel-module/blob/63ed35d/src/send.c)

Tunnel setup, settings changes, routing startup, and
`sudo lazgate-cascade-utils reapply` use the current route. Restarting
`awg-quick@lz-awg-out` also restarts routing and active entrypoint
services. Use reapply
after an out-of-band WAN or endpoint change. `verify-transport` checks
the live MTU, current route sizing, and installed rules.

In both address families, POSTROUTING clamps TCP SYN and SYN-ACK after
the cascade route is selected, including TCP originated by MASQUE.
The return-path rules cap the advertised MSS by the tunnel MTU minus
the IP/TCP headers, with additional route clamping for forwarded
clients. The explicit cap covers Linux's unmarked reverse lookup.
Existing smaller MSS values are kept. Direct traffic and marked
transport sockets are outside the clamp.
[Linux TCPMSS implementation](https://github.com/torvalds/linux/blob/v6.8/net/netfilter/xt_TCPMSS.c)

PMTUD depends on IPv4 fragmentation-needed and IPv6 packet-too-big
messages reaching the appropriate socket or forwarded client. The
cascade uses the existing UFW hooks, including for errors after NAT.
`verify-transport` follows the live IPv4 and IPv6 filter chains for
related errors. It reports the rule or default policy and fails if the
inspected path cannot accept the message. An explicit ICMP rule with
unresolved conditions is reported as a possible obstruction. Packet
delivery across intermediate hops requires a separate traffic check.
UDP and QUIC retain their own packet and datagram limits.

## FAQ

**Does an exit failure silently send selected traffic directly?** Automatic
fallback to a direct connection on exit failure is not an advertised cascade capability.

**Can I use one host for multiple exits?** The shared Amnezia-based tunnel currently
requires the same exit for participating protocols on that host.

**What does a successful check prove?** It validates specific readiness/connectivity
conditions, not every possible destination or every client application.
