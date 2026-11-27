# Public Roadmap

[English](TODO.md) | [Русский](TODO.ru.md)

Planned product capabilities, not a list of supported features.
Current behavior is described in the [guides](README.md);
accepted limitations are in [security](security.md).

## Product

- Configuration-profile management with validation, preview and lifecycle controls.
- Cascade GeoIP update status in the GUI.
- VPN uninstall flows preserving shared host resources.
- Application and agent binary upgrades with health checks and rollback.
- Consistent backup/restore and encrypted backup export.
- Encryption-key rotation and agent mTLS certificate renewal/rotation.
- VPN relocation to another host, including safe cutover and clone protection.
- Administrative reconciliation of saved state and actual VPN resources.
- Configurable log levels, end-to-end request IDs and metrics endpoint.
- Artifact signatures and publisher verification before downloaded code executes.

## Reliability and Performance

- Broader preflight diagnostics for disk capacity, DNS and release downloads.
- Bounded incremental SQLite space reclamation on the server and agents.
- Further batch aggregation improvements when supported by profiling.
- A supported-upgrade/migration policy for installed releases.
