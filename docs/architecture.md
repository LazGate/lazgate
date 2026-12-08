# Architecture

[English](architecture.md) | [Русский](architecture.ru.md)

## Components

LazGate is a single Go control-plane process with embedded Vue applications.
Administrators use the admin interface; end users use personal client pages and
subscription endpoints. HTTP handlers are separated from application services.
The browser is not involved in executing queued operations.

Each VPN installation has a protocol-specific agent. Agents open authenticated
gRPC streams to LazGate, synchronize credentials, execute durable commands and
report telemetry. The VPN process and its agent remain separate services.

![LazGate component diagram](diagrams/components.en.svg)

Agents initiate the mTLS gRPC connections shown above. Commands and reports travel
in both directions over those connections. Installation and operations requiring
host access also use SSH, separately from the agent connection.
For managed self-updates on a native installation, LazGate sends the plan to
the separate privileged `lazgate-updater` service over a local Unix socket.

## User Traffic

![Direct and cascaded VPN traffic](diagrams/traffic.en.svg)

User traffic does not pass through LazGate. VPN nodes can share a host with
LazGate when listener ports, certificates and managed web routes are coordinated.

A cascade sends selected traffic through an exit server while other traffic leaves
directly from the entry server. Supported pairs are Hysteria2 → Hysteria2,
AmneziaWG → AmneziaWG and MASQUE → AmneziaWG. See [cascades](cascades.md).

## Code Boundaries

| Directory | Responsibility |
| --- | --- |
| `internal/server/admin` | Admin HTTP/UI and application services |
| `internal/server/client` | Personal page HTTP/UI and services |
| `internal/server/subscriptions` | Subscription and configuration delivery |
| `internal/server/agent` | Provisioning, commands, protocol adapters and operations |
| `internal/server/storage` | Server persistence and migrations |
| `internal/server/common` | Server models, configuration and shared web infrastructure |
| `internal/agent/common` | Shared agent runtime, delivery and synchronization |
| `internal/agent/{hysteria,amnezia,masque}` | Protocol-specific native operations and adapters |
| `internal/agent/store` | Local SQLite state |
| `internal/common` | Shared contracts and focused utilities, not server workflows |
| `internal/installer` | Web installer and shared native installation engine |
| `cmd` | Server, installer, protocol agents and cascade utility entrypoints |

## Identity and Persistence

A node is the logical VPN server. A node instance identifies an installation;
an agent installation identifies its authenticated agent. Agent-generated report
and transport identifiers are scoped to the sending instance.

Internal identifiers are strict UUIDs: 16-byte SQLite BLOBs, native PostgreSQL
UUIDs, and validated protobuf UUID messages. Tokens and hashes have separate
types and are not interchangeable with UUIDs.

The server separates main, authentication and transport stores. Agents use SQLite,
with separate runtime/telemetry and transport stores. Recovery rebuilds delivery
from retained interval reports; the design does not require a cross-database transaction.

## Consistency

Commands and telemetry use persistent delivery with acknowledgement and retries.
A successful network write is not proof that an operation was applied.
Credential synchronization returns the actual cursor reached; an insufficient
cursor leaves a connection pending rather than treating it as a failed update.

Operation state and steps are persisted. Reopening a page shows the same progress
and result. Browser SSE is notification delivery, not the authoritative operation store.

## Deployment Boundaries

The supported architecture is one LazGate instance, not an active-active cluster.
Agents continue with local credentials during a control-plane outage.
A missing heartbeat means lost visibility, not proof that the VPN stopped.
See [agents](agents.md), [server](server.md) and [security](security.md).
