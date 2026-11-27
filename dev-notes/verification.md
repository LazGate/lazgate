# Verification Notes

[English](verification.md) | [Русский](verification.ru.md)

Internal engineering checklist. Not product roadmap or evidence of production
readiness. Keep this directory outside the README/public documentation link graph.
The current version has only been assessed under test conditions and has not
been broadly validated in real-world use.

## Outstanding Verification

- Clean Ubuntu installations for both installer paths and all VPN protocols:
  interruption recovery, rollback, reboot and shared-host firewall/web behavior.
- Certificate issuance/renewal with a public staging CA and shared-host masquerade.
- Test the implemented DDNS and IPv4/IPv6 address-change workflows on real hosts
  with supported DNS providers, including propagation, partial failures, retries,
  rollback and client reconnection. These are existing features, not planned additions.
- Cascades, maintenance, credential changes and related-server edits under partial failures.
- Real-device imports and connectivity across supported platforms and formats.
- HTTP subscription authorization, deleted connections and cross-user isolation.
- PostgreSQL integration in CI rather than only opt-in local execution.
- Long-backlog recovery measurements for every protocol on identical fixtures.
- After artifact signing is implemented, fail-closed publisher verification tests.
- Final binary/image scans, SBOMs, license obligations and third-party notices.
- Current screenshots and a final review of public installation examples.

## Recording Evidence

Record the revision and dirty-tree state, OS/architecture, workload, environment,
commands, outcome and limitations. Distinguish unit/simulated tests from live
provider, device and network checks. A short replay does not establish capacity
for a full retention window. Do not publish credentials or private diagnostics.

Passing this checklist is not a guarantee of production stability.
