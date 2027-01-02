# Add a VPN Server

[English](add-server.md) | [Русский](add-server.ru.md)

[Managed Shoes](shoes.md)

## Prepare

Prepare an Ubuntu server and its SSH credentials. LazGate installs software on
the existing server and runs checks in the installation wizard.
If your provider enables a network firewall, allow the selected VPN ports there.

Open **Servers**, choose the protocol installation action and enter the server
name and SSH details. Check the first SSH host-key fingerprint before accepting.
A changed key may indicate a reinstalled OS or a different server; do not accept
it without understanding why it changed.

![Server installation wizard](images/en/install-server.png)

## Public Address

Choose automatic addressing, DDNS, or enter your own address.

To use DDNS, configure at least one dynamic DNS service under
[**Settings → Dynamic DNS**](settings.md#dynamic-dns). When installing a VPN server, select the dynamic DNS
service you want to use. A server name is suggested automatically; you can change it.

Choose IPv4, IPv6 or both. IP addresses can be detected automatically
or entered manually.

With automatic detection, LazGate finds the selected IPv4 and IPv6 addresses.
The wizard reports an error if an address cannot be detected.
For manual entry, use your server's public IP address.
LazGate updates DNS and waits for the update before obtaining a certificate.
Other installation steps can run while it waits.

Hysteria and MASQUE need a public hostname for managed certificates. Amnezia can
also use an IP address. IPv6 ingress and IPv6 egress are separate concerns:
**Allow outbound IPv6** controls whether IPv6 destinations can be reached through
the VPN. Automatic mode checks IPv6 connectivity and enables it when the server
can reach IPv6 destinations. You can also explicitly allow or disable outbound IPv6.

### Reuse an existing DDNS name

1. Attach the original zone as described in [Dynamic DNS](settings.md#dynamic-dns).
   Select it in the wizard and enter the name relative to the zone. For
   `vpn.home.dedyn.io` in the zone `home.dedyn.io`, enter `vpn`. The zone apex
   cannot be used as the VPN name.
   If the panel has already reserved the name, the wizard stops before plan confirmation. Choose an available name. If the original installation stopped and its journal offers **Continue**, you can resume it there.
2. Select the address families and preview the existing DNS records. Automatic
   detection checks the VPS over SSH. Enter the addresses manually if the VPS
   has multiple candidates.
3. Check every A and AAAA value in the proposed changes. An arrow to `∅` removes
   an address, including when you disable an address family. Matching addresses
   require no change. Compatible unrelated records are preserved.
4. Confirm the plan, run the preflight checks and start the installation within
   180 seconds. Changing the server, name, zone or addresses requires a fresh preview.

The operation log tracks the provider API response, DNS resolution and
certificate issuance separately. If DNS is still propagating, retry the DNS
step after allowing for TTL and resolver caching. If someone changed the
records independently, refresh and confirm the recovery plan before retrying.
Cancelling after a partial change keeps the saved plan for recovery. Check any
unfinished operation before starting another change for the same name.

## Protocol Choices

| Protocol | Important decisions |
| --- | --- |
| Hysteria2 | UDP port, obfuscation, masquerade content/listeners, bandwidth, DNS/ACL and QUIC settings |
| AmneziaWG | UDP port, VPN subnet, client DNS/routes, obfuscation, keepalive and destination protection |
| MASQUE | HTTP/3 and/or HTTP/2 listener, Basic or client-certificate authentication, CONNECT/CONNECT-UDP/CONNECT-IP and protocol limits |

Amnezia's subnet must not overlap existing host networks or shared tunnels.
Use the preflight recommendation, which considers the inspected host, rather than
copying a subnet from another installation.

For Hysteria, automatic HTTP/HTTPS routing detects managed web hosting and
coordinates ACME and masquerade listeners. For MASQUE, authentication mode is
server-wide; client credentials are created when connections are issued.
ECH is not currently configured.

## Confirm, Check, Install

At **Confirmation**, check the server name and SSH address. **Parameters** highlights values you supplied, such as a custom public UDP port. Expand **Other parameters** to see the defaults.

Choose whether to allow system package upgrades on the VPS. Either answer is
valid. Changing the answer requires a new preflight check. Allowing upgrades can
affect other services and SSH access, and LazGate may reboot the VPS to load a
new kernel before continuing. A package failure pauses the installation with
the failing command and exit status in the operation log.

![Choosing whether to allow system package upgrades before the VPN installation checks](images/en/vpn-install-review.png)

Review configuration, run the explicit checks and correct reported problems.
A failed check should identify the field/resource, the observed conflict and a
next action. Checks do not guarantee that external conditions stay unchanged;
application can still fail later.

The operation journal shows installation progress, the result and error details.
These remain available after closing the browser.

After success, create a user connection and test from an actual device.
A healthy agent alone is not an end-to-end client connectivity test.

![Server state and traffic](images/en/server.png)

### UFW and shared hosts

Select **Enable UFW if it is disabled** during preflight to review the permissions for existing services and management SSH. Before installing the VPN, LazGate installs any missing UFW package, applies the reviewed permissions and opens a fresh SSH connection. The VPS restores its previous firewall configuration if confirmation does not arrive within 120 seconds. Ordinary VPN installation then proceeds using the resulting firewall state.

After installation, LazGate checks new VPN ports and routes separately. The journal identifies paths that could not be verified when no client traffic was observed.

By default, when UFW is active, LazGate applies managed rules to the live firewall and saves
them for reboot. When UFW is absent or disabled, VPN installation skips UFW
rule preparation. Other network checks still run. Check reported conflicts and outbound restrictions
before retrying preflight. The wizard does not migrate firewall rules or startup
hooks from earlier installations. Provider firewalls must be configured separately.
Inspect reported Caddy and listener conflicts before sharing web ports with
another service on the same host.

## Later Changes

For a stopped installation or reinstallation, open the operation log and use the
available action to edit the inputs, continue or clean up the VPS. Completed
steps are retained when continuation is available. See
[operation recovery and cleanup](administration.md#operation-recovery-and-cleanup).

### Recover After an IP Block or Address Replacement

1. Change the existing host's address through your provider. LazGate does not
   allocate a replacement IP or control the provider's machines.
2. For an active server, run Change IP and specify or detect the new address.
   The operation coordinates managed VPN settings and DDNS.
3. For Hysteria subscription clients, refresh the subscription to receive updated
   configuration. Replace static imports when their endpoint or other settings changed.

With DDNS, LazGate updates DNS records as part of Change IP; the server hostname
stays the same. A client may temporarily use the old address from its DNS cache;
in that case, wait for the cache to refresh and reconnect.

The subscription URL must remain reachable. Neither DDNS nor a subscription
guarantees bypassing a block, automatic failover or seamless existing connections.
If the server is on maintenance, return it to service using a temporary SSH address
when needed, then intentionally update the stored address through Change IP.

### Settings and Maintenance

Use server actions to edit settings, change IP or enter maintenance. Changes that
invalidate client configuration display a warning; refresh configurations on devices.
IP changes are for the same installation, not for cloning/migrating to another host.

During maintenance, saved changes are accepted without execution on the node.
Returning to service applies the full saved configuration. The recovery dialog
can take a temporary SSH IP without replacing the stored management address.

## FAQ

**SSH works but the agent is offline?** Check the configured gRPC hostname/port,
firewall and certificates. HTTP availability does not prove gRPC reachability.

**The port is free locally but clients cannot connect?** Check provider firewall,
NAT/public address mapping and whether the required TCP or UDP transport is allowed.

**Can I use the local Docker targets?** Yes for supported lab experiments, but they
are not public DNS/ACME hosts. See [development](development.md) for limitations.

**Can multiple protocols share a host?** Yes, with non-conflicting ports and
protocol-specific agents. Shared cascade resources impose additional constraints;
see [cascades](cascades.md).
