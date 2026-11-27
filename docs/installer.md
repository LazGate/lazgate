# Install LazGate

[English](installer.md) | [Русский](installer.ru.md)

> The current version is experimental, has not been broadly validated in real-world
> deployments and has only been assessed under test conditions.

## Before You Begin

Use a clean Ubuntu server with root access or an account allowed to use sudo.
The script automatically detects the CPU architecture (amd64 or arm64)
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

Enter the public address, service name and timezone. If server checks detect
a problem, the wizard displays it before installation. Expand
settings when you need to override defaults. Settings editable after installation
already have defaults; the timezone is fixed at initial installation because it
defines statistics buckets. The language and theme selectors are at the top right.

Confirm installation and follow the step list. At completion, use the private
invitation to create the first owner. Treat this invitation like a password.

![Browser installer, demonstration build](images/en/installer.png)

Field descriptions: [service name](settings.md#general),
[data retention](settings.md#data-retention), [server communication](settings.md#server-communication)
and [public page](settings.md#public-page).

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
