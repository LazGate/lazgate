# Changelog

[English](CHANGELOG.md) | [Русский](CHANGELOG.ru.md)

## 0.1.20

### Added

- Shoes is available as a Hysteria 2 server with user management, traffic accounting, certificate monitoring and cascades. The panel installs Laz Shoes v0.1.0 and the matching LazGate agent.

### Fixed

- Managed panel updates now write the confirmed release to `/opt/lazgate/version`. Updating an agent leaves the panel version unchanged.

### Upgrading

- This release supports Linux amd64 only. Keep ARM64 installations on their current version.
- Update the panel first. Older panels use `release.json` for the upgrade. Mirrors must also publish `release-v2.json` for the new panel and Shoes agent.

## 0.1.19

### Fixed

- AmneziaWG now preserves `PostUp` and `PostDown` when `awg-quick save` runs under Bash 5.2 or later. The update repairs recognized damage before services restart. If a command was truncated, recovery requires a matching UFW and NAT configuration.
- When the observer sees no bidirectional VPN traffic, the journal shows “Traffic not yet confirmed”. This warning alone no longer blocks installation, reinstallation or updates, or rolls back UFW. A missing QUIC response also produces a warning. A completed operation does not guarantee connectivity on an unconfirmed path.
- Each update confirmation attempt now has its own status, timings and commands. Failed service commands include filtered systemd journal entries for the affected unit when available.

### Upgrading

Update the panel first, then update the AmneziaWG servers. If an earlier update stopped while restoring `awg-quick@awg0.service`, continue that operation from the journal before updating the server to 0.1.19.

## 0.1.18

### Fixed

- The AmneziaWG agent now omits empty `I1`–`I5` instructions when saving the boot configuration and agent snapshot. Previously, these lines could prevent the interface from starting after a restart.
- The agent update removes empty instructions from both files before services restart. Configured values and peers are preserved.

### If an earlier update failed

- If restoring `awg-quick@awg0.service` failed with an empty instruction such as `I2=`, update the panel first. Select **Continue** in the failed update log. The panel repairs both files and retries startup using the original update plan. Once that operation finishes, update the VPS to 0.1.18.

## 0.1.17

### Fixed

- Checking a cascade endpoint could register an unused helper and block updates with `incomplete installed component: cascade`. LazGate now registers the helper only when installing or using it. Hysteria2 uses its own rollback procedure.

### Before upgrading

- If the error already appears, verify that the helper is absent before removing its stale registration and uninstaller. This release does not remove existing entries automatically.
- If upgrading from 0.1.15 or earlier, follow the DNS and subscription instructions in the 0.1.16 release notes first.

## 0.1.16

### Before upgrading

- **Configure DNS before upgrading.** Point the main hostname, `admin.<host>` and `client.<host>` to the same VPS. Keep the main A record and its AAAA record if using IPv6. Add two CNAME records or one wildcard CNAME pointing to the main hostname. Keep the main hostname in `LAZ_PUBLIC_BASE_URL` and the gRPC settings.
- **The sign-in address has changed.** Open `https://admin.<host>/<prefix>/` using your existing prefix. The admin root and an incorrect prefix redirect to the cover page. VPN servers must be able to reach `admin.<host>` over HTTPS to confirm cleanup.
- **Old links will stop working.** Send users their new personal links and ask them to reimport subscriptions in their apps. The old `/client/`, `/export/` and `/export-group/` paths and subscriptions on the main hostname are no longer served. Existing users and connections are preserved.

### Changed

- The portal, client API and subscriptions now use `client.<host>`. The installer and Caddy migration configure HTTPS for all three hostnames.
- Shorter subscription paths under `/s/` include the format version, application, protocol, access code and profile. New connections and groups receive a code at creation. The panel prepares missing codes at startup. Apps and profiles share one code per connection or group.

### Fixed

- Combined Clash Mi subscriptions no longer depend on how the app decodes the `+` character. Updated Karing rule URLs.
- UFW checks accept rules files without a trailing newline. When the check requires a missing `nft` command, the installer adds `nftables` to the package plan.
- Cascade operations preserve the configuration recovery snapshot and the retry identifier.

