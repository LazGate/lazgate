# Security Boundaries and Limitations

[English](security.md) | [Русский](security.ru.md)

LazGate performs privileged configuration on administrator-selected servers.
Administrators are trusted to choose SSH destinations, DDNS credentials and
masquerade sources. Do not grant administration to untrusted users.

## Implemented Boundaries

- SSH host keys are confirmed on first use and on change before password delivery.
- Session revocation covers open connections; temporary-password reset requires a new password.
- Forwarded HTTP IP/HTTPS headers are accepted only from configured trusted peers.
- Agent gRPC uses mTLS, bounded streams/connections and handshake/first-message timeouts.
- Sensitive configuration is encrypted in server storage; local secret files have restricted permissions.
- Diagnostic paths sanitize known secret fields and bound external command output.
- Release scripts are bound to their release; CI actions/images are pinned and downloads use checksums.
- The first-owner invitation uses a protected file or controlling terminal, not ordinary server stdout.

## Accepted Constraints

First-use SSH confirmation is trust-on-first-use. Without an independent fingerprint
comparison, the administrator can still approve the wrong host.

Private-network destinations are allowed for administration. No universal outbound
allowlist is imposed because it would break legitimate private installations.

Sanitization cannot recognize every secret in arbitrary third-party output,
unknown encodings or old logs. Review diagnostic archives before sharing.
Terminal recording can capture displayed invitations and temporary passwords.

The server is single-instance. A live SSE session remains valid while its session
is valid even if the short-lived access token expires.

Deduplication is retention-bounded. Replaying reports after all corresponding
evidence expires can count traffic again.

## Missing or Separate Work

Artifact publisher signatures, agent mTLS certificate lifecycle, verified automated
backup/restore and encryption-key rotation remain unfinished. Dependency pins and
checksums are not substitutes for signatures. Operating-system packages and hosted
build runners can change despite pinned base images.

A local Docker pass is not evidence of clean real-host installation, every client
device, every firewall/kernel combination, or public certificate renewal.
Final binaries/images and third-party license obligations require release checks.
See the [roadmap](TODO.md).

## Safe Deployment

Keep the HTTP backend private behind the intended proxy. Trust only exact proxy
ranges, and make the proxy overwrite incoming forwarding headers. Do not use the
privileged development containers as a public deployment. Back up encryption keys
with consistent stores and restrict who can read them.
