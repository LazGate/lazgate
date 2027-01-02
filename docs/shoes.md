# Managed Shoes

[English](shoes.md) | [Русский](shoes.ru.md)

Each installation runs one Hysteria 2 server. Existing HY2 clients use their normal protocol. The management endpoints are local Unix sockets.

## Installation

1. The default installation and update source is [Laz Shoes v0.1.0](https://github.com/LazGate/laz-shoes/releases/tag/v0.1.0) for Linux amd64. The installer checks the SHA-256 digest against the release checksum and the pinned value before verifying `features: hy2-management-v1` in `shoes --version`.
2. Verify GitHub Releases access from the VPS. The separate panel release must include `lazgate-shoes-agent-linux-amd64`, its checksum and the release descriptor. To use your own trusted Shoes HTTPS directory, set `LAZ_SHOES_RELEASE_BASE` and restart the panel. The installer trusts that directory’s own `checksums.txt` for custom builds.
3. Choose Shoes under Servers and verify the SSH fingerprint. Use an automatic IPv4 hostname such as `sh2.192-0-2-1.sslip.io`, a custom domain or DDNS. An IPv6-only installation requires a reachable domain.
4. Verify DNS, UDP access to HY2, TCP 80 for HTTP-01 and the selected website listeners, including any provider firewall. Built-in ACME accepts the current CA terms when requesting a certificate. On shared Caddy hosts the HTTP-01 route preserves the original Host.
5. Review and confirm the installation. The panel waits up to 90 seconds for the agent heartbeat. The operation queue checks service readiness every 15 seconds for up to 15 minutes.

## Operation

The wizard enables Salamander by default. Keep the password field empty when editing to retain its current value. Turn off obfuscation to remove it. Direct browser HTTP/3 requires an unobfuscated endpoint. A local agent authorizes users against its last synchronized database. If the agent is unavailable, new connections fail. Revocation blocks new logins and attempts to disconnect existing sessions. Traffic counters measure user payload, TX from the client and RX toward the client. A process restart creates a new counter identity. The panel warns during the last 72 hours of certificate validity and shows expiry as an error.

Zero selects automatic workers and endpoints in the form. Automatic endpoints follow the worker count. Local QUIC windows override global values one field at a time. The transport permits 4096 bidirectional streams per connection by default. F66 presets are opt-in. TCP and UDP share an embedded client for a Shoes-to-Shoes cascade. Obfuscation is independent on each leg. Internal networks and blocked countries precede user ACLs, cascade rules and the final action. Country policies require access to the GeoIP release and checksum on GitHub. Immutable snapshots live in `/etc/shoes/geoip-<sha256>.dat`.

- When IPv6 is available, the automatic website and HTTP-01 share port 80. HTTPS uses port 443. Dual-stack operation requires the Linux default `net.ipv6.bindv6only=0`. With shared Caddy, HTTP-01 requests reach Shoes through a loopback listener.

## Host settings and rollback

Read Linux settings on demand. The initial system mode leaves the host alone. Review the interface, driver, supported options and proposed values before confirming. The change affects all services on the host. Vixen measurements used S12. Choosing a profile persists all its writable settings, including those already matching the live values. Editing a selected profile retains its other fields and requires renewed confirmation. Start in system mode to change individual fields. Drivers can reject settings requiring a link restart. Check the actual values and any rolled-back groups. A fresh SSH connection and a live agent response are required to confirm. A systemd timer starts recovery after 120 seconds without confirmation. Persistent settings use `/var/lib/lazgate/network`, `/etc/sysctl.d/90-lazgate-network.conf` and `lazgate-network.service`. Reopen sockets to use raised limits. Removing persistence leaves the running kernel settings until reboot.

Check `systemctl status shoes lazgate-shoes-agent` and, as root, `curl --unix-socket /run/shoes/management.sock http://localhost/health`. The authentication socket is `/run/lazgate-shoes-agent/auth.sock`. Both sockets use group shoes and mode 0660. Treat the YAML, private keys and stats as sensitive. Changed YAML requires a service restart. Settings saved in maintenance apply on resume. The node menu offers a fork update with an automatic rollback attempt after a failed restart or local health check. To revert later, point the release source to a previous compatible build and update again. Check the operation journal and reconnect a client after recovery. Removal preserves `/var/lib/shoes/acme` and its owner for reinstallation. The host retains its cleanup receipt until acknowledged by the panel.

Database migration 00007 adds certificate observations. The new agent has its own installation and cleanup procedure. Existing VPN installations have no Shoes-specific host resources to migrate.

Manual HTTP on TCP 80 shares its address with HTTP-01. The CA must be able to reach it. Choose a different port for a loopback website or HTTPS. On shared Caddy hosts the installer excludes both occupied and planned TCP ports when choosing the local HTTP-01 address.

## Server DNS

An empty list keeps the built-in system resolver with a 60-second cache even when outgoing IPv6 is disabled. For explicit `system`, set `native_cache_secs` in seconds. Zero or omission disables caching. IP strategy and attempt count apply to network resolvers, which use `ipv4_only` when outgoing IPv6 is disabled. SNI applies to TLS and HTTPS. Only HTTPS accepts a URL path. Query strings and fragments are unsupported. Bootstrap a resolver hostname through the system resolver or a resolver specified by IP.
