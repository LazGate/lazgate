# LazGate Settings

[English](settings.md) | [Русский](settings.ru.md)

Open **Administration**, then choose **Settings** in the actions menu.
The page title uses your service name. Changing settings requires an account
with permission to manage them.

## General

![General settings in the dark theme](images/en/settings-general.png)

**Service name** is displayed in the administration interface and personal user
pages. It does not rename system services, files or commands. Maximum: 80 characters.

### Data Retention

| Setting | Default | What it changes |
| --- | --- | --- |
| Detailed VPN history retention, days | 14 | How long VPN servers keep trying to deliver statistics while LazGate is unreachable, and how long LazGate keeps detailed traffic reports. |
| Availability history retention, days | 30 | How long completed availability intervals remain in the history, counted from their end. Ongoing intervals are kept. |
| Detailed traffic statistics retention, days | 30 | How long hourly and daily totals are kept after each period ends. They are removed only after being included in larger summaries. Monthly totals are kept indefinitely. |

Each retention setting accepts 1–365 days. Shortening a period removes older data
during the next cleanup. Increasing it does not restore data already removed.

### Server Communication

| Setting | Default | What it changes |
| --- | --- | --- |
| Statistics collection interval, seconds | 30 | How often VPN servers collect traffic, active connections and VPN status. Shorter intervals give more detail but increase load and data volume. |
| VPN status check interval, seconds | 20 | How often VPN servers check the VPN service and report its status. Communication is considered lost after three intervals without a report: 60 seconds by default. |

Both intervals accept 5–3600 seconds. Click **Save** to apply changes.
VPN servers receive the new settings when connected; until then they use their
previous settings. **Discard changes** restores the last saved values in the form.

## Dynamic DNS

DDNS keeps a server's domain name unchanged when its IP address changes.
You can add several providers and select one when installing a VPN server.

![Adding a dynamic DNS provider with an existing zone](images/en/settings-ddns.png)

### Add a Provider

1. Open **Dynamic DNS** and click **Add DDNS**.
2. Enter a name that helps you recognize this provider in the list.
3. Select the provider and enter its access token. **Get a token** opens the
   provider's token page.
4. Choose a domain and a subdomain for your servers. A subdomain is suggested
   automatically; you can change it or generate another.
5. Click **Connect**. LazGate checks access and prepares the domain with the
   provider. If it fails, the dialog shows the reason.

For example, `myservice` under `dynv6.net` gives `myservice.dynv6.net`.
A VPN server named `banana` then uses `banana.myservice.dynv6.net`.

| Provider | What you need |
| --- | --- |
| dynv6 | An HTTP token, not a TSIG key. Select a domain offered in the form. |
| deSEC / dedyn.io | An API token with permission to create a domain. Use the offered `dedyn.io` domain. |
| Cloudflare | An existing domain managed by Cloudflare DNS. The token needs `Zone:Read` and `DNS:Edit` permissions for that domain. Click **Load domains**, then select it. |
| Timeweb Cloud | An existing domain managed by Timeweb Cloud DNS and a token permitting domain and DNS management. Click **Load domains**, then select it. |

For dynv6 and deSEC, you can enter the full name of an existing zone manually
if the token cannot list zones. Connecting an existing zone checks access
without changing DNS. See [reuse an existing DDNS name](add-server.md#reuse-an-existing-ddns-name)
for the installation workflow.

### Use and Manage Providers

**DDNS for new servers** selects the provider suggested during installation.
**Do not use** disables that default; it does not remove saved providers or change
existing servers. During installation, the chosen provider supplies the domain
and a server name is suggested automatically. See [server addressing](add-server.md#public-address).

The row actions let you check access, edit the name or token, and remove the
provider from LazGate. When editing, leave **New token** empty to keep the current
token. The provider and domain cannot be changed in that form; add a new provider
configuration instead. Before deleting the default provider, choose another default
or **Do not use**. Deletion from LazGate does not delete DNS records at the provider.

## Availability Monitoring

![Availability monitoring settings](images/en/settings-monitoring.png)

This checks whether the public HTTPS address of **LazGate** can be reached from
selected countries. It is separate from VPN-server status checks.

1. Select up to five countries. Leave the list empty to disable monitoring.
2. Set the interval: at least 30 minutes, at most 10080 minutes (7 days).
3. Click **Save**.

Checks use Globalping, with up to three different networks per country.
Globalping receives the public HTTPS address, not the administration path or
credentials. The Administration page shows a summary; open **Details** for the
latest check and the last two distinct states per country. You can also start a
check manually there.

## Public Page

![Public page settings](images/en/settings-public.png)

This is the page shown at the service's root address, separate from the admin
interface and personal user pages.

Enable **Custom placeholder page**, enter HTML and review the preview, then click
**Save**. HTML, styles and images are supported, up to 64 KiB. Scripts, forms and
access to application data are blocked. Disable the option to restore the default
page stating that the service is not public.

## Deployment

This tab displays the public address, admin path, VPN-server communication address
and statistics timezone. These are installation settings, not editable fields here.
The timezone is fixed at the first installation. See the [installer guide](installer.md).

## Language and Appearance

These preferences belong to each user, not the whole service. Open the user menu
and select **English**, **Русский** or **System**, and **Light**, **Dark** or **System**.
System follows the device's language or appearance. On sign-in and installer
pages, the selectors are at the top right.