## 0.1.15

### Added

- The client portal now separates Configurations, Management and Statistics. Full access unlocks connection management and traffic charts and tables by connection and protocol. Statistics default to a rolling 24-hour window and support period navigation and automatic refresh.
- Chart legends let you show and hide individual series.

### Changed

- The client account menu contains appearance, language and sign-in controls. Subscription links and standalone configuration downloads are now clearly distinguished.
- The operation journal groups repeated checks, combines systemd commands with their output and distinguishes retries and reboots. Configuration views show relevant changes for the selected attempt.
- Hysteria2 cascades inherit the exit server’s four QUIC receive windows, idle timeout, path MTU discovery setting, congestion algorithm and BBR profile. Creating a cascade or changing one of these exit settings applies them to the corresponding tunnel.
- AmneziaWG builds for the running kernel. Managed upgrades check the DKMS module for the next kernel before rebooting.

### Fixed

- Fixed Globalping requests with invalid ASNs and parsing of country and network information in measurement results.
- Fixed stale admin footer counters, false unread badges and unexpected navigation after signing in.
- Improved cleanup of shared VPN components and release of DDNS reservations after cleanup of an unregistered installation.

### Upgrade notes

- The server applies database migrations for acknowledged agent settings and per-connection traffic history. Detailed reports deleted before this upgrade cannot be reconstructed.

## 0.1.14

### Changed

- VPN installations track firewall changes as separate stages. The UFW activation option appears on the confirmation screen. Enabling UFW preserves public SSH access on the management port.
- The operation journal shows SSH output while commands run, refreshes active background stages more frequently, and displays the result of each attempt. A button opens the selected attempt’s configuration.
- The web installer uses a styled time zone selector. Installation progress now groups system package actions under the corresponding stage.

## 0.1.13

### Added

- The web installer keeps a journal of checks and installation attempts. Action cards show commands, timing, safe output and errors, including the packages processed by APT.

### Fixed

- UFW activation recognizes management SSH when systemd owns the listener through ssh.socket. If firewall planning fails, the wizard shows the reason on the failed step.

## 0.1.12

### Added

- After enabling UFW, the web installer lists permitted connections and their purpose, including ports, addresses, and whether access comes from a new rule, an existing rule, or the default policy. The diagnostic log also records the result.
- During VPN installation, the operation journal distinguishes newly added UFW rules from existing permissions. When ports or routes change, including when a participant leaves a cascade, the journal identifies each rule actually removed and explains why. Transit entries include the subnet and both interfaces.

### Changed

- The web installer offers a time zone dropdown and manual entry for other IANA names.
- The firewall checkbox describes the action for the VPS: install and enable UFW, or enable the existing installation. The wizard hides this option when UFW is active.
- The timeout for marking a VPN server unavailable now appears beside the health check interval.

## 0.1.11

### Added

- The operation journal shows requested configuration and confirmed results for each new installation or settings-change attempt. Completed operation history remains available for 180 days, including after server removal.
- Installation and update plans can enable UFW on a VPS. The panel verifies connectivity after activation, and the VPS rolls back unconfirmed firewall changes.

### Changed

- To update VPN servers alone, select **Do not update** in the panel version selector.
- Account recovery replaces the used recovery code and ends existing sessions. Credential and session changes are saved together.
- Updated the English and Russian guides and screenshots for installation, administration, and the client panel.

### Fixed

- The installation wizard detects reserved DDNS names before plan confirmation.
- Operation messages and panel labels follow the selected interface language.

## 0.1.10

### Added

- In Administration → Updates, users with update management permissions can
  select **Check now** to check the release catalog and compatibility. The panel
  sends notifications using the same rules as the daily check.

### Changed

- The open Updates page no longer polls the catalog. After a manual check, the
  table refreshes and keeps selected versions that are still compatible.

## 0.1.9

### Changed

- The update log identifies the service being stopped, the systemd configuration
  files being checked, and the executable being replaced. New entries that
  compare component versions also show the expected version.
- Action cards show the server address, user, and execution method together.
  Panel updates record the IP address of the panel’s outgoing interface. Older
  entries recorded as `localhost` display `127.0.0.1`.
