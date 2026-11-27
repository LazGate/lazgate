# Agent Technical Reference

[English](agents.md) | [Русский](agents.ru.md)

## Common Runtime

Hysteria, AmneziaWG and MASQUE have separate release artifacts and protocol-specific
service/configuration/state paths. Their shared runtime implements:

- Outbound authenticated gRPC connections, reconnection and bounded retry.
- Persistent inbox/outbox delivery, ACKs, leases and recovery.
- Full and incremental credential synchronization with actual applied cursors.
- Local credential persistence so control-plane downtime does not revoke working users.
- Interval traffic and VPN-state collection, retained delivery and cleanup.
- Heartbeats and locally stored `agent_settings`.
- Serialized operation processing, status reporting, configuration application and rollback.
- Maintenance handling based on an explicit server state, not network disconnection.
- Sanitized diagnostics and bounded outputs.

Agent settings arrive during installation and are saved locally. Later changes
are delivered as commands, persisted and applied. The agent does not need to
download settings on every heartbeat. Default heartbeat is 20 seconds; the server
declares lost contact after 60 seconds. Traffic observation defaults to 30 seconds.

These values are configured under [server communication](settings.md#server-communication).
See [data retention](settings.md#data-retention) for delivery and history periods.

Agents use SQLite only. PostgreSQL is a server-side option.

## Protocol Adapters

| Capability | Hysteria | AmneziaWG | MASQUE |
| --- | --- | --- | --- |
| Native integration | Local auth/stats APIs and config/service control | Peer/interface tools and service/network control | Local auth/stats/readiness APIs and service control |
| Credentials | Connection password/verifier | Peer keys, preshared key and addresses | Basic verifier or client certificate identity |
| Runtime accounting | Connection traffic counters | Peer counters | Connection traffic counters and runtime instance |
| Client removal | Revoke/kick | Remove peer | Revoke/kickAuth |
| Configuration | YAML, validation, listeners and masquerade | Interface/protocol/network settings | TOML, listeners, methods and limits |
| Cascade role | Hysteria ingress/exit | Amnezia ingress/exit | Amnezia-based ingress |

Low-level operations live in each protocol's native adapter; orchestration,
delivery and persistence belong in common code rather than duplicated loops.

## Managed Protocol Features

### Hysteria2

- Managed UDP listener, public hostname and TLS certificate integration.
- Salamander/Gecko obfuscation, secret and Gecko packet-size bounds.
- Masquerade disabled, proxy, files or string response; response headers/status,
  host rewriting and automatic/manual HTTP/HTTPS listeners.
- QUIC stream/connection receive windows, idle timeout, incoming-stream limit,
  path-MTU discovery and stateless-reset controls.
- BBR/Reno selection and BBR profile; Brutal client bandwidth limits, ignoring
  client bandwidth, loss-compensation control and built-in speed test.
- UDP enablement/session timeout; resolver type/address/timeout/TLS options.
- Domain sniffing, request-domain replacement and TCP/UDP port selection.
- Local/service-address protection, country address blocking, additional ACLs
  and supported outbound definitions.
- Managed Hysteria-to-Hysteria cascade tunnel and routing configuration.

### AmneziaWG

- Server listener, keys, interface address/subnet and allocated client addresses.
- Client DNS, MTU, keepalive interval and route AllowedIPs.
- J junk-packet settings; S padding sizes; H packet-header values/ranges;
  I packet signatures and header-protection key.
- Content padding, random trailers, cookie handling and supported rekey/reject
  timing controls exposed by the current protocol model.
- Peer creation/removal and persisted native configuration, with runtime counter
  and handshake inspection.
- Local/service-address and country destination protection through managed
  firewall/IP sets; optional outbound IPv6 network configuration.
- Shared-host outgoing Amnezia tunnel and cascade route application.

### MASQUE

- Server-wide Basic or client-certificate authentication and managed client CA.
- Multiple HTTP/3 (UDP) and HTTP/2 (TCP) listeners. These transports are independent
  of whether CONNECT, CONNECT-UDP and CONNECT-IP are enabled.
- TCP/UDP connection timeouts; CONNECT-IP IPv4/IPv6 pools, MTU and offload.
- Idle timeout, global/per-IP connection counts, pending authentication and
  tunnels-per-connection limits.
- QUIC congestion algorithm, initial congestion window, stream/data windows,
  datagram queues, socket buffers, GSO/GRO, PMTU and retry policy/token lifetime.
- HTTP/2 stream/connection windows, concurrent streams, header size, send buffers,
  frame budget and datagram size.
- Local/service-address protection and outbound IPv6; direct egress and the
  supported Amnezia-based cascade path. No ECH configuration or general-purpose
  selectable outbound routing UI.
- Candidate validation, service readiness checks, certificate hooks and protected
  client profile exports. Stream-dump diagnostics are not offered for MASQUE.

The GUI hides dependent controls when their feature is disabled. Exact accepted
ranges and defaults are defined in the protocol configuration packages, not in
independent documentation copies. Changing client-facing protocol values can
require refreshing already installed client profiles.

## Outage and Restart Behavior

Agents keep observing while LazGate is unreachable and store reports up to the
configured retention, default 14 days. Runtime reports can rebuild the transport
outbox after interruption. Delivery is at-least-once; the server deduplicates it.

Counter epochs use service invocation identity where available and detect counters
decreasing. A VPN can restart independently of the host. Samples cannot reconstruct
traffic never observed before a crash; exact recovery of unseen bytes is not promised.

A disconnected agent does not stop its VPN. An explicit maintenance state does.
On return to service it synchronizes credentials and applies current full settings
through the recovery operation.

## Installation and Local Resources

Artifacts include `lazgate-hysteria-agent`, `lazgate-amnezia-agent`,
`lazgate-masque-agent` and the separate `lazgate-cascade-utils`.
Protocol-specific naming prevents service/user/path collisions.

Agents need privileges only for their managed VPN/service/network operations.
The development lab uses deliberately broader permissions and must not be exposed.

The cascade utility runs bounded commands and scheduled updates rather than
remaining resident. It is not another telemetry heartbeat source.

## Limits

Certificate renewal/rotation for agent mTLS still needs a complete lifecycle.
Ordinary HTTPS VPN certificate management is separate. A retained stream does not
periodically reauthenticate the certificate expiration date; reconnect performs TLS
validation. Do not confuse those behaviors with missing VPN certificate renewal.

See [security](security.md), [cascades](cascades.md) and [development](development.md).
