# Install LazGate

[English](installer.md) | [Русский](installer.ru.md)

> The current version is experimental, has not been broadly validated in real-world
> deployments and has only been assessed under test conditions.

## Before You Begin

Use a clean Ubuntu server with root access or an account allowed to use sudo.
The panel and VPN servers require Linux amd64 (x86-64).
The script checks the CPU architecture
and downloads components from its own release.

You need SSH access, working outbound downloads and a reachable address.
For public HTTPS, allow inbound TCP 80 and 443; allow the configured agent gRPC
port (9443 by default) from VPN servers. Do not expose the internal HTTP listener.

Download installation files from the project's
[release page](https://github.com/ro-gri/lazgate/releases). Inspect scripts before
running them. Release checksums detect corruption; signed publisher verification
is not implemented yet.

## Browser Installation

On Ubuntu or macOS, download the release's `install.sh`, then run:

```sh
sh install.sh
```

Follow the SSH prompts. The launcher starts a small installer on the target
server and establishes an SSH tunnel. Open the URL it prints. The installer is
accessible through the SSH tunnel without opening a public port.

The wizard has four stages: **Settings → Confirmation → Checks → Installation**.
The screenshots below show the current interface with demonstration data.

You can enable UFW when installing the panel on a VPS that already runs a LazGate VPN or cascade. If UFW is already active, the installer checks the required panel permissions before making changes. A dual-stack agent listener requires TCP/9443 in both IPv4 and IPv6. Select UFW activation on the confirmation page. The preview includes the SSH port and listening addresses, plus permissions for the panel and existing services. Enabling UFW permits SSH from any source on those bindings. Firewall activation has its own resumable installation step. If UFW is missing, the wizard installs the package inactive and checks that the resulting plan matches the preview. A rollback leaves the installed package on the server with UFW inactive. During panel installation, leave `install.sh` or `install.cmd` open. The launcher checks a fresh SSH login from your computer using the same address and port. The check needs no additional password prompt. After the panel starts, the launcher connects from your computer to the public panel address on port 9443. The result screen reports the gRPC certificate and HTTP/2 check separately. The wizard lists the listener families, the A and AAAA records seen by the VPS resolver, and the TLS and HTTP/2 result from your computer for each published address. Checks continue after an individual failure and succeed overall when all addresses pass. For an A-only domain, the launcher checks every published IPv4 address. If the check fails, fix DNS or port access and select **Retry gRPC check** in the same wizard.

If you close the launcher or lose the connection, run the same script with the original SSH account and open its new wizard link. The server allows two minutes for confirmation. When the deadline expires, it rolls back the UFW changes and continues panel installation. Reconnect to see the result.

### Settings

Enter the domain, service name and timezone. Leave `auto` in the domain field
to use an automatically generated address. Data retention and server communication
settings already have defaults; change them only if needed. The timezone is fixed
at initial installation because it defines statistics periods.
The language and theme selectors are at the top right.

![Installer settings](images/en/installer.png)

Field descriptions: [service name](settings.md#general),
[data retention](settings.md#data-retention), [server communication](settings.md#server-communication)
and [public page](settings.md#public-page).

### Confirmation

Review your settings and what will be installed: LazGate and Caddy, their system
services and service accounts, files and required packages. VPN servers are added
later, from the admin interface. Choose **Back** to change settings or
**Continue to checks** to check the server. Installation has not started yet.

![Installation confirmation](images/en/installer-confirmation.png)

### Checks

This stage shows the results of settings validation, free-space checks and system
readiness checks, including permissions, directories, service accounts, services
and required TCP ports. If a check fails, fix the reported problem and select
**Check again**, or go back to adjust settings.

**Install** becomes available only after the checks pass. Certificate issuance
and HTTPS availability are checked during installation itself.

![Server checks before installation](images/en/installer-checks.png)

### Installation

Select **Install** to start. Completed steps receive green checkmarks; the current
step shows what is happening. If a step fails, the page displays its error and
offers a retry.

![Installation progress](images/en/installer-progress.png)

After completion, use the private invitation to create the first owner.
Treat this invitation like a password.

## Direct Terminal Installation

On the Ubuntu server, download the release's `install-server.sh` and run:

```sh
sudo sh install-server.sh
```

The terminal flow asks for essential installation inputs and uses defaults for
settings that can be changed later in the GUI. It does not ask you to replace
every default. It invokes the same installation engine as the web flow.

## What Is Installed

LazGate and Caddy run as system services. The default installation root is
`/opt/lazgate`; it contains binaries, environment settings, databases and
certificate material. Installer state is kept under `/var/lib/lazgate-installer`.

Caddy accepts HTTPS requests and forwards them to the application locally.
LazGate website and VPN settings are stored in separate files. HTTP/3 is disabled for the
LazGate web frontend so it does not occupy UDP 443 needed by a VPN.
When editing Caddy settings manually, keep these files included so that the
website and VPN continue to work.

An explicit protected invitation file is used by the installer. Direct application
startup without the installer writes to the controlling terminal, or to a
protected file when no terminal is available; logs show only its path.

## Retry and Recovery

After a failure, follow the action described in the error message, then rerun
the installer **from the same release**. State is saved automatically;
the installer accounts for completed and unfinished steps.
Do not delete databases or generate a new encryption key to fix an interrupted install.

Closing the browser does not cancel the server-side operation. Reopen through the
launcher to inspect it. A killed process or server reboot is different: rerun the
installer to resume; unattended restart is not guaranteed.

## FAQ

**Can I omit a custom domain?** The installer can derive an address using sslip.io
when public-address detection succeeds. Name configuration and certificate
issuance are handled during installation. You can also provide your own domain.

**Can I choose another release in the wizard?** No. Use the installer downloaded
from the desired release; mixing scripts and binaries can break their contract.

**Does changing the service name rename services or files?** No. It changes GUI
branding, not technical paths, commands or system units.

**How do I back up?** Stop writes and preserve a consistent set of all three
stores, the encryption key/environment and certificate/SSH material.
Do not independently copy live SQLite database files without their WAL state.
Automated verified backup/restore remains on the [roadmap](TODO.md).

**Can I uninstall?** Use the matching release's uninstaller and review its destructive
confirmation. Shared managed web configuration must be preserved. This is distinct
from removing a VPN node in the GUI.

**Where are local development instructions?** In [development](development.md).
Docker lab defaults are not suitable for public deployment.