- Expanding a command result shows short output immediately. When only a
  preview is shown, **Full output** expands the log in the card. The link can
  also be opened in a separate tab and the text saved from the browser.

## 0.1.8

### Added

- Administration → Updates shows installed and compatible target versions for
  the panel and servers. Servers on the same VPS update together. **Update all**
  previews the affected services. When the panel is selected, the queue waits
  for its update to be confirmed before updating the VPS hosts and continues
  after the browser tab closes.
- The panel checks the release catalog at startup and every 24 hours. A
  notification links administrators to the update summary when a compatible
  panel release becomes available. The open table keeps a manually selected
  version while it remains compatible.

### Fixed

- The planner and local updater use the same configured release mirror. If a
  release descriptor is temporarily unavailable, its verified copy remains
  usable while the mirror still lists the tag.
- Updates can resume from the operation log after an SSH or systemd failure.
  The panel checks which attempt the VPS accepted before acknowledging its
  result. After a full VPN cleanup, the host retries delivery of its signed
  receipt if SSH disconnects. The panel URL in `LAZ_PUBLIC_BASE_URL` must be
  reachable from the VPS for receipt delivery.
- A Hysteria cascade added after an agent update can identify its confirmed
  release from the shared binary. Cascade readiness now requires a working
  route through `lz-awg-out` for IPv4 and, when enabled, IPv6.
- Standalone MASQUE updates download the archive before stopping services,
  verify both the server and probe versions, and show the possible VPN
  interruption in the update plan.

## 0.1.7

### Fixed

- The Updates page handles VPS plans that omit a related-node list.

## 0.1.6

### Fixed

- Rechecking an unchanged confirmed DDNS plan no longer requires renewed consent
  solely because the preview aged. Changed records and installation targets are
  still checked against the confirmed plan.
- Temporary SSH loss during installation marker checks now leaves the operation
  waiting for a safe retry. Initial marker absence is reported as an expected
  probe result.
- Large provisioning and cleanup scripts are transported without exceeding
  process argument limits. Cleanup retains its durable result acknowledgement.
- Amnezia preparation failures report their actual class instead of incorrectly
  appearing as download failures.

### Changed

- Operation controls name the operation being continued or configured. Stopped
  installations can be cancelled with cleanup while preserving SSH access.

## 0.1.5

### Added

- The administration server list and server header show the VPN endpoint and
  any available public IPv4 and IPv6 addresses. The list can be searched by
  server name, domain or IP address.

## 0.1.4

### Breaking Changes

- The VPN installation API requires an explicit `allow_package_upgrade`
  value and a fresh `X-Lazgate-Installation-Check` token before starting
  Hysteria2, AmneziaWG or MASQUE installation.
- Legacy V2Box URI subscriptions must be reimported using the single-server
  V2Box JSON export or a client that supports grouped subscriptions. The
  `amnezia-conf` export is replaced by AmneziaVPN `.vpn` and native AmneziaWG
  `.conf` exports. Grouped configurations are delivered through subscription URLs.

### Added

- Managed updates for LazGate and VPN components on a VPS, with a plan review,
  release artifact checks, versioned migrations and a persistent operation log.
  The minimum supported source version is 0.1.2. An existing panel without the
  privileged updater needs an initial upgrade with root access.
- Resumable VPN installation stages, an explicit choice about system package
  upgrades, and versioned cleanup of completed or interrupted installations.
- UFW support for VPN services and cascades, including recovery after interrupted
  firewall changes and preservation of unrelated rules.
- DDNS plans for reviewing and confirming changes to existing names and
  continuing after an interrupted DNS update.
- Adding servers to existing connections, multi-server subscriptions and
  separate AmneziaVPN and AmneziaWG exports.

### Fixed

- Domain normalization and routing, VPN transport bypass routing in Linux
  cascades, and MTU/MSS handling and PMTUD diagnostics.
- AmneziaWG DKMS packages now include modules for every kernel built during
  installation.
- Direct navigation and reload on the administration Updates page.
- Provisioning attempts retain a log file even when they produce no output.

