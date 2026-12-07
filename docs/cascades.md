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

![Cascade routing setup](images/en/cascade-editor.png)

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

## FAQ

**Does an exit failure silently send selected traffic directly?** Automatic
fallback to a direct connection on exit failure is not an advertised cascade capability.

**Can I use one host for multiple exits?** The shared Amnezia-based tunnel currently
requires the same exit for participating protocols on that host.

**What does a successful check prove?** It validates specific readiness/connectivity
conditions, not every possible destination or every client application.
