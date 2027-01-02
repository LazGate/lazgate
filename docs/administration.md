# Administration Guide

[English](administration.md) | [Русский](administration.ru.md)

## Navigation and Preferences

The top navigation opens Overview, Users, Servers, Cascades and Administration.
Commands are available in the actions menu. Refresh reloads the current page's data. Language and
theme preferences are stored for the current account. System mode follows the
browser/operating system preference.

Overview can refresh at a chosen interval. Other management views use explicit
refresh using the refresh button. Operation progress and notifications arrive automatically.

## Overview

Use the period selector to inspect traffic, traffic by server, server state,
downtime, top users and active connections. These views load independently.
User traffic and cascade transit are distinct; system users are excluded from
user rankings and active-connection displays.

A lost agent connection and a stopped VPN are different states. Downtime timelines
show monitored history, not a guaranteed view of all Internet paths.

## Users and Connections

![User list](images/en/users.png)

1. Create a user with a name and login.
2. Assign access policies explicitly.
3. Choose an allowed server and a connection name within the combined policy limits.
4. Choose the personal page in the user's actions menu and share its link or QR code with the user.

The user can access every server allowed by at least one assigned active policy.
The largest connection limit applies; limits are not added together. If any policy
allows unlimited connections, there is no overall limit. Inactive policies are
ignored. A server is unavailable to the user unless a policy permits it.
The user page shows assigned policies, access state, online state/last activity
and traffic. Connection management is a separate page with Current/Deleted views.
Blocked access and offline status are not the same thing.

Deletion does not remove already-accounted historical traffic. Keep private
configuration downloads and personal-page links confidential.

![User state and traffic](images/en/user.png)

![Access policies](images/en/policies.png)

## Servers and Cascades

The server summary stays visible above traffic, users, active connections and
downtime tabs. Today-based views use the start of the current statistics day.
TX is traffic sent by the server; RX is traffic received by the server.

Use the actions menu for editing, diagnostics, restart, maintenance and supported
removal actions. Logs and runtime snapshots are fetched on demand rather than
stored as command results. Operations such as restart remain in the queue/journal.

See [adding servers](add-server.md) and [cascades](cascades.md) for full workflows.

## Administration

The root page shows version, timezone, uptime, storage and HTTPS information.

| View | Purpose |
| --- | --- |
| Errors | Group repeated problems; inspect cause, automatic resolution and manual closure |
| Background tasks | Last result, current state, duration and next scheduled run |
| Execution queue | Unfinished work, waiting/retry reasons and operation links |
| Operations | Persistent steps, progress, errors and outcomes |
| Audit | Administrative actions and their initiators |

Closing a problem acknowledges it; it does not repair the underlying service.
Completed operations and closed problems are retained for their retention period.
The execution queue is not another copy of the complete operation journal.

![Administration page](images/en/administration.png)

### Operation recovery and cleanup

Open an operation and select an attempt to see its **Configuration**. Installation attempts show the requested settings and the values confirmed by completed steps. For a settings change, **Parameters** shows the old and requested values side by side. Expand **Other parameters** for unchanged values. Each confirmed result identifies the attempt that produced it.

Configuration history is available to administrators with read access for 180 days after the operation finishes, including after server removal. Continuing the operation starts a new attempt and the retention period runs from its new completion time. Earlier attempts recorded before this feature have no configuration snapshot.

![Requested UDP port change and its confirmed result in the operation log](images/en/operation-configuration.png)

Open the operation log and read the last failed step and the reason it stopped.
If **Continue** is available, fix the cause and resume the same operation.
Confirmed steps stay complete. If the log offers an editor or a DNS recovery
plan, review and save those changes before continuing. A newer operation or
requested cleanup may make the old operation ineligible for continuation.
An unreachable VPS can still be running a previous step. Wait for the
operation to confirm that it has stopped before launching a replacement.

From a server card, **Remove VPN and server** revokes its connections and
unregisters the server after confirmed cleanup. It removes its cascade membership
and revokes the exit credential only for the last participant. Move or disconnect
dependent cascades before removing an exit. A saved successful cleanup receipt
for the same installation allows removal without another SSH session.
Operation history is retained.