### Changed

- Updated dependencies and refreshed the bilingual guides, screenshots and
  architecture diagram.

## 0.1.2

### Changed

- The browser installer now has four stages: Settings, Confirmation, Checks and
  Installation. Confirmation lists the applications, services, system accounts,
  files and packages that will be installed.
- Server checks have a dedicated stage with results, retry and back navigation.
  Installation starts only after checks pass and the user explicitly confirms it.
- Updated English and Russian installation and user-page guides, screenshots
  and README installation links.

### Fixed

- Installer form validation after loading initial settings and preservation of
  the selected stage during background state updates.
- Installation stage markers retain their circular shape on narrow screens.

## 0.1.1

### Breaking Changes

**A clean installation is required. Existing server and agent databases cannot
be upgraded to this version.** With no active users, this release intentionally
removes backward compatibility instead of maintaining an upgrade path from 0.1.0.

- Historical migrations are consolidated into initial schemas for clean
  installations. The migration mechanism remains available for future changes.
- Stored configuration exports and the old routing-profile model are replaced
  by exports generated on demand and independent client profiles grouped by purpose.
- Legacy Happ short links, encrypted URLs and subscription routes `/c/`, `/hp/`
  and `/sub/` are removed. Import new configurations and subscription URLs after
  the clean installation; previous credentials and links are not carried over.

### Added

- Hysteria2 exports for Hiddify, sing-box, V2Box, Clash Mi and Karing, alongside
  Happ and a plain Hysteria2 connection URI.
- AmneziaWG exports for Hiddify, Clash Mi and Karing, with compatibility checks
  for server parameters and routing support where the client can represent it.
- Independent All, Telegram and Social AI routing profiles for supported clients,
  including domain-based Apple Network Relay profiles.
- Persistent connection groups and multi-server subscriptions, including combined
  Hysteria2 and AmneziaWG subscriptions for compatible clients.
- Application website, store and download links, plus Apple Network Relay import
  and usage instructions.
- Default `Free` access policy: all current and future VPN servers and unlimited
  connections. Assignment to users remains explicit. The all-servers option is
  also available in the policy editor.
- Reproducible client compatibility checks in the local development tools.
- Bilingual changelogs and release descriptions generated from the matching
  version, issue templates, Dependabot updates and tests for pull requests.

### Changed

- The user page selects a group, protocol, connection set, application and routing
  profile. All connections is offered first; applications have a predefined order
  that prioritizes routing support.
- Client exports use current server settings and shared connection credentials;
  choosing another application does not create a new connection.
- Happ subscriptions use ordinary URLs without URL encryption.
- Creating a user selects no VPN servers by default. Creating a user without
  selected servers does not create a connection.

### Fixed

- Expired sessions redirect configuration and QR requests to authentication
  instead of leaving the user on a retry screen.
- Incompatible client settings show specific explanations, including Hiddify,
  instead of silently hiding the application.
- Removed unused API handlers, frontend imports and arguments, and duplicate
  export processing.

## 0.1.0

Initial public release. Experimental software: stability has been assessed in
test environments, not established through broad production use.

- Self-hosted management of Hysteria2, AmneziaWG 3.1 and MASQUE servers.
- Browser and console installation, guided VPN setup and editing, operation
  progress, rollback, maintenance mode and an operation journal.
- User administration, access policies and a personal `/client/` workspace for
  creating and managing device connections.
- Hysteria2 subscriptions for Happ, AmneziaVPN configurations, MASQUE JSON and
  Apple Network Relay profiles with password or client-certificate authentication.
- Cascades: Hysteria2 to Hysteria2, AmneziaWG to AmneziaWG, and MASQUE to AmneziaWG,
  with routing rules and separate transit traffic accounting.
- IPv4/IPv6 configuration, server IP changes and dynamic DNS providers.
- Traffic statistics, downtime timelines, external availability monitoring,
  diagnostics, audit and administrator notifications.
- Local buffering of statistics during management-server outages.
- English and Russian interfaces, light/dark/system themes, SQLite and PostgreSQL
  server storage, and a local Docker development environment.
