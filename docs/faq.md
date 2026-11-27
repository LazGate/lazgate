# Frequently Asked Questions

[English](faq.md) | [Русский](faq.ru.md)

## Operation

**Does LazGate carry VPN traffic?** No. The VPN servers carry it; LazGate manages
configuration, credentials and monitoring.

**What happens if LazGate goes down?** Existing local credentials continue to work.
Agents buffer statistics within the [configured retention period](settings.md#data-retention). GUI, new configuration delivery and
control operations are unavailable until LazGate returns.

**Why does Online differ from VPN Active?** Online describes communication with
the agent. Active describes the VPN service. Neither alone proves that every
client network can reach the server.

**Does a successful operation survive closing the browser?** Yes. Progress and
results belong to the persistent journal, not the browser tab.

**Does changing IP move a server?** No. It updates the address of the existing
installation and associated configuration/DDNS. Moving or cloning to a different
host needs a separate migration workflow.

**Can I recover a server with a new SSH IP from maintenance?** Supply a temporary
SSH address in the return-to-service dialog. After recovery, use Change IP to
update stored addresses intentionally.

## Data

**Are deleted connections included in traffic?** Accounted history remains;
deleting a connection does not reset user totals.

**Why can a long report fall into one day?** Reports are assigned using their start
time. The system cannot infer the byte distribution within an observation interval.

**Will cleanup shrink SQLite files immediately?** Deleted pages may remain available
for reuse inside the file. Automatic incremental space reclamation is planned.
Full VACUUM needs free disk space and can block work; do not schedule it blindly.

**Can I change the statistics timezone?** Not after initial installation. It is shown in [Deployment](settings.md#deployment).
Changing it would redefine previously accumulated buckets.

## Connectivity

**Does IPv6 ingress imply IPv6 egress?** No. A client can reach the VPN over IPv6
while accessing IPv4 destinations. Outbound IPv6 needs working host routing and
matching VPN configuration.

**Does a country rule identify a country's services?** It classifies IP addresses,
not ownership or service identity. CDNs and distributed services can span countries.

**Why do certificates fail locally?** Public certificate authorities cannot validate
private Docker hostnames. The lab uses test/self-signed certificates and has a
separate ACME integration fixture.

**Why can settings require a new client configuration?** Endpoint, credentials,
protocol parameters and routing changes may not be learned by an already imported
static profile. Refresh or re-import as instructed.

## Security

**Can I reset an administrator password without recovery links?** Yes, a local
application command can request a temporary-password reset for a specified login.
The account must change it at next login; sessions are revoked. Run
`laz admin reset-password <login>` with access to the running instance's local
control socket and matching environment. Protect terminal output; do not pass
passwords as command-line arguments.

**Are release artifacts signed?** Checksums and dependency pins exist; publisher
signature verification is still on the roadmap.

**Can several LazGate replicas share a database?** The application is designed for
a single instance. In-process session/event coordination is not a cluster protocol.