In the operation log, use **Clean VPS** when you want to remove the resources of a stopped VPN
installation. The action is available on eligible failed, expired or cancelled
installations, including before server registration. Cleanup is a separate operation. It uses saved SSH access and removes
resources that belong to the selected installation. Operation history and any
server registration stay in LazGate. Once cleanup is requested, the original
installation cannot be continued. See [cascade recovery](cascades.md#change-and-recover)
for shared tunnels.

For an older registered server, use **Prepare legacy cleanup** if it is
offered in the server menu. LazGate checks evidence of the original
installation before enabling cleanup and preserves unrecognized resources.

### Managed updates

1. Open **Administration → Updates**. The summary shows the last panel release check. Inspecting hosts and starting updates require both settings and server write permissions.
2. Select target releases in the table. The panel selection limits the server
   choices. Rows on the same physical VPS share one target release. To update only the VPS hosts, select **Do not update** in the panel version selector. The server rows then offer releases compatible with the installed panel.
3. Choose **Update now** for a row or **Update all** above the table. Review
   the components and affected services, then select **Start update**. VPN
   service may be interrupted.
4. Follow each target in the operation log. For a batch, LazGate confirms
   the panel update first. The queue then continues with the selected VPS
   releases, even after the browser tab closes.

![Choosing VPS updates while keeping the installed panel version](images/en/updates.png)

The update review offers **Enable UFW if it is disabled** for the selected VPS. This option starts unchecked. Before updating components, LazGate checks existing services, applies the reviewed permissions and opens a fresh SSH connection. The panel requests a fresh reply from each installed agent on its authenticated gRPC stream. The VPS also tests a new gRPC connection with the agent’s client certificate and service account. If confirmation does not arrive within 120 seconds, the VPS restores its previous firewall configuration. The regular update follows confirmation or rollback. A standalone panel updating itself cannot enable UFW without an external SSH connection.

If the observer sees no bidirectional exchange, the journal reports “Traffic not yet confirmed” (`unobserved`). This warning does not interrupt installation, reinstallation or updates, or trigger a UFW rollback. Command failures and failed active checks still block confirmation.

The verifier can initiate traffic. The installed MASQUE client exercises CONNECT-IP, CONNECT-TCP and CONNECT-UDP separately for each enabled address family. When a public QUIC port changes, the panel also waits for a response from that port. For Hysteria2, the panel uses the obfuscation mode and password from the configuration applied on the VPS.

An idle VPN can be checked using a dedicated authorized client. Use a root-owned `/etc/lazgate-probes` directory with mode `0700` and root-owned files with mode `0600`.

- For MASQUE Basic authentication, put `server_name`, `username` and `password` in `masque.json`. For certificate authentication, specify `server_name` and put the standard enrollment in `masque-enrollment.json`. Basic authentication can use a private CA in `masque-ca.pem`.
- For Hysteria, use a standard client configuration in `hysteria.json`. Set `server` to the local listener address and port, using the corresponding loopback for a wildcard listener. Set the certificate name in `tls.sni`. Direct outbounds also support active TCP/UDP exchanges using the service process’s networking context.
- To use a client in a local Linux network namespace, put an array of routes in `routes.json`. For example, `{"input":"awg0","output":"eth0","source":"10.55.0.0/24","namespace":"vpn-check","address":"10.55.0.2","target":"192.0.2.2"}` identifies the client source and ICMP responder. Substitute the addresses of your client and responder. A local AmneziaWG peer can also be discovered by matching both public keys.
- Probes use public IPv4/IPv6 targets by default. To use your own responder, set e.g. `"targets":{"udp/4":[{"address":"192.0.2.2","port":28444,"mode":"echo"}]}` in `masque.json`. Keys contain `tcp`, `udp` or `ip` and family `4` or `6`. Provide multiple targets when checking split routes.

Without a suitable verification client, the route check observes actual forwarded packets. For MASQUE proxies the fallback observes bidirectional payload traffic on the service’s outbound sockets separately for each transport. An idle path without a usable probe remains unverified.

For a native installation, set the mirror using `LAZ_AGENT_DOWNLOAD_BASE` in the root-owned `/opt/lazgate/.env`. Restart both `lazgate.service` and `lazgate-updater.service` after changing the address.

When the address ends in `/download/v0.1.19` or another release tag, the running panel selects its own version from the same source for new agent and cascade utility installations. For example, after upgrading to v0.1.20 it uses `/download/v0.1.20` even if the original tag remains in `.env`. Flat artifact directories and `/latest/download` are unchanged.

The panel checks the release catalog on startup and every 24 hours. The page
shows the last successful check. **Check now** runs the same check on demand, including notifications. When it finishes, the page reloads the table and keeps compatible selections. If a release descriptor is invalid, releases with valid descriptors remain available. A notification opens the table when a
compatible panel update becomes available.

If SSH disconnects during the check before launch, select **Continue** to check the VPS against the approved plan again. If its inventory has changed, prepare a new plan. After a VPS reboot, check
the operation log and select **Continue** if the saved update supports it.
Managed updates do not offer release rollback. If the LazGate interface is
unavailable, inspect `/var/lib/lazgate/updates/<UUID>/state.json` and run
`journalctl -u lazgate-release-<UUID>.service` on the affected host.
An installation predating the privileged updater needs an initial upgrade
with root access and verified release artifacts. If inspection reports an
unsupported source version or an unknown component, resolve the reported
condition before preparing another plan.

## Settings

See [LazGate settings](settings.md) for all fields and defaults.

Service settings include [branding](settings.md#general),
[statistics retention](settings.md#data-retention), [communication intervals](settings.md#server-communication)
and [availability monitoring](settings.md#availability-monitoring). Some values are intentionally fixed
or installation-only, including the statistics timezone.

In the [Dynamic DNS tab](settings.md#dynamic-dns), add a provider, enter an access token, select a domain
and choose a subdomain for your servers. You can add several providers and choose
which one is suggested by default when installing a VPN server. Supported integrations
include dynv6, deSEC/dedyn.io, Cloudflare and Timeweb Cloud; Cloudflare and Timeweb
use a domain you already manage. Protect API credentials and grant only required scope.

[Availability monitoring](settings.md#availability-monitoring) uses Globalping with up to five countries and checks no
more frequently than every 30 minutes. A manual check is available. The summary
opens details with recent state changes; missing probes or provider errors are not
the same as a confirmed unreachable service.

## Administrators and Notifications

Invitations and administrators remain dedicated pages. Password reset produces a
temporary password and requires replacement at next login. Reset revokes sessions,
including open connections.

The bell shows persistent notifications and unread counts. Read All marks the
current account's notifications read. Notification history and the operation
journal serve different purposes.

## FAQ

**Can I safely close an operation page?** Yes. Reopen the operation in the journal
to see the same persisted result, including rollback details.

**Why is a connection pending?** Synchronization has not yet confirmed its desired
state. This status alone does not indicate an error or require creating the
connection again. The server page shows connectivity, and the operation journal
provides operation error details.

**Does maintenance erase settings?** No. Saved changes become the configuration
used when returning to service. An unavailable node cannot be stopped until it
receives the maintenance state.

**Why are controls blocked?** An operation is already running on the server that
cannot run alongside the selected action. Its progress and result are available
in the operation journal. Once it finishes, you can perform the next action.
