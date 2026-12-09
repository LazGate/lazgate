# Server Technical Reference

[English](server.md) | [Русский](server.ru.md)

## Responsibilities

LazGate is the control plane. It provides:

- Admin identity, invitations, sessions, temporary-password reset and session revocation.
- Users, explicit access policies, connection limits, blocking, deletion and client access.
- Per-protocol configuration generation, built-in profiles, subscriptions and protected exports.
- Node/instance/agent registration, mTLS streams and incremental/full credential synchronization.
- SSH provisioning, host-key trust, preflight, durable step execution, retries and rollback.
- VPN settings edits, IP changes, DDNS, maintenance/resume and cascade coordination.
- Traffic ingestion, deduplication, rollups, online snapshots, VPN and agent availability history.
- Overview/server/user queries with independently loaded sections.
- Operation journal, audit, grouped errors, background task and pending queue inspection.
- Persistent per-administrator notifications and SSE event delivery.
- Globalping external reachability checks and summaries.
- Branding, user preferences and localized admin/client applications.

Cloud machine creation, general application binary updates, automatic key/certificate
rotation and active-active clustering are not implemented. See [roadmap](TODO.md).

## Storage

SQLite and PostgreSQL are supported server backends. Main data, authentication and
transport have separate stores. Secrets are encrypted using `LAZ_SECRET_KEY`;
losing the key makes encrypted credentials unusable. Preserve it with consistent backups.

Key environment configuration includes `LAZ_STORAGE`, `LAZ_DATA`, `LAZ_AUTH_DATA`,
`LAZ_TRANSPORT_DATA`, PostgreSQL URLs, `LAZ_PUBLIC_BASE_URL`,
`LAZ_AGENT_GRPC_ADDR`, `LAZ_AGENT_GRPC_TARGET`, TLS certificate/key paths and
`LAZ_TRUSTED_PROXY_CIDRS`. Exact validation/defaults live in
[`internal/server/common/config`](../internal/server/common/config).
The installer supplies a coherent set; changing one address without its related
certificate/public URL can break connectivity.

For full VPN cleanup, set `LAZ_PUBLIC_BASE_URL` to a panel URL reachable from the VPS. Before removing the management account, the VPS signs a probe with its trusted SSH host key and verifies the panel response. A systemd timer retries receipt delivery after an SSH disconnect until the panel acknowledges the result.

## Telemetry

Traffic reports contain per-connection RX/TX for an observation interval.
The interval belongs to the bucket containing `from_ms`; it is not proportionally
split across hours. Aggregates group user, node instance and hour/day/month.
Connection IDs are unioned to retain which connections contributed.

Raw reports and unacknowledged delivery default to 14 days. Hourly/daily buckets
are retained for 30 days after their end once transferred upward; monthly totals
remain. Closed availability intervals default to 30 days, without deleting open
intervals. Timezone is fixed on first installation.

Retention controls are documented in [LazGate settings](settings.md#data-retention).

Queries select an appropriate aggregate level plus unaggregated lower levels
in a single SQL statement, preventing double counting during concurrent rollup.
Late reports update retained aggregate levels transactionally.

Report uniqueness includes the authenticated node instance. While any row of a
report remains, a retry receives a complete ACK without charging traffic again.
Once all deduplication evidence expires, a sufficiently old replay can be counted
again; this bounded-retention risk is accepted.

## Operations and Maintenance

Persisted operations contain steps, progress and concrete error details.
Queues have finite expiration; telemetry and control commands have different
lifetimes. Restart is queued; logs and snapshots use direct transient requests.

Node lifecycle distinguishes active, maintenance, resuming and deleted.
Maintenance accepts state changes in storage without execution. Returning applies
the full desired configuration, allows the VPN to start for checks, and returns
to maintenance on failure without discarding saved changes.

Cascades separate tunnel and routing application. Related servers are reserved
rather than the entire fleet. Shared-host resources need coordination across
protocol agents.

## Web and Diagnostics

Admin and client interfaces are embedded Vue builds. HTTP API handlers are under
their corresponding `web` packages. Subscriptions have separate delivery routes.
Localization uses readable English source strings with context where translation
is ambiguous; other languages are dictionaries rather than alternate source code.

The browser notification stream does not outlive revoked sessions. Access-token
expiry alone does not close an SSE connection while its session remains valid.
The application is intentionally single-instance.

HTTP forwarding headers are trusted only from configured proxies. gRPC has bounded
connection/stream counts and handshake/first-message timeouts, not a deadline on
healthy long-running streams. See [security](security.md).
