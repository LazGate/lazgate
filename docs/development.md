# Developer Guide

[English](development.md) | [Русский](development.ru.md)

## Prerequisites

For the Docker lab on Ubuntu: Docker Engine, Compose v2.24.4 or newer, Bash and Git.
On macOS: Docker Desktop, Compose v2.24.4 or newer, Bash and Git.
The node containers use systemd, privileged networking and cgroup mounts; they
are a disposable test environment, not a security boundary.

For source development, use the Go version in `go.mod`, Node 24, npm, Python 3,
protoc and the Go protobuf plugins used by CI. Python 3 and curl are needed for
the host-side load runner. Use `sudo apt install python3 curl` on Ubuntu or
`brew install python` on macOS when needed.

## One-Command Lab

From the repository root:

```bash
bash deploy/dev/dev.sh doctor
bash deploy/dev/dev.sh demo
bash deploy/dev/dev.sh credentials
```

Open http://admin.localhost:18088/admin and register the first owner using the displayed
invitation. Secrets are generated per lab; there is no fixed administrator password.
The explicit credentials command prints private local data: do not paste its output
into issues.

The default topology contains LazGate, Hysteria, AmneziaWG, MASQUE and an internal
artifact server. VPN processes run for real; dashboard seed records are clearly
separate synthetic entities and are not usable VPN accounts.

| Endpoint | Default host port |
| --- | --- |
| Admin HTTP | 18088, loopback |
| Hysteria UDP | 18443 |
| Amnezia UDP | 18520 |
| MASQUE TCP and UDP | 18643 |
| SSH Hysteria / Amnezia / MASQUE | 2222 / 2223 / 2224 |
| Empty target A / B SSH | 2225 / 2226 |

Use service names and port 22 for SSH from the GUI container, not host loopback
ports. The public client address and the SSH address serve different purposes.

```bash
bash deploy/dev/dev.sh seed --watch
bash deploy/dev/dev.sh seed --clear
bash deploy/dev/dev.sh targets
bash deploy/dev/dev.sh status
bash deploy/dev/dev.sh logs server
bash deploy/dev/dev.sh stop
bash deploy/dev/dev.sh reset --yes
```

Watch keeps synthetic online snapshots fresh; stop it with Ctrl-C. Clear removes
only seed-owned fixtures and refuses unsafe removal with externally linked data.
Stop preserves volumes; reset deletes only the selected project.

Choose a project with `--project NAME`. Ports are shared host resources, so a second
project also needs different `LAZ_DEV_*_PORT` values from
[`compose.yml`](../deploy/dev/compose.yml). Do not reset another project to free ports.
The revised bootstrap expects its current fixture marker; obsolete labs should
be explicitly reset rather than silently migrated.

## Installation Experiments

The targets profile provides two empty SSH hosts. It does not provide public DNS
or a public certificate authority. Native Amnezia installation can require kernel
capabilities unavailable in Docker Desktop; the preconfigured lab uses the
explicit userspace Amnezia variant. Test production kernel installation on Ubuntu.

The dedicated [MASQUE ACME fixture](../deploy/dev/masque/compose.yml) runs Pebble
and an SSH target for `TestInstallDocker` in the MASQUE installer package.
It tests a real installer against a test CA, not public certificate issuance.
Read the fixture and test environment variables before running it; its fixed ports
must be free.

After building the lab, run a real Amnezia userspace tunnel check, or the MASQUE
SSH installation/edit/rollback check with a test CA:

```bash
bash deploy/dev/dev.sh test-awg
bash deploy/dev/dev.sh test-masque
```

The MASQUE check requires the repository's Go toolchain and free port 2299.
It refuses to take over an already existing fixture and removes its own fixture
after completion. Neither check replaces real-device or public-CA verification.

## Load Tests

The load runner builds its own binaries and creates unique isolated volumes and a
network. It never copies an existing development database or requires old files in
`/tmp`. By default it removes its own resources after saving results.

```bash
bash deploy/dev/dev.sh bench smoke
bash deploy/dev/dev.sh bench steady --seconds 600 --warmup 120 --active 300
bash deploy/dev/dev.sh bench steady --history --seconds 600 --warmup 120 --requests
bash deploy/dev/dev.sh bench offline --observations 12
bash deploy/dev/dev.sh bench offline --observations 40320 --kind all
```

Smoke/steady use 100 users and up to 300 active connections across three synthetic
protocol clients. History represents 60 days, 10-30 minute sessions, 30-second
reports, 14-day raw retention and retained aggregates. Allow several GiB of disk.

Offline uses 150 connections per protocol. 40320 observations represent 14 days
without delivery, generated faster than real time. It then drains through the
actual gRPC/common delivery code. `--observations 12` is a short correctness check,
not a capacity result.

Results go to ignored `.local-dev/load-results/<run>`: measurements, profiles,
database allocation, logs and the run manifest. Keep these private.
`--no-build` reuses the current load image; do not use it for source comparisons
unless you rebuilt deliberately. `--keep` preserves stopped fixtures for analysis.

CPU percentage is relative to one logical core. Compare integrated CPU, peak
working set and file allocation separately. SQLite allocated file size is not
live payload size. The workload simulates VPN counters; it does not benchmark
packet encryption or VPN throughput. Do not compare laptop runs under different
background load or Docker resource limits as a code regression.

## Build and Check

