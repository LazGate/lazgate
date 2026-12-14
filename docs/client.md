# Personal Client Page

[English](client.md) | [Русский](client.ru.md)

Your administrator provides a private page under `https://client.<host>/`. It is your workspace
for device connections, not just a place to download a configuration.

## Manage Your Devices

![Personal user page](images/en/client.png)

The screenshots show John and demonstration VPN servers.

Set a password or sign in for full access. Within your administrator's access
policies, you can create named connections on allowed servers and delete your
existing connections. The page shows the remaining connection allowance.

In **Create connection**, enter a new name or choose an existing one from the
list, then select the servers you want to add. For example, add Backup to Phone
and keep Laptop as a separate connection. Each server connection counts toward
the allowance.

![Adding the Backup server to the Phone connection](images/en/client-create.png)

Use separate connections for different devices, for example Phone and Laptop.
This lets you delete an old device's connection without replacing credentials
on your other devices. If a configuration is disclosed, delete that connection
and create a replacement, then import it on the intended device.

The VPN server disables a deleted connection when it receives the change from
LazGate. If it is unreachable, this happens after communication resumes.
Creating a new connection does not disable the old one.
Basic page access does not grant connection-management
rights; use full access with a password.

## Connect a Device

1. Open the private link and complete the requested login verification.
2. Select a **Connection**, such as Phone.
3. Select a **Protocol**. If the group contains both Hysteria2 and AmneziaWG,
   a combined **Hysteria2+AmneziaWG** option is also available.
4. Select a specific **Server**, or **All servers** to include compatible servers
   for that connection and protocol in one subscription.
5. Select an **Application**. The list contains clients that support the selected
   combination. Open **About …** for application download links and instructions.
6. Expand a routing profile under **Subscriptions** or **Configurations**, then
   open it in the app, copy the link, scan the QR code or download the offered file.
7. Connect in the VPN application.

Formats vary by protocol and client. A subscription refresh and a one-time file
import behave differently: imported files generally need to be replaced manually
when server settings change. Do not send private configurations to unrelated
online converters.

Subscriptions provide current settings when the client refreshes them.
**All servers** appears when at least one server matches your selection.
The list then shows applications that support the entire selection. Grouped
subscriptions are delivered as links or QR codes. To get a file, choose
an individual server and a format that supports downloading.

Routing profiles such as All, Telegram and Social AI appear for applications that
support them. Their available rules depend on the application; the page shows
instructions and compatibility restrictions for the selected client. Choosing a
profile controls traffic routing, not which servers belong to your connection group.

### Applications and formats

| Application | Protocol | What to import |
| --- | --- | --- |
| Happ | Hysteria2 | Subscription link or QR code, with routing profiles when available |
| Hiddify | Hysteria2, AmneziaWG | Subscription or configuration offered on the page. Set routing and DNS in Hiddify |
| Clash Mi | Hysteria2, AmneziaWG | Subscription link or Mihomo YAML. Use **Rule** mode for the selected routing profile |
| Karing | Hysteria2, AmneziaWG | Subscription link or JSON. Follow the in-page instructions to keep the provider's rules and switch to **Rule** mode |
| sing-box | Hysteria2 | Add the subscription as a remote profile or import the JSON file for a one-time setup |
| V2Box | Hysteria2 | Xray JSON subscription for a single server. On iOS and macOS use V2Box 10.2.0 or later |
| AmneziaVPN / AmneziaWG | AmneziaWG | Import the `.vpn` file or scan its QR codes in AmneziaVPN. Import the `.conf` file in AmneziaWG or on a compatible device |
| Hysteria URI | Hysteria2 | Copy the individual `hy2://` link or scan its QR code |
| Apple Network Relay / compatible MASQUE client | MASQUE | Install the Apple `.mobileconfig` profile, or import JSON for a Basic-auth listener when offered |

Apple Network Relay uses built-in TCP and UDP support. The server must have both
enabled. On iOS, iPadOS or macOS 26 or later, select one installed profile at a
time. Telegram and Social AI match domains only. For direct IP connections use
**All**.

The application list reflects the selected protocol, server settings and
obfuscation. If a format is unavailable, choose another format offered for
that server. Treat subscription links and QR codes as private access data.

New links include the format version, application, protocol and short access code after `/s/`. The last path segment specifies the profile, including `all`. When moving to separate domains, ask your administrator for a new personal link and reimport subscriptions. Old URLs are no longer served.

## Access and Preferences

The login challenge asks for a consecutive range of four characters, wrapping
around the end when necessary. Each new challenge uses a random start; it expires
after five minutes. Request a new challenge after expiration; there is no automatic
replacement while you are entering an answer.

Where enabled, the page offers password and recovery controls. Keep recovery
information private. User-page recovery does not reset an administrator account.

After recovering access, save the new single-use code. The previous code has been consumed and earlier sessions have ended. Resetting the recovery code separately also signs you out of the current session. Save the replacement code before closing the dialog.

Language and light/dark/system theme choices are available for the current user.
System mode follows the device preference. See [language and appearance](settings.md#language-and-appearance).

## FAQ

**Can I share the link or QR?** Treat either as private access material. Share only
with the intended user; a screenshot can disclose usable credentials.

**The page opens but the VPN does not connect.** Use the application selected
on the connection page and import the configuration again or refresh the
subscription. If the error persists, send its text to the administrator,
not the complete private configuration.

**The server changed its address/settings.** Refresh the subscription or import the
new configuration as instructed by the administrator. Not every client refreshes
automatically.

**LazGate is unavailable. Does the VPN stop?** Existing issued credentials can
continue to work on the VPN node. The page, new downloads and subscription refresh
need LazGate to be reachable.

**Why is a connection missing?** Check the selected group and protocol first.
If it is still missing, ask the administrator to check whether it was blocked or deleted.