```bash
make check
make installer-check
go test ./deploy/dev/bootstrap ./deploy/dev/loadtest
python3 -m unittest discover -s deploy/dev -p 'test_*.py'
```

`make check` builds/tests the frontend, regenerates contracts, runs Go tests and vet.
PostgreSQL integration requires `LAZ_TEST_POSTGRES_URL`; an unset variable means
those tests are skipped, not passed against PostgreSQL.

For the integration database, use a UTF-8 locale with Unicode-aware case mapping, such as `en_US.UTF-8`. The unlocalized `C` locale does not exercise Cyrillic case-insensitive search correctly.

Use `make frontend-dev` for the existing Vite development flow.
Keep readable English strings in application code, translations in locale catalogs,
and context for ambiguous strings. Validate all three interfaces: admin, client,
installer. Never generate translated copies of source files.

### VPN recovery checks

The AmneziaWG installer builds and packages the module for the running kernel.
Subsequent kernel packages use the distribution's DKMS hooks and the installed
module sources. Before a managed system reboot on a host with AmneziaWG, the
upgrade job checks DKMS status and module vermagic for its expected boot kernel.
Existing installed modules can stay in place when the panel is updated.

Run installation, recovery and cleanup probes in disposable fixtures.
Use Docker for service, firewall and network checks. Use an Ubuntu amd64 VM
with matching headers to load AmneziaWG, reboot into another kernel and verify
tunnel traffic again. Use dedicated VPS instances, public staging ACME,
test DNS accounts and real devices to validate those integrations.

```bash
MASQUE_INSTALL_UFW=1 bash deploy/dev/dev.sh test-masque
LAZ_TEST_AWG_STAGES=1 go test ./internal/server/agent/amnezia/native -run '^TestStagedAWGPackageLifecycle$' -count=1
go test -race ./internal/server/common/ddns
```

For `TestUFWListenerLifecycleDocker` in
`./internal/server/agent/provisioning/uninstall`, set
`LAZGATE_UFW_SYSTEMD_TEST_IMAGE` to a disposable Ubuntu systemd image.
`LAZGATE_UFW_REBOOT_TEST=1` adds a container restart. Check IPv4 and IPv6,
existing SSH access, rollback after partial changes and preservation of
unrelated rules and shared resources during removal.

Record the revision, local changes, OS, architecture, commands, results and
limitations. Keep credentials, private diagnostics and incident notes outside
the repository. Identify the fixture type in results so they can be understood
alongside separate checks with real infrastructure.

### VPN resource ownership and recovery

When provisioning changes a resource, update its versioned removal procedure
and real-host consumer probes in
[`host.py`](../internal/server/agent/provisioning/uninstall/host.py). Bump the Go
`ProcedureVersion` and matching host version when a shipped procedure changes.
Keep published procedure versions and saved operation plans immutable. Persist
intent before modifying host state. Use the common host lock and preserve its
lock file. On continuation, validate the active operation and ownership before
modifying the host. Preserve unknown resources and shared resources with active
consumers. Keep the cleanup receipt until the operation journal acknowledges it
and preserve the server registration during recovery and reinstallation.
Only an explicit removal from the server card may retire the registration after
confirmed cleanup and cascade credential revocation.

```bash
go run ./tools/uninstall-gen
python3 deploy/generate-server-installer.py
make installer-check
```

## Release Work

Release installers are stamped with the release version. Build all protocol agents,
the cascade utility and installer for supported architectures using the Makefile
and release workflow. Check generated launchers with `make installer-check`.
Do not restore a free-form version selector.

Update pinned actions/images/tools in a dedicated change, test the result and
review license notices. Rebuild and scan final artifacts.

### Managed updates and migrations

CI and release jobs both run `bash deploy/build-release.sh v0.1.20` with
the target tag. Use a clean `dist/` directory and build the frontend first.
Starting with 0.1.20, publish both manifests alongside the Linux amd64 assets.
`release-v2.json` contains the complete component list. `release.json` omits
Shoes and its update steps so panels through 0.1.19 can upgrade themselves.
The new panel still reads the original manifest for historical releases.
Mirrors must preserve both files and their checksums.

The [release workflow](../.github/workflows/release.yml) runs
`deploy/build-update-release.py` against built artifacts. It generates release
metadata, checksums, accumulated migrations and removal procedures. Managed
updates pin a concrete release and check hashes, architecture, versions and the
target inventory before stopping services. Independent publisher signatures
remain on the roadmap.

For installed-state changes, create an idempotent migration for each affected
component. Use `pre` before replacement and `post` after replacement. Add
dependencies with `# requires: component/label.sh` and keep published migrations
unchanged. Select supported source versions and execution order in
[`deploy/update-policy.json`](../deploy/update-policy.json). Test direct
upgrades from supported releases, including a retry after partial execution.
Use the existing SQL migration mechanism for database changes.

```bash
python3 deploy/migration_tool.py --new hysteria-agent --phase pre --action migrate-example
python3 deploy/migration_tool.py --check-history
make updates-check
```

Fresh installs record a migration baseline after verifying the installed version.
For older installs derive the baseline from the trusted source release and
inventory. Never treat missing markers as proof that the target migrations ran.
Publish a success marker only after verification. Validate saved-plan
continuation and reject incompatible components. See
[managed updates](administration.md#managed-updates) for the operator workflow.

Historical benchmark reports are available in Git. Current measurements should
include revision, dirty-tree state, workload, runtime versions and machine limits.
